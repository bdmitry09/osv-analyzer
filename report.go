package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
)

type sheetData struct {
	name   string
	rows   [][]any
	widths []float64
	freeze string
	merge  string
}

func BuildXLSX(a *Analysis, source string) ([]byte, error) {
	pnlRows := [][]any{{"Управленческий ОПиУ по данным ОСВ"}, {"Источник", source}, {"Лист ОСВ", a.Sheet}, {"Период", a.Period}, {"Формат", a.Format}, {"Методика", "По оборотам выбранных счетов; суммы не являются аудиторски подтверждённой отчётностью"}, {}, {"Показатель", "БУ", "НУ", "Без разделения", "Методика / примечание"}}
	type metric struct{ label, key, note string }
	metrics := []metric{{"Выручка до НДС", "revenue", "Кредитовый оборот 90.01"}, {"НДС с продаж", "vat", "Дебетовый оборот 90.03"}, {"Выручка без НДС", "net", "Выручка до НДС минус НДС с продаж"}, {"Себестоимость продаж", "cogs", "Дебетовый оборот 90.02"}, {"Валовая прибыль", "gross", "Выручка без НДС минус себестоимость"}, {"Коммерческие расходы", "selling", "Дебетовый оборот 90.07"}, {"Управленческие расходы", "admin", "Дебетовый оборот 90.08"}, {"Прибыль от продаж (расчётная)", "sales", "Валовая прибыль минус коммерческие и управленческие расходы"}, {"Прочие доходы", "otherin", "Кредитовый оборот 91.01"}, {"Прочие расходы", "otherout", "Дебетовый оборот 91.02"}, {"Результат до налога (расчётный)", "pbt", "Не заменяет сверку со счётом 99"}}
	for _, m := range metrics {
		row := []any{m.label}
		for _, b := range []string{"БУ", "НУ", "Без разделения"} {
			if p, ok := a.PnL[b]; ok {
				row = append(row, pnlValue(p, m.key))
			} else {
				row = append(row, "—")
			}
		}
		row = append(row, m.note)
		pnlRows = append(pnlRows, row)
	}
	margin := []any{"Рентабельность продаж"}
	for _, b := range []string{"БУ", "НУ", "Без разделения"} {
		if p, ok := a.PnL[b]; ok {
			margin = append(margin, p.Margin)
		} else {
			margin = append(margin, "—")
		}
	}
	margin = append(margin, "Расчётная прибыль от продаж / выручка без НДС")
	pnlRows = append(pnlRows, margin, []any{}, []any{"Единица измерения", "Валюта исходной ОСВ; обычно рубли"}, []any{"Важно", "Счета 20/21/23/25/26/28/29/44 — дополнительная расшифровка формирования затрат, не суммировать повторно с расходами счёта 90."})

	rev := [][]any{{"Выручка и прочие доходы по счетам"}, {}, {"База учёта", "Счёт", "Наименование", "Кредитовый оборот", "Дебетовый оборот", "Включено в доходы"}}
	for _, d := range a.Revenue {
		rev = append(rev, []any{d.Basis, d.Account, choose(d.Name, accountTitle(d.Account)), d.Credit, d.Debit, d.Amount})
	}
	if len(rev) == 3 {
		rev = append(rev, []any{"Счета 90.01 / 91.01 не найдены"})
	}
	cost := [][]any{{"Расходы по функциональному назначению"}, {}, {"База учёта", "Счёт", "Наименование / функция", "Дебетовый оборот", "Кредитовый оборот", "Сумма в ОПиУ", "Правило"}}
	for _, d := range a.Costs {
		cost = append(cost, []any{d.Basis, d.Account, choose(d.Name, accountTitle(d.Account)), d.Debit, d.Credit, d.Amount, "Дебетовый оборот счёта"})
	}
	if len(cost) == 3 {
		cost = append(cost, []any{"Счета затрат 90.02 / 90.07 / 90.08 / 91.02 не найдены"})
	}
	accum := [][]any{{"Затраты на счетах формирования и распределения"}, {"Важно: эти обороты показаны отдельно и НЕ прибавляются к затратам ОПиУ, чтобы избежать двойного счёта после списания на 90.02 / 90.07 / 90.08."}, {}, {"База учёта", "Счёт", "Наименование", "Дебетовый оборот", "Кредитовый оборот", "Разница Дт−Кт", "Пояснение"}}
	for _, d := range a.Accumulation {
		accum = append(accum, []any{d.Basis, d.Account, choose(d.Name, accountTitle(strings.Split(d.Account, ".")[0])), d.Debit, d.Credit, d.Amount, d.Comment})
	}
	if len(accum) == 4 {
		accum = append(accum, []any{"Счета 20/21/23/25/26/28/29/44 не обнаружены"})
	}
	raw := [][]any{{"Детализация распознанных строк ОСВ"}, {}, {"База учёта", "Счёт", "Наименование", "Дебетовый оборот", "Кредитовый оборот", "Классификация", "Строка источника", "Комментарий"}}
	for _, d := range a.All {
		raw = append(raw, []any{d.Basis, d.Account, d.Name, d.Debit, d.Credit, d.Classification, d.SourceRow, "Родительские счета с детализацией не дублируются"})
	}
	checks := [][]any{{"Контроли, методология и ограничения"}, {}, {"Контроль / параметр", "Значение", "Статус", "Комментарий"}}
	for _, c := range a.Controls {
		checks = append(checks, []any{c.Name, c.Value, c.Status, c.Note})
	}
	for _, n := range a.Notes {
		checks = append(checks, []any{"Методологическое примечание", n, "Информация", ""})
	}
	sheets := []sheetData{{"ОПиУ", pnlRows, []float64{38, 18, 18, 22, 65}, "A8", "A1:E1"}, {"Выручка по видам", rev, []float64{18, 16, 42, 20, 20, 22}, "A4", "A1:F1"}, {"Затраты по видам", cost, []float64{18, 16, 42, 20, 20, 22, 30}, "A4", "A1:G1"}, {"Затраты по счетам", accum, []float64{18, 16, 42, 20, 20, 22, 54}, "A5", "A1:G1"}, {"Детализация ОСВ", raw, []float64{18, 16, 42, 20, 20, 42, 18, 48}, "A4", "A1:H1"}, {"Контроли и примечания", checks, []float64{46, 44, 20, 80}, "A4", "A1:D1"}}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := map[string]string{}
	files["[Content_Types].xml"] = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>`
	for i := range sheets {
		files[fmt.Sprintf("/xl/worksheets/sheet%d.xml", i+1)] = "application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"
	}
	files["[Content_Types].xml"] += `</Types>`
	files["_rels/.rels"] = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`
	var wb strings.Builder
	wb.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>`)
	var rels strings.Builder
	rels.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for i, s := range sheets {
		id := i + 1
		wb.WriteString(`<sheet name="` + xmlEsc(s.name) + `" sheetId="` + strconv.Itoa(id) + `" r:id="rId` + strconv.Itoa(id) + `"/>`)
		rels.WriteString(`<Relationship Id="rId` + strconv.Itoa(id) + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet` + strconv.Itoa(id) + `.xml"/>`)
	}
	wb.WriteString(`</sheets><calcPr calcId="191029" fullCalcOnLoad="1" forceFullCalc="1"/></workbook>`)
	rels.WriteString(`<Relationship Id="rId` + strconv.Itoa(len(sheets)+1) + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`)
	files["xl/workbook.xml"] = wb.String()
	files["xl/_rels/workbook.xml.rels"] = rels.String()
	files["xl/styles.xml"] = stylesXML()
	for i, s := range sheets {
		files[fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1)] = makeSheetXML(s)
	}
	for name, content := range files {
		w, e := zw.Create(name)
		if e != nil {
			return nil, e
		}
		if _, e = w.Write([]byte(content)); e != nil {
			return nil, e
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
func pnlValue(p PnL, k string) any {
	switch k {
	case "revenue":
		return p.Revenue
	case "vat":
		return p.VAT
	case "net":
		return p.NetRevenue
	case "cogs":
		return p.COGS
	case "gross":
		return p.GrossProfit
	case "selling":
		return p.Selling
	case "admin":
		return p.Admin
	case "sales":
		return p.SalesProfit
	case "otherin":
		return p.OtherIncome
	case "otherout":
		return p.OtherExpense
	case "pbt":
		return p.ProfitBeforeTax
	}
	return 0
}
func choose(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
func xmlEsc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
func colName(n int) string {
	s := ""
	for n > 0 {
		n--
		s = string(rune('A'+n%26)) + s
		n /= 26
	}
	return s
}
func makeSheetXML(s sheetData) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetViews><sheetView workbookViewId="0"><pane ySplit="`)
	freeze := 1
	if s.freeze != "" {
		if strings.HasPrefix(s.freeze, "A") {
			n, _ := strconv.Atoi(strings.TrimPrefix(s.freeze, "A"))
			freeze = n - 1
		}
	}
	b.WriteString(strconv.Itoa(freeze))
	b.WriteString(`" topLeftCell="A` + strconv.Itoa(freeze+1) + `" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><cols>`)
	for i, w := range s.widths {
		b.WriteString(`<col min="` + strconv.Itoa(i+1) + `" max="` + strconv.Itoa(i+1) + `" width="` + strconv.FormatFloat(w, 'f', 1, 64) + `" customWidth="1"/>`)
	}
	b.WriteString(`</cols><sheetData>`)
	for ri, row := range s.rows {
		r := ri + 1
		b.WriteString(`<row r="` + strconv.Itoa(r) + `">`)
		for ci, v := range row {
			if v == nil {
				continue
			}
			ref := colName(ci+1) + strconv.Itoa(r)
			style := 0
			switch {
			case r == 1:
				style = 1
			case (s.name == "ОПиУ" && r == 8) || (s.name != "ОПиУ" && ((s.name == "Затраты по счетам" && r == 4) || (s.name != "Затраты по счетам" && r == 3))):
				style = 2
			case isNumeric(v):
				style = 3
				if s.name == "ОПиУ" && ri == len(s.rows)-4 && ci > 0 && ci < 4 {
					style = 4
				}
			case s.name == "ОПиУ" && r >= 9 && r <= 19 && ci == 0:
				style = 5
			}
			if isNumeric(v) {
				b.WriteString(`<c r="` + ref + `" s="` + strconv.Itoa(style) + `"><v>` + strconv.FormatFloat(number(v), 'f', -1, 64) + `</v></c>`)
			} else {
				str := fmt.Sprint(v)
				b.WriteString(`<c r="` + ref + `" s="` + strconv.Itoa(style) + `" t="inlineStr"><is><t xml:space="preserve">` + xmlEsc(str) + `</t></is></c>`)
			}
		}
		b.WriteString(`</row>`)
	}
	b.WriteString(`</sheetData>`)
	if s.merge != "" {
		b.WriteString(`<mergeCells count="1"><mergeCell ref="` + s.merge + `"/></mergeCells>`)
	}
	b.WriteString(`<pageMargins left="0.25" right="0.25" top="0.5" bottom="0.5" header="0.2" footer="0.2"/></worksheet>`)
	return b.String()
}
func isNumeric(v any) bool {
	switch v.(type) {
	case int, int64, float64, float32:
		return true
	}
	return false
}
func number(v any) float64 {
	switch x := v.(type) {
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case float64:
		return x
	case float32:
		return float64(x)
	}
	return 0
}
func stylesXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><numFmts count="2"><numFmt numFmtId="164" formatCode="#,##0.00;[Red](#,##0.00);-"/><numFmt numFmtId="165" formatCode="0.00%"/></numFmts><fonts count="4"><font><sz val="10"/><name val="Arial"/></font><font><b/><sz val="15"/><color rgb="FFFFFFFF"/><name val="Arial"/></font><font><b/><sz val="10"/><color rgb="FFFFFFFF"/><name val="Arial"/></font><font><b/><sz val="10"/><name val="Arial"/></font></fonts><fills count="4"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FF17365D"/><bgColor indexed="64"/></patternFill></fill><fill><patternFill patternType="solid"><fgColor rgb="FF1F4E78"/><bgColor indexed="64"/></patternFill></fill></fills><borders count="2"><border><left/><right/><top/><bottom/><diagonal/></border><border><bottom style="thin"><color rgb="FFD9E1F2"/></bottom><left/><right/><top/><diagonal/></border></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="6"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="2" borderId="0" xfId="0" applyFont="1" applyFill="1"/><xf numFmtId="0" fontId="2" fillId="3" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1"/><xf numFmtId="164" fontId="0" fillId="0" borderId="1" xfId="0" applyNumberFormat="1"/><xf numFmtId="165" fontId="3" fillId="0" borderId="1" xfId="0" applyNumberFormat="1"/><xf numFmtId="0" fontId="3" fillId="0" borderId="1" xfId="0" applyFont="1"/></cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`
}

var _ io.Writer
var _ = zip.ErrChecksum
