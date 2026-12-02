package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type Cell any
type Grid [][]Cell

type AccountRow struct {
	Account   string  `json:"account"`
	Name      string  `json:"name"`
	Basis     string  `json:"basis"`
	Debit     float64 `json:"debit"`
	Credit    float64 `json:"credit"`
	SourceRow int     `json:"sourceRow"`
}
type Detail struct {
	Basis          string  `json:"basis"`
	Account        string  `json:"account"`
	Name           string  `json:"name"`
	Debit          float64 `json:"debit"`
	Credit         float64 `json:"credit"`
	Amount         float64 `json:"amount"`
	Classification string  `json:"classification"`
	SourceRow      int     `json:"sourceRow"`
	Comment        string  `json:"comment,omitempty"`
}
type PnL struct {
	Revenue         float64 `json:"revenue"`
	VAT             float64 `json:"vat"`
	NetRevenue      float64 `json:"netRevenue"`
	COGS            float64 `json:"cogs"`
	GrossProfit     float64 `json:"grossProfit"`
	Selling         float64 `json:"selling"`
	Admin           float64 `json:"admin"`
	SalesProfit     float64 `json:"salesProfit"`
	OtherIncome     float64 `json:"otherIncome"`
	OtherExpense    float64 `json:"otherExpense"`
	ProfitBeforeTax float64 `json:"profitBeforeTax"`
	Margin          float64 `json:"margin"`
}
type Control struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Status string `json:"status"`
	Note   string `json:"note"`
}
type Analysis struct {
	File         string         `json:"file"`
	Sheet        string         `json:"sheet"`
	Sheets       []string       `json:"sheets"`
	Period       string         `json:"period"`
	Format       string         `json:"format"`
	HeaderRow    int            `json:"headerRow"`
	RawRows      int            `json:"rawRows"`
	RowsCount    int            `json:"rowsCount"`
	Bases        []string       `json:"bases"`
	PnL          map[string]PnL `json:"pnl"`
	Revenue      []Detail       `json:"revenue"`
	Costs        []Detail       `json:"costs"`
	Accumulation []Detail       `json:"accumulation"`
	All          []Detail       `json:"all"`
	Controls     []Control      `json:"controls"`
	Notes        []string       `json:"notes"`
}

var accountPattern = regexp.MustCompile(`^\d{1,3}(?:\.\d{1,3})*$`)

func norm(v Cell) string {
	s := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
	s = strings.ReplaceAll(s, "ё", "е")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.Join(strings.Fields(s), " ")
	return s
}
func num(v Cell) float64 {
	if v == nil {
		return 0
	}
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	}
	s := strings.TrimSpace(fmt.Sprint(v))
	s = strings.NewReplacer("\u00a0", "", " ", "", "руб.", "", "₽", "").Replace(s)
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		s = "-" + s[1:len(s)-1]
	}
	if strings.Contains(s, ",") && strings.Contains(s, ".") {
		if strings.LastIndex(s, ",") > strings.LastIndex(s, ".") {
			s = strings.ReplaceAll(s, ".", "")
			s = strings.ReplaceAll(s, ",", ".")
		} else {
			s = strings.ReplaceAll(s, ",", "")
		}
	} else {
		s = strings.ReplaceAll(s, ",", ".")
	}
	f, _ := strconv.ParseFloat(s, 64)
	return f
}
func isAccount(v Cell) bool { return accountPattern.MatchString(strings.TrimSpace(fmt.Sprint(v))) }
func accountTitle(code string) string {
	m := map[string]string{"01": "Основные средства", "02": "Амортизация основных средств", "04": "Нематериальные активы", "05": "Амортизация НМА", "08": "Вложения во внеоборотные активы", "10": "Материалы", "15": "Заготовление и приобретение материальных ценностей", "16": "Отклонение в стоимости материалов", "19": "НДС по приобретённым ценностям", "20": "Основное производство", "21": "Полуфабрикаты собственного производства", "23": "Вспомогательные производства", "25": "Общепроизводственные расходы", "26": "Общехозяйственные расходы", "28": "Брак в производстве", "29": "Обслуживающие производства и хозяйства", "41": "Товары", "43": "Готовая продукция", "44": "Расходы на продажу", "45": "Товары отгруженные", "50": "Касса", "51": "Расчётные счета", "52": "Валютные счета", "55": "Специальные счета в банках", "60": "Расчёты с поставщиками и подрядчиками", "62": "Расчёты с покупателями и заказчиками", "66": "Краткосрочные кредиты и займы", "67": "Долгосрочные кредиты и займы", "68": "Расчёты по налогам и сборам", "69": "Расчёты по социальному страхованию", "70": "Расчёты с персоналом по оплате труда", "71": "Расчёты с подотчётными лицами", "73": "Расчёты с персоналом по прочим операциям", "76": "Расчёты с разными дебиторами и кредиторами", "80": "Уставный капитал", "82": "Резервный капитал", "83": "Добавочный капитал", "84": "Нераспределённая прибыль (непокрытый убыток)", "90": "Продажи", "90.01": "Выручка", "90.02": "Себестоимость продаж", "90.03": "НДС с продаж", "90.07": "Коммерческие расходы", "90.08": "Управленческие расходы", "90.09": "Прибыль/убыток от продаж (закрывающий субсчёт)", "91": "Прочие доходы и расходы", "91.01": "Прочие доходы", "91.02": "Прочие расходы", "91.09": "Сальдо прочих доходов и расходов", "94": "Недостачи и потери от порчи ценностей", "96": "Резервы предстоящих расходов", "97": "Расходы будущих периодов", "99": "Прибыли и убытки"}
	if s, ok := m[code]; ok {
		return s
	}
	p := strings.Split(code, ".")
	for n := len(p) - 1; n > 0; n-- {
		k := strings.Join(p[:n], ".")
		if s, ok := m[k]; ok {
			return s + " (субсчёт " + code + ")"
		}
	}
	return "Наименование не определено"
}
func starts(a, p string) bool { return a == p || strings.HasPrefix(a, p+".") }

func AnalyzeFile(name string, data []byte, requestedSheet string) (result *Analysis, resultErr error) {
	defer func() {
		if rec := recover(); rec != nil {
			result = nil
			resultErr = fmt.Errorf("Не удалось распознать структуру ОСВ: %v", rec)
		}
	}()
	ext := strings.ToLower(filepath.Ext(name))
	var grid Grid
	var sheets []string
	var sheet string
	format := "Excel " + strings.TrimPrefix(ext, ".")
	switch ext {
	case ".xlsx", ".xlsm", ".xltx", ".xltm":
		var err error
		sheets, grid, err = readXLSX(data, requestedSheet)
		if err != nil {
			return nil, err
		}
		sheet = requestedSheet
		if sheet == "" {
			sheet = sheets[0]
		}
		format = "Excel Open XML"
	case ".xls":
		var err error
		sheets, grid, err = readXLS(data, requestedSheet)
		if err != nil {
			return nil, err
		}
		sheet = requestedSheet
		if sheet == "" {
			sheet = sheets[0]
		}
		format = "Excel BIFF8"
	default:
		return nil, errors.New("Поддерживаются Excel-файлы .xlsx, .xlsm и .xls")
	}
	return analyzeGrid(name, sheet, sheets, format, grid)
}
func analyzeGrid(name, sheet string, sheets []string, format string, g Grid) (*Analysis, error) {
	hr := detectHeader(g)
	cols := findColumns(g, hr)
	start := hr + 1
	for r := hr + 1; r < len(g) && r < hr+6; r++ {
		txt := ""
		for _, v := range g[r] {
			txt += " " + norm(v)
		}
		if strings.Contains(txt, "дебет") && strings.Contains(txt, "кредит") {
			start = r + 1
		}
	}
	parsed := []AccountRow{}
	current := ""
	for ri := start; ri < len(g); ri++ {
		row := g[ri]
		var av, bv Cell
		if cols.Account < len(row) && norm(row[cols.Account]) == "итого" {
			continue
		}
		if cols.Account < len(row) {
			av = row[cols.Account]
		}
		if cols.Basis >= 0 && cols.Basis < len(row) {
			bv = row[cols.Basis]
		}
		account := ""
		if isAccount(av) {
			current = strings.TrimSpace(fmt.Sprint(av))
			account = current
		} else if current != "" {
			account = current
		} else {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(fmt.Sprint(av)), "итого") {
			continue
		}
		basis := strings.ToUpper(strings.TrimSpace(fmt.Sprint(bv)))
		basis = strings.ReplaceAll(basis, "Б/У", "БУ")
		basis = strings.ReplaceAll(basis, "Н/У", "НУ")
		if basis != "БУ" && basis != "НУ" {
			if av == nil {
				continue
			}
			basis = "Без разделения"
		}
		var dv, cv Cell
		if cols.Debit < len(row) {
			dv = row[cols.Debit]
		}
		if cols.Credit < len(row) {
			cv = row[cols.Credit]
		}
		d, c := num(dv), num(cv)
		nm := ""
		for ci, v := range row {
			if ci == cols.Account || ci == cols.Basis || ci == cols.Debit || ci == cols.Credit || v == nil {
				continue
			}
			s := strings.TrimSpace(fmt.Sprint(v))
			n := norm(v)
			if s != "" && !isAccount(v) && n != "дебет" && n != "кредит" && n != "бу" && n != "ну" {
				if _, e := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64); e != nil {
					nm = s
					break
				}
			}
		}
		if d == 0 && c == 0 && nm == "" {
			continue
		}
		parsed = append(parsed, AccountRow{Account: account, Name: nm, Basis: basis, Debit: d, Credit: c, SourceRow: ri + 1})
	}
	if len(parsed) == 0 {
		return nil, errors.New("Не найдены строки счетов с оборотами. Проверьте формат исходной ОСВ.")
	}
	accountSet := map[string]bool{}
	for _, x := range parsed {
		accountSet[x.Account+"|"+x.Basis] = true
	}
	grouped := map[string]AccountRow{}
	rawRows := len(parsed)
	for _, x := range parsed {
		hasChild := false
		for k := range accountSet {
			p := strings.Split(k, "|")
			if p[1] == x.Basis && strings.HasPrefix(p[0], x.Account+".") {
				hasChild = true
				break
			}
		}
		if hasChild {
			continue
		}
		key := x.Account + "|" + x.Basis
		z, ok := grouped[key]
		if !ok {
			grouped[key] = x
		} else {
			z.Debit += x.Debit
			z.Credit += x.Credit
			if z.Name == "" {
				z.Name = x.Name
			}
			grouped[key] = z
		}
	}
	rows := make([]AccountRow, 0, len(grouped))
	for _, x := range grouped {
		rows = append(rows, x)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Basis != rows[j].Basis {
			return rows[i].Basis < rows[j].Basis
		}
		return rows[i].Account < rows[j].Account
	})
	basesSet := map[string]bool{}
	for _, x := range rows {
		basesSet[x.Basis] = true
	}
	bases := []string{}
	for _, b := range []string{"БУ", "НУ", "Без разделения"} {
		if basesSet[b] {
			bases = append(bases, b)
		}
	}
	pnl := map[string]PnL{}
	for _, b := range bases {
		pnl[b] = calcPnL(rows, b)
	}
	out := &Analysis{File: name, Sheet: sheet, Sheets: nonNilStrings(sheets), Period: detectPeriod(g, name), Format: format, HeaderRow: hr + 1, RawRows: rawRows, RowsCount: len(rows), Bases: nonNilStrings(bases), PnL: pnl, Revenue: []Detail{}, Costs: []Detail{}, Accumulation: []Detail{}, All: []Detail{}, Controls: []Control{}, Notes: []string{}}
	allAccounts := map[string]bool{}
	for _, x := range rows {
		allAccounts[x.Account] = true
		d := Detail{Basis: x.Basis, Account: x.Account, Name: x.Name, Debit: x.Debit, Credit: x.Credit, SourceRow: x.SourceRow}
		out.All = append(out.All, Detail{Basis: x.Basis, Account: x.Account, Name: titleFor(x), Debit: x.Debit, Credit: x.Credit, SourceRow: x.SourceRow, Classification: classify(x.Account)})
		if starts(x.Account, "90.01") || starts(x.Account, "91.01") {
			d.Amount = x.Credit
			d.Classification = "Выручка / доходы"
			out.Revenue = append(out.Revenue, d)
		}
		if label := costLabel(x.Account); label != "" {
			d.Name = label
			if d.Name != "" && x.Name != "" && x.Name != accountTitle(x.Account) {
				d.Name += " — " + x.Name
			}
			d.Amount = x.Debit
			d.Classification = "Функциональный ОПиУ"
			out.Costs = append(out.Costs, d)
		}
		root := strings.Split(x.Account, ".")[0]
		if costAccum[root] != "" {
			d.Name = x.Name
			if d.Name == "" {
				d.Name = accountTitle(root)
			}
			d.Amount = x.Debit - x.Credit
			d.Classification = "Счёт формирования; не суммировать повторно"
			d.Comment = "Аналитика формирования затрат; не складывать с расходами счёта 90"
			out.Accumulation = append(out.Accumulation, d)
		}
	}
	out.Notes = []string{"Родительские счета с субсчетами не суммируются повторно: используется максимальная детализация.", "БУ и НУ показываются раздельно.", "Счета 20, 21, 23, 25, 26, 28, 29 и 44 выводятся отдельно и не прибавляются повторно к расходам счета 90.", "ОСВ по оборотам не всегда позволяет восстановить экономические элементы затрат. Для детальной классификации нужны субсчета и аналитика затрат.", "Результат до налога является расчётным и не заменяет проверку счёта 99 и закрывающих проводок."}
	out.Controls = buildControls(out, allAccounts)
	return out, nil
}
func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func titleFor(x AccountRow) string {
	if x.Name != "" {
		return x.Name
	}
	return accountTitle(x.Account)
}
func classify(a string) string {
	switch {
	case starts(a, "90.01") || starts(a, "91.01"):
		return "Выручка / доходы"
	case starts(a, "90.03"):
		return "НДС с продаж"
	case starts(a, "90.02"):
		return "Себестоимость продаж"
	case starts(a, "90.07") || strings.Split(a, ".")[0] == "44":
		return "Коммерческие расходы / расходы на продажу"
	case starts(a, "90.08") || strings.Split(a, ".")[0] == "26":
		return "Управленческие / общехозяйственные расходы"
	case starts(a, "91.02"):
		return "Прочие расходы"
	case costAccum[strings.Split(a, ".")[0]] != "":
		return "Формирование затрат — отдельно"
	case starts(a, "90.09") || starts(a, "91.09"):
		return "Закрывающий субсчёт — исключён"
	}
	return "Не классифицировано"
}

var costAccum = map[string]string{"20": "Основное производство", "21": "Полуфабрикаты собственного производства", "23": "Вспомогательные производства", "25": "Общепроизводственные расходы", "26": "Общехозяйственные расходы", "28": "Брак в производстве", "29": "Обслуживающие производства и хозяйства", "44": "Расходы на продажу"}

func costLabel(a string) string {
	for _, p := range []struct{ p, l string }{{"90.02", "Себестоимость продаж"}, {"90.07", "Коммерческие расходы"}, {"90.08", "Управленческие расходы"}, {"91.02", "Прочие расходы"}} {
		if starts(a, p.p) {
			return p.l
		}
	}
	return ""
}
func calcPnL(rows []AccountRow, b string) PnL {
	var p PnL
	for _, x := range rows {
		if x.Basis != b {
			continue
		}
		switch {
		case starts(x.Account, "90.01"):
			p.Revenue += x.Credit
		case starts(x.Account, "90.03"):
			p.VAT += x.Debit
		case starts(x.Account, "90.02"):
			p.COGS += x.Debit
		case starts(x.Account, "90.07"):
			p.Selling += x.Debit
		case starts(x.Account, "90.08"):
			p.Admin += x.Debit
		case starts(x.Account, "91.01"):
			p.OtherIncome += x.Credit
		case starts(x.Account, "91.02"):
			p.OtherExpense += x.Debit
		}
	}
	p.NetRevenue = p.Revenue - p.VAT
	if p.VAT == 0 {
		p.NetRevenue = p.Revenue
	}
	p.GrossProfit = p.NetRevenue - p.COGS
	p.SalesProfit = p.GrossProfit - p.Selling - p.Admin
	p.ProfitBeforeTax = p.SalesProfit + p.OtherIncome - p.OtherExpense
	if p.NetRevenue != 0 {
		p.Margin = p.SalesProfit / p.NetRevenue
	}
	return p
}
func buildControls(a *Analysis, acc map[string]bool) []Control {
	has := func(p string) bool {
		for x := range acc {
			if starts(x, p) {
				return true
			}
		}
		return false
	}
	yn := func(v bool) string {
		if v {
			return "Да"
		}
		return "Нет"
	}
	c := []Control{{"Исходный файл", a.File, "OK", "Файл обрабатывается локально; сетевые запросы отсутствуют"}, {"Лист ОСВ", a.Sheet, "OK", "Выбранный лист исходной книги"}, {"Период", a.Period, "Проверить", "Период определён по заголовку или имени файла"}, {"Формат", a.Format, "OK", "Распознанный формат входного файла"}, {"Строк распознано до устранения родительских итогов", strconv.Itoa(a.RawRows), "OK", "Строки по БУ/НУ учитываются раздельно"}, {"Строк после устранения иерархических дублей", strconv.Itoa(a.RowsCount), "OK", "Родительские строки не суммируются вместе с субсчетами"}, {"Базы учёта", strings.Join(a.Bases, ", "), "OK", "БУ и НУ не смешиваются"}, {"Счёт 90.01", yn(has("90.01")), status(has("90.01")), "Источник выручки по продажам"}, {"Счёт 90.03", yn(has("90.03")), status(has("90.03")), "Если НДС не выделен, выручка без НДС равна обороту 90.01 — допущение"}, {"Счета 90.02 / 90.07 / 90.08", yn(has("90.02") || has("90.07") || has("90.08")), status(has("90.02") || has("90.07") || has("90.08")), "Функциональные расходы по продажам"}, {"Счета 91.01 / 91.02", yn(has("91.01") || has("91.02")), status(has("91.01") || has("91.02")), "Прочие доходы и расходы"}, {"Счета затрат 20/23/25/26/44", "Отдельная аналитика", "OK", "Не прибавляются повторно к расходам счёта 90"}, {"ОСВ полная?", "Автоматически не подтверждается", "Проверить", "Если загружен только один счёт, программа формирует только доступную часть ОПиУ"}}
	return c
}
func status(b bool) string {
	if b {
		return "OK"
	}
	return "Нет данных"
}
func detectPeriod(g Grid, name string) string {
	var b strings.Builder
	for i := 0; i < len(g) && i < 10; i++ {
		for _, v := range g[i] {
			if v != nil {
				b.WriteString(fmt.Sprint(v))
				b.WriteByte(' ')
			}
		}
	}
	s := b.String()
	re := regexp.MustCompile(`(?i)(20\d{2})\s*г`)
	if m := re.FindStringSubmatch(s); len(m) > 1 {
		return m[1]
	}
	re = regexp.MustCompile(`\d{4}`)
	if m := re.FindString(s); m != "" {
		return m
	}
	return strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
}
func detectHeader(g Grid) int {
	best, score := -1, 0
	for i := 0; i < len(g) && i < 40; i++ {
		sc := 0
		for _, v := range g[i] {
			s := norm(v)
			if s == "счет" || s == "счёт" || s == "счет учета" || s == "счёт учета" {
				sc += 5
			}
			if strings.Contains(s, "оборот") {
				sc += 2
			}
			if strings.Contains(s, "сальдо") {
				sc++
			}
			if strings.Contains(s, "показател") {
				sc++
			}
		}
		if sc > score {
			best, score = i, sc
		}
	}
	if best < 0 {
		for i := 0; i < len(g) && i < 40; i++ {
			for _, v := range g[i] {
				if norm(v) == "счет" || norm(v) == "счёт" {
					return i
				}
			}
		}
	}
	if best < 0 {
		panic("Не удалось найти строку заголовка с колонкой «Счёт».")
	}
	return best
}

type columns struct{ Account, Basis, Debit, Credit int }

func findColumns(g Grid, hr int) columns {
	n := 0
	for _, r := range g {
		if len(r) > n {
			n = len(r)
		}
	}
	labels := make([]string, n)
	for c := 0; c < n; c++ {
		for r := max(0, hr-3); r < min(len(g), hr+4); r++ {
			if c < len(g[r]) && g[r][c] != nil {
				labels[c] += " " + norm(g[r][c])
			}
		}
	}
	co := columns{Account: -1, Basis: -1, Debit: -1, Credit: -1}
	for c, l := range labels {
		if co.Account < 0 && (strings.Contains(l, "счет") || strings.Contains(l, "счёт")) {
			co.Account = c
		}
		if co.Basis < 0 && (strings.Contains(l, "показател") || strings.TrimSpace(l) == "бу" || strings.TrimSpace(l) == "ну") {
			co.Basis = c
		}
	}
	for r := max(0, hr-2); r < min(len(g), hr+5); r++ {
		for c, v := range g[r] {
			s := norm(v)
			if s == "дебет" {
				parent := ""
				for rr := max(0, r-3); rr < r; rr++ {
					if c < len(g[rr]) {
						parent += " " + norm(g[rr][c])
					}
					if c > 0 && c-1 < len(g[rr]) && g[rr][c-1] != nil {
						parent += " " + norm(g[rr][c-1])
					}
				}
				if strings.Contains(parent, "оборот") {
					co.Debit = c
				}
			}
			if s == "кредит" {
				parent := ""
				for rr := max(0, r-3); rr < r; rr++ {
					if c < len(g[rr]) {
						parent += " " + norm(g[rr][c])
					}
					if c > 0 && c-1 < len(g[rr]) && g[rr][c-1] != nil {
						parent += " " + norm(g[rr][c-1])
					}
				}
				if strings.Contains(parent, "оборот") {
					co.Credit = c
				}
			}
		}
	}
	if co.Account < 0 {
		co.Account = 0
	}
	if co.Basis < 0 && n > 1 {
		co.Basis = 1
	}
	if co.Debit < 0 || co.Credit < 0 {
		if n >= 6 {
			co.Debit, co.Credit = 4, 5
		} else {
			nums := []int{}
			for c := 0; c < n; c++ {
				if c != co.Account && c != co.Basis {
					nums = append(nums, c)
				}
			}
			if len(nums) < 2 {
				panic("Не удалось определить обороты Дт/Кт")
			}
			co.Debit, co.Credit = nums[len(nums)-2], nums[len(nums)-1]
		}
	}
	return co
}

// XLSX reader (OOXML). It supports shared strings, inline strings and numeric cells.
type xWb struct {
	Sheets []struct {
		Name string `xml:"name,attr"`
		RID  string `xml:"id,attr"`
	} `xml:"sheets>sheet"`
}
type xRels struct {
	Rels []struct {
		ID     string `xml:"Id,attr"`
		Target string `xml:"Target,attr"`
	} `xml:"Relationship"`
}
type xSheet struct {
	Rows []struct {
		Cells []struct {
			Ref  string `xml:"r,attr"`
			Type string `xml:"t,attr"`
			V    string `xml:"v"`
			IS   struct {
				T    string `xml:"t"`
				Runs []struct {
					T string `xml:"t"`
				} `xml:"r"`
			} `xml:"is"`
		} `xml:"c"`
	} `xml:"sheetData>row"`
}
type xSST struct {
	Items []struct {
		T    string `xml:"t"`
		Runs []struct {
			T string `xml:"t"`
		} `xml:"r"`
	} `xml:"si"`
}

func readXLSX(data []byte, want string) ([]string, Grid, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, fmt.Errorf("Файл не является корректной книгой Excel (.xlsx/.xlsm): %w", err)
	}
	files := map[string]*zip.File{}
	for _, f := range z.File {
		files[f.Name] = f
	}
	read := func(n string) ([]byte, error) {
		f := files[n]
		if f == nil {
			return nil, fmt.Errorf("В книге отсутствует %s", n)
		}
		r, e := f.Open()
		if e != nil {
			return nil, e
		}
		defer r.Close()
		return ioReadAll(r, 100<<20)
	}
	wbB, err := read("xl/workbook.xml")
	if err != nil {
		return nil, nil, err
	}
	var wb xWb
	if err = xml.Unmarshal(wbB, &wb); err != nil {
		return nil, nil, err
	}
	relB, err := read("xl/_rels/workbook.xml.rels")
	if err != nil {
		return nil, nil, err
	}
	var rel xRels
	if err = xml.Unmarshal(relB, &rel); err != nil {
		return nil, nil, err
	}
	relMap := map[string]string{}
	for _, r := range rel.Rels {
		t := strings.TrimPrefix(r.Target, "/")
		if !strings.HasPrefix(t, "xl/") {
			t = "xl/" + t
		}
		relMap[r.ID] = filepath.ToSlash(t)
	}
	names := []string{}
	selected := -1
	for i, s := range wb.Sheets {
		names = append(names, s.Name)
		if want != "" && s.Name == want {
			selected = i
		}
	}
	if len(wb.Sheets) == 0 {
		return nil, nil, errors.New("В книге не найдены листы")
	}
	if want == "" {
		selected = 0
	}
	if selected < 0 {
		return names, nil, fmt.Errorf("Лист «%s» не найден", want)
	}
	shared := []string{}
	if files["xl/sharedStrings.xml"] != nil {
		b, e := read("xl/sharedStrings.xml")
		if e == nil {
			var sst xSST
			if xml.Unmarshal(b, &sst) == nil {
				for _, it := range sst.Items {
					v := it.T
					for _, run := range it.Runs {
						v += run.T
					}
					shared = append(shared, v)
				}
			}
		}
	}
	target := relMap[wb.Sheets[selected].RID]
	if target == "" {
		return names, nil, errors.New("Не найдена ссылка на лист книги")
	}
	b, err := read(target)
	if err != nil {
		return names, nil, err
	}
	var sh xSheet
	if err = xml.Unmarshal(b, &sh); err != nil {
		return names, nil, err
	}
	grid := Grid{}
	for _, row := range sh.Rows {
		maxc := 0
		type pair struct {
			c int
			v Cell
		}
		items := []pair{}
		for _, c := range row.Cells {
			col := cellCol(c.Ref)
			if col < 0 {
				continue
			}
			var val Cell
			switch c.Type {
			case "s":
				idx, _ := strconv.Atoi(c.V)
				if idx >= 0 && idx < len(shared) {
					val = shared[idx]
				} else {
					val = ""
				}
			case "inlineStr":
				v := c.IS.T
				for _, run := range c.IS.Runs {
					v += run.T
				}
				val = v
			case "str", "e":
				val = c.V
			case "b":
				val = c.V == "1"
			default:
				if c.V != "" {
					f, e := strconv.ParseFloat(c.V, 64)
					if e == nil {
						val = f
					} else {
						val = c.V
					}
				}
			}
			items = append(items, pair{col, val})
			if col > maxc {
				maxc = col
			}
		}
		out := make([]Cell, maxc+1)
		for _, p := range items {
			out[p.c] = p.v
		}
		grid = append(grid, out)
	}
	return names, grid, nil
}
func ioReadAll(r io.Reader, lim int64) ([]byte, error) {
	var b bytes.Buffer
	n, e := io.Copy(&b, io.LimitReader(r, lim+1))
	if e != nil {
		return nil, e
	}
	if n > lim {
		return nil, errors.New("внутренний файл Excel превышает лимит")
	}
	return b.Bytes(), nil
}
func cellCol(ref string) int {
	n := 0
	for _, r := range ref {
		if r >= 'A' && r <= 'Z' {
			n = n*26 + int(r-'A'+1)
		} else if r >= 'a' && r <= 'z' {
			n = n*26 + int(r-'a'+1)
		} else {
			break
		}
	}
	return n - 1
}

// BIFF8 .xls reader for ordinary 512-byte OLE workbooks produced by Excel/1C.
func readXLS(data []byte, want string) ([]string, Grid, error) {
	stream, err := oleWorkbook(data)
	if err != nil {
		return nil, nil, fmt.Errorf("Не удалось прочитать старый .xls: %w. Откройте файл в Excel и сохраните как .xlsx.", err)
	}
	return parseBIFF(stream, want)
}

const (
	oleFree = 0xFFFFFFFF
	oleEnd  = 0xFFFFFFFE
	oleFat  = 0xFFFFFFFD
	oleDif  = 0xFFFFFFFC
)

func oleWorkbook(b []byte) ([]byte, error) {
	if len(b) < 512 || !bytes.Equal(b[:8], []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}) {
		return nil, errors.New("неверная сигнатура OLE")
	}
	ss := 1 << binary.LittleEndian.Uint16(b[30:32])
	miniSize := 1 << binary.LittleEndian.Uint16(b[32:34])
	if ss != 512 && ss != 4096 {
		return nil, errors.New("неподдерживаемый размер сектора OLE")
	}
	sector := func(id uint32) ([]byte, error) {
		off := int64(512) + int64(id)*int64(ss)
		if id >= 0xFFFFFFFA || off < 0 || off+int64(ss) > int64(len(b)) {
			return nil, errors.New("сектор OLE за пределами файла")
		}
		return b[off : off+int64(ss)], nil
	}
	fatCount := binary.LittleEndian.Uint32(b[44:48])
	dirStart := binary.LittleEndian.Uint32(b[48:52])
	miniCut := binary.LittleEndian.Uint32(b[56:60])
	miniFatStart := binary.LittleEndian.Uint32(b[60:64])
	miniFatCount := binary.LittleEndian.Uint32(b[64:68])
	difatStart := binary.LittleEndian.Uint32(b[68:72])
	difatCount := binary.LittleEndian.Uint32(b[72:76])
	ids := []uint32{}
	for i := 0; i < 109; i++ {
		x := binary.LittleEndian.Uint32(b[76+i*4 : 80+i*4])
		if x < 0xFFFFFFFA {
			ids = append(ids, x)
		}
	}
	cur := difatStart
	for n := uint32(0); n < difatCount && cur < 0xFFFFFFFA; n++ {
		s, e := sector(cur)
		if e != nil {
			return nil, e
		}
		for i := 0; i < ss/4-1; i++ {
			x := binary.LittleEndian.Uint32(s[i*4 : i*4+4])
			if x < 0xFFFFFFFA {
				ids = append(ids, x)
			}
		}
		cur = binary.LittleEndian.Uint32(s[ss-4 : ss])
	}
	if uint32(len(ids)) < fatCount {
		return nil, errors.New("неполная DIFAT/FAT")
	}
	fat := []uint32{}
	for i := uint32(0); i < fatCount; i++ {
		s, e := sector(ids[i])
		if e != nil {
			return nil, e
		}
		for j := 0; j < ss/4; j++ {
			fat = append(fat, binary.LittleEndian.Uint32(s[j*4:j*4+4]))
		}
	}
	readChain := func(start uint32, table []uint32, limit int) ([]byte, error) {
		out := []byte{}
		seen := map[uint32]bool{}
		cur := start
		for cur < 0xFFFFFFFA {
			if int(cur) >= len(table) || seen[cur] || len(seen) > limit {
				return nil, errors.New("повреждена цепочка секторов OLE")
			}
			seen[cur] = true
			s, e := sector(cur)
			if e != nil {
				return nil, e
			}
			out = append(out, s...)
			cur = table[cur]
		}
		return out, nil
	}
	dir, e := readChain(dirStart, fat, 1_000_000)
	if e != nil {
		return nil, e
	}
	var rootStart, rootSize, wbStart, wbSize uint64
	for i := 0; i+128 <= len(dir); i += 128 {
		ent := dir[i : i+128]
		nl := int(binary.LittleEndian.Uint16(ent[64:66]))
		if nl < 2 || nl > 64 {
			continue
		}
		nm := decodeUTF16(ent[:nl-2])
		typ := ent[66]
		st := uint64(binary.LittleEndian.Uint32(ent[116:120]))
		sz := binary.LittleEndian.Uint64(ent[120:128])
		if typ == 5 && nm == "Root Entry" {
			rootStart, rootSize = st, sz
		}
		if typ == 2 && (nm == "Workbook" || nm == "Book") {
			wbStart, wbSize = st, sz
		}
	}
	if wbSize == 0 {
		return nil, errors.New("поток Workbook не найден")
	}
	if wbSize >= uint64(miniCut) {
		v, e := readChain(uint32(wbStart), fat, 1_000_000)
		if e != nil {
			return nil, e
		}
		return v[:min(int(wbSize), len(v))], nil
	}
	if miniFatCount == 0 {
		return nil, errors.New("мини-поток Workbook не поддерживается в этой книге")
	}
	mfRaw, e := readChain(miniFatStart, fat, int(miniFatCount)+1)
	if e != nil {
		return nil, e
	}
	mf := []uint32{}
	for i := 0; i+4 <= len(mfRaw) && uint32(len(mf))/(uint32(ss/4)) < miniFatCount; i += 4 {
		mf = append(mf, binary.LittleEndian.Uint32(mfRaw[i:i+4]))
	}
	root, e := readChain(uint32(rootStart), fat, 1_000_000)
	if e != nil {
		return nil, e
	}
	root = root[:min(int(rootSize), len(root))]
	out := []byte{}
	cur = uint32(wbStart)
	seen := map[uint32]bool{}
	for cur < 0xFFFFFFFA {
		if int(cur) >= len(mf) || seen[cur] {
			return nil, errors.New("повреждена цепочка мини-секторов")
		}
		seen[cur] = true
		off := int(cur) * miniSize
		if off+miniSize > len(root) {
			return nil, errors.New("мини-сектор за пределами потока")
		}
		out = append(out, root[off:off+miniSize]...)
		cur = mf[cur]
	}
	return out[:min(int(wbSize), len(out))], nil
}
func decodeUTF16(b []byte) string {
	u := []uint16{}
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, binary.LittleEndian.Uint16(b[i:i+2]))
	}
	return string(runeSlice(u))
}
func runeSlice(u []uint16) []rune {
	r := []rune{}
	for i := 0; i < len(u); i++ {
		x := u[i]
		if x >= 0xD800 && x <= 0xDBFF && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] <= 0xDFFF {
			r = append(r, rune(0x10000+(uint32(x-0xD800)<<10)+uint32(u[i+1]-0xDC00)))
			i++
		} else {
			r = append(r, rune(x))
		}
	}
	return r
}

type biffRec struct {
	typ  uint16
	data []byte
	pos  int
}
type biffSheet struct {
	name   string
	offset int
}

func parseBIFF(b []byte, want string) ([]string, Grid, error) {
	recs := []biffRec{}
	for p := 0; p+4 <= len(b); {
		t := binary.LittleEndian.Uint16(b[p : p+2])
		n := int(binary.LittleEndian.Uint16(b[p+2 : p+4]))
		if p+4+n > len(b) {
			return nil, nil, errors.New("обрезанная запись BIFF")
		}
		recs = append(recs, biffRec{t, b[p+4 : p+4+n], p})
		p += 4 + n
	}
	stringsTable := []string{}
	sheets := []biffSheet{}
	inGlobals := true
	for _, r := range recs {
		if r.typ == 0x0085 && len(r.data) >= 8 {
			d := r.data
			off := int(binary.LittleEndian.Uint32(d[:4]))
			l := int(d[6])
			opts := d[7]
			name := ""
			if len(d) >= 8+l {
				if opts&1 != 0 {
					name = decodeUTF16(d[8 : 8+l*2])
				} else {
					name = string(d[8 : 8+l])
				}
			}
			sheets = append(sheets, biffSheet{name, off})
		}
		if r.typ == 0x00FC {
			var e error
			stringsTable, e = parseSST(r.data)
			if e != nil {
				return nil, nil, fmt.Errorf("ошибка таблицы строк BIFF: %w", e)
			}
		}
		if r.typ == 0x000A && inGlobals {
			inGlobals = false
		}
	}
	if len(sheets) == 0 {
		return nil, nil, errors.New("листы BIFF не найдены")
	}
	names := []string{}
	sel := -1
	for i, s := range sheets {
		names = append(names, s.name)
		if want != "" && want == s.name {
			sel = i
		}
	}
	if want == "" {
		sel = 0
	}
	if sel < 0 {
		return names, nil, fmt.Errorf("лист «%s» не найден", want)
	}
	off := sheets[sel].offset
	grid := Grid{}
	maxRow := 0
	for _, r := range recs {
		if r.pos < off {
			continue
		}
		if r.typ == 0x000A {
			break
		}
		if len(r.data) < 6 {
			continue
		}
		d := r.data
		row := int(binary.LittleEndian.Uint16(d[0:2]))
		col := int(binary.LittleEndian.Uint16(d[2:4]))
		if row > 100000 || col > 1000 {
			continue
		}
		for len(grid) <= row {
			grid = append(grid, GridRow())
		}
		if row > maxRow {
			maxRow = row
		}
		set := func(v Cell) {
			for len(grid[row]) <= col {
				grid[row] = append(grid[row], nil)
			}
			grid[row][col] = v
		}
		switch r.typ {
		case 0x00FD:
			if len(d) >= 10 {
				idx := int(binary.LittleEndian.Uint32(d[6:10]))
				if idx >= 0 && idx < len(stringsTable) {
					set(stringsTable[idx])
				}
			}
		case 0x0203:
			if len(d) >= 14 {
				set(math.Float64frombits(binary.LittleEndian.Uint64(d[6:14])))
			}
		case 0x027E:
			if len(d) >= 10 {
				set(decodeRK(binary.LittleEndian.Uint32(d[6:10])))
			}
		case 0x00BD:
			if len(d) >= 6 {
				last := int(binary.LittleEndian.Uint16(d[len(d)-2:]))
				pos := 4
				for c := col; c <= last && pos+6 <= len(d)-2; c++ {
					rk := binary.LittleEndian.Uint32(d[pos+2 : pos+6])
					for len(grid[row]) <= c {
						grid[row] = append(grid[row], nil)
					}
					grid[row][c] = decodeRK(rk)
					pos += 6
				}
			}
		case 0x0204:
			if len(d) >= 8 {
				v, _, e := readBiffString(d[6:])
				if e == nil {
					set(v)
				}
			}
		case 0x00BE:
			if len(d) >= 10 {
				v := binary.LittleEndian.Uint32(d[6:10])
				set(float64(v))
			}
		}
	}
	if len(grid) == 0 {
		return names, nil, errors.New("в BIFF листе не найдены ячейки")
	}
	return names, grid, nil
}
func GridRow() []Cell { return []Cell{} }
func decodeRK(r uint32) float64 {
	var v float64
	if r&2 != 0 {
		iv := int32(r & 0xFFFFFFFC)
		v = float64(iv >> 2)
	} else {
		bits := uint64(r&0xFFFFFFFC) << 32
		v = math.Float64frombits(bits)
	}
	if r&1 != 0 {
		v /= 100
	}
	return v
}
func readBiffString(d []byte) (string, int, error) {
	if len(d) < 3 {
		return "", 0, errors.New("короткая строка")
	}
	n := int(binary.LittleEndian.Uint16(d[:2]))
	flags := d[2]
	p := 3
	if n < 0 || n > len(d)*2 {
		return "", 0, errors.New("неверная длина строки")
	}
	if flags&8 != 0 {
		if p+2 > len(d) {
			return "", 0, errors.New("строка BIFF обрезана")
		}
		runs := int(binary.LittleEndian.Uint16(d[p : p+2]))
		p += 2
		_ = runs
	}
	if flags&4 != 0 {
		if p+4 > len(d) {
			return "", 0, errors.New("строка BIFF обрезана")
		}
		ext := int(binary.LittleEndian.Uint32(d[p : p+4]))
		p += 4
		_ = ext
	}
	sz := n
	if flags&1 != 0 {
		sz *= 2
	}
	if p+sz > len(d) {
		return "", 0, errors.New("данные строки BIFF обрезаны")
	}
	if flags&1 != 0 {
		return decodeUTF16(d[p : p+sz]), p + sz, nil
	}
	return string(d[p : p+sz]), p + sz, nil
}
func parseSST(d []byte) ([]string, error) {
	if len(d) < 8 {
		return nil, errors.New("короткая запись SST")
	}
	total := int(binary.LittleEndian.Uint32(d[:4]))
	unique := int(binary.LittleEndian.Uint32(d[4:8]))
	_ = total
	if unique > 100000 {
		return nil, errors.New("слишком много строк SST")
	}
	p := 8
	out := make([]string, 0, unique)
	for i := 0; i < unique; i++ {
		if p+3 > len(d) {
			return nil, errors.New("SST содержит CONTINUE или обрезанные строки")
		}
		n := int(binary.LittleEndian.Uint16(d[p : p+2]))
		flags := d[p+2]
		p += 3
		runs, ext := 0, 0
		if flags&8 != 0 {
			if p+2 > len(d) {
				return nil, errors.New("обрезанная SST")
			}
			runs = int(binary.LittleEndian.Uint16(d[p : p+2]))
			p += 2
		}
		if flags&4 != 0 {
			if p+4 > len(d) {
				return nil, errors.New("обрезанная SST")
			}
			ext = int(binary.LittleEndian.Uint32(d[p : p+4]))
			p += 4
		}
		sz := n
		if flags&1 != 0 {
			sz *= 2
		}
		if p+sz+runs*4+ext > len(d) {
			return nil, errors.New("SST содержит длинную строку с CONTINUE; эта форма пока не поддерживается")
		}
		if flags&1 != 0 {
			out = append(out, decodeUTF16(d[p:p+sz]))
		} else {
			out = append(out, string(d[p:p+sz]))
		}
		p += sz + runs*4 + ext
	}
	return out, nil
}
