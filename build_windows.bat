@echo off
setlocal
chcp 65001 >nul
cd /d "%~dp0"
where go >nul 2>nul
if errorlevel 1 (
  echo Не найден Go. Установите Go 1.23 или новее с go.dev.
  pause
  exit /b 1
)
set GOOS=windows
set GOARCH=amd64
set CGO_ENABLED=0
go build -trimpath -ldflags="-s -w -H=windowsgui" -o OSV_Analyzer.exe .
if errorlevel 1 (
  echo Сборка не удалась.
  pause
  exit /b 1
)
echo Готово: %CD%\OSV_Analyzer.exe
pause
