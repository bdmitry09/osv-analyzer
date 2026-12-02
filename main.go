package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed web/*
var web embed.FS

const maxUpload = 50 << 20

var (
	mu         sync.RWMutex
	latest     *Analysis
	latestName string
)

func main() {
	logFile := setupLog()
	if logFile != nil {
		defer logFile.Close()
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		log.Fatalf("Не удалось запустить локальное приложение: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		b, e := web.ReadFile("web/index.html")
		if e != nil {
			http.Error(w, "Не удалось загрузить интерфейс", 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(b)
	})
	mux.HandleFunc("/api/analyze", handleAnalyze(baseURL))
	mux.HandleFunc("/api/export", handleExport(baseURL))
	mux.HandleFunc("/api/exit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", 405)
			return
		}
		if !sameOrigin(r, baseURL) {
			http.Error(w, "Forbidden", 403)
			return
		}
		w.Write([]byte("Приложение завершает работу"))
		go func() { time.Sleep(150 * time.Millisecond); _ = listener.Close() }()
	})
	server := &http.Server{Handler: securityHeaders(mux), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	log.Printf("OSV Analyzer: %s", baseURL)
	_ = openBrowser(baseURL)
	if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
		log.Printf("server: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
}

func setupLog() *os.File {
	root := os.Getenv("LOCALAPPDATA")
	if root == "" {
		root, _ = os.UserConfigDir()
	}
	if root == "" {
		return nil
	}
	dir := filepath.Join(root, "OSVAnalyzer")
	_ = os.MkdirAll(dir, 0700)
	f, err := os.OpenFile(filepath.Join(dir, "app.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err == nil {
		log.SetOutput(f)
	}
	return f
}

func openBrowser(url string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		return exec.Command("open", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}
func sameOrigin(r *http.Request, base string) bool {
	o := r.Header.Get("Origin")
	return o == "" || strings.EqualFold(o, base)
}
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func handleAnalyze(base string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", 405)
			return
		}
		if !sameOrigin(r, base) {
			http.Error(w, "Forbidden", 403)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			http.Error(w, "Не удалось принять файл (максимум 50 МБ): "+err.Error(), 400)
			return
		}
		f, h, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "Выберите файл ОСВ", 400)
			return
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, maxUpload+1))
		if err != nil {
			http.Error(w, "Не удалось прочитать файл", 400)
			return
		}
		if len(data) > maxUpload {
			http.Error(w, "Файл больше 50 МБ", 413)
			return
		}
		name := filepath.Base(h.Filename)
		sheet := r.FormValue("sheet")
		analysis, err := AnalyzeFile(name, data, sheet)
		if err != nil {
			writeJSON(w, map[string]any{"error": err.Error()}, 400)
			return
		}
		mu.Lock()
		latest = analysis
		latestName = name
		mu.Unlock()
		writeJSON(w, analysis, 200)
	}
}
func handleExport(base string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", 405)
			return
		}
		mu.RLock()
		a := latest
		name := latestName
		mu.RUnlock()
		if a == nil {
			http.Error(w, "Сначала загрузите ОСВ", 400)
			return
		}
		b, err := BuildXLSX(a, name)
		if err != nil {
			http.Error(w, "Ошибка формирования отчёта: "+err.Error(), 500)
			return
		}
		out := strings.TrimSuffix(name, filepath.Ext(name)) + "_ОПиУ.xlsx"
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", `attachment; filename="`+safeASCII(out)+`"; filename*=UTF-8''`+urlEncode(out))
		w.Header().Set("Content-Length", fmt.Sprint(len(b)))
		_, _ = w.Write(b)
	}
}
func writeJSON(w http.ResponseWriter, v any, status int) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func safeASCII(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 128 && (r > 31) && r != '"' && r != '\\' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}
func urlEncode(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for _, c := range []byte(s) {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || strings.ContainsRune("-_.~", rune(c)) {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}
