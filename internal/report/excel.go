// Package report writes the outcome of a run as an Excel workbook.
package report

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/K0I05/its-exercisers/internal/exercise"
	"github.com/K0I05/its-exercisers/internal/mib"
	"github.com/K0I05/its-exercisers/internal/snmp"
)

const font = "Arial"

// colors are a fill and a text color for each verdict.
var colors = map[exercise.Verdict][2]string{
	exercise.Pass: {"C6E7CE", "14532D"}, exercise.Fail: {"F8C9C4", "7F1D1D"}, exercise.NotSupported: {"E2E5EA", "374151"},
	exercise.NotTested: {"FCE8B2", "713F12"}, exercise.NotApplicable: {"F3F4F6", "6B7280"},
}

var meaning = map[exercise.Verdict]string{
	exercise.Pass:          "Everything the program could check about it is right.",
	exercise.Fail:          "Something the standard asks for is missing or wrong.",
	exercise.NotSupported:  "The sign does not offer it, and the standard allows that. Your specification may still ask for it.",
	exercise.NotTested:     "Needs a test that was not switched on, or a person at the sign. The explanation says which.",
	exercise.NotApplicable: "It is about another kind of sign.",
}

var levels = map[exercise.Level]string{
	exercise.Read:    "Reading only. Nothing on the sign was changed.",
	exercise.Store:   "Reading, and storing test messages and settings. What the sign showed was not changed on purpose.",
	exercise.Display: "Everything, including showing test messages on the sign.",
}

type book struct {
	*excelize.File
	styles map[string]int
	err    error
}

func (b *book) check(err error) {
	if b.err == nil {
		b.err = err
	}
}

func (b *book) style(name string, s excelize.Style) {
	if s.Font == nil {
		s.Font = &excelize.Font{}
	}
	s.Font.Family = font
	if s.Font.Size == 0 {
		s.Font.Size = 10
	}
	id, err := b.NewStyle(&s)
	b.check(err)
	b.styles[name] = id
}

func cell(col, row int) string {
	name, err := excelize.CoordinatesToCellName(col, row)
	if err != nil {
		panic(err)
	}
	return name
}

// put writes one cell. Text stays text, whatever it starts with.
func (b *book) put(sheet string, col, row int, value any, style string) {
	at := cell(col, row)
	if s, ok := value.(string); ok {
		if r := []rune(s); len(r) > 32000 {
			s = string(r[:32000]) + " … (cut off here, an Excel cell holds no more)"
		}
		b.check(b.SetCellStr(sheet, at, s))
	} else {
		b.check(b.SetCellValue(sheet, at, value))
	}
	b.check(b.SetCellStyle(sheet, at, at, b.styles[style]))
}

// table starts a sheet with a header row that stays in sight and can filter.
func (b *book) table(sheet string, rows int, columns ...column) {
	_, err := b.NewSheet(sheet)
	b.check(err)
	for i, c := range columns {
		name, _ := excelize.ColumnNumberToName(i + 1)
		b.check(b.SetColWidth(sheet, name, name, c.width))
		b.put(sheet, i+1, 1, c.name, "head")
	}
	b.check(b.SetRowHeight(sheet, 1, 24))
	b.check(b.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}))
	b.check(b.AutoFilter(sheet, "A1:"+cell(len(columns), max(2, rows+1)), nil))
	b.printed(sheet)
	b.check(b.SetDefinedName(&excelize.DefinedName{Name: "_xlnm.Print_Titles", RefersTo: "'" + sheet + "'!$1:$1", Scope: sheet}))
}

// printed makes a sheet one page wide on paper.
func (b *book) printed(sheet string) {
	b.check(b.SetPageLayout(sheet, &excelize.PageLayoutOptions{Orientation: ptr("landscape"), FitToWidth: ptr(1), FitToHeight: ptr(0)}))
	b.check(b.SetSheetProps(sheet, &excelize.SheetPropsOptions{FitToPage: ptr(true)}))
}

func ptr[T any](v T) *T { return &v }

type column struct {
	name  string
	width float64
}

func (b *book) link(sheet string, col, row int, target string, targetRow int) {
	b.check(b.SetCellHyperLink(sheet, cell(col, row), fmt.Sprintf("'%s'!A%d", target, targetRow), "Location"))
}

// Write makes the workbook.
func Write(w io.Writer, r *exercise.Report) error {
	b := &book{File: excelize.NewFile(), styles: map[string]int{}}
	defer b.Close()
	b.check(b.SetDefaultFont(font))
	wrap := &excelize.Alignment{Vertical: "top", WrapText: true}
	top := &excelize.Alignment{Vertical: "top"}
	number := &excelize.Alignment{Vertical: "top", Horizontal: "right", Indent: 1}
	line := []excelize.Border{{Type: "bottom", Color: "D9DCE1", Style: 1}}
	b.style("title", excelize.Style{Font: &excelize.Font{Size: 18, Bold: true}})
	b.style("section", excelize.Style{Font: &excelize.Font{Size: 12, Bold: true}})
	b.style("plain", excelize.Style{Alignment: wrap})
	b.style("label", excelize.Style{Alignment: top, Font: &excelize.Font{Color: "4B5563"}})
	b.style("warn", excelize.Style{Alignment: wrap, Font: &excelize.Font{Bold: true, Color: "7F1D1D"}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"FDE8E6"}}})
	b.style("head", excelize.Style{Alignment: &excelize.Alignment{Vertical: "center"}, Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"1F2937"}}})
	b.style("text", excelize.Style{Alignment: wrap, Border: line})
	b.style("number", excelize.Style{Alignment: number, Border: line, NumFmt: 1})
	b.style("total", excelize.Style{Alignment: number, NumFmt: 1, Font: &excelize.Font{Bold: true}, Border: []excelize.Border{{Type: "top", Color: "1F2937", Style: 1}}})
	b.style("totalname", excelize.Style{Font: &excelize.Font{Bold: true}, Border: []excelize.Border{{Type: "top", Color: "1F2937", Style: 1}}})
	b.style("link", excelize.Style{Alignment: number, Border: line, NumFmt: 1, Font: &excelize.Font{Color: "1D4ED8", Underline: "single"}})
	b.style("bad", excelize.Style{Alignment: wrap, Border: line, Font: &excelize.Font{Color: "7F1D1D", Bold: true}})
	for v, c := range colors {
		b.style(string(v), excelize.Style{Alignment: top, Border: line, Font: &excelize.Font{Bold: true, Color: c[1]}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{c[0]}}})
	}
	b.check(b.SetSheetName("Sheet1", "Summary"))
	at := b.results(r)
	b.values(r)
	b.objects(r)
	b.exchanges(r)
	b.about(r)
	b.summary(r, at)
	b.check(b.SetDocProps(&excelize.DocProperties{Title: r.Title + ", " + r.Standard, Creator: "its-exercisers", Created: r.Started.UTC().Format(time.RFC3339), Modified: r.Finished.UTC().Format(time.RFC3339)}))
	b.SetActiveSheet(0)
	if b.err != nil {
		return b.err
	}
	return b.File.Write(w)
}

func (b *book) summary(r *exercise.Report, at map[int]int) {
	const s = "Summary"
	for name, width := range map[string]float64{"A": 30, "B": 16, "C": 100} {
		b.check(b.SetColWidth(s, name, name, width))
	}
	b.check(b.SetSheetView(s, 0, &excelize.ViewOptions{ShowGridLines: ptr(false)}))
	b.printed(s)
	b.put(s, 1, 1, r.Title+" test report", "title")
	b.check(b.SetRowHeight(s, 1, 28))
	row := 2
	say := func(text, style string) {
		b.check(b.MergeCell(s, cell(1, row), cell(3, row)))
		b.put(s, 1, row, text, style)
		// Merged cells do not grow by themselves.
		b.check(b.SetRowHeight(s, row, 14*float64(1+len(text)/135)))
		row++
	}
	fact := func(name, value string) {
		b.check(b.MergeCell(s, cell(2, row), cell(3, row)))
		b.put(s, 1, row, name, "label")
		b.put(s, 2, row, value, "plain")
		b.check(b.SetRowHeight(s, row, 14*float64(1+len(value)/115)))
		row++
	}
	say("This report is test evidence. It is not a certification, and passing does not prove that a sign meets every part of the standard.", "plain")
	if r.Stopped != "" {
		say("This test did not finish: "+r.Stopped+". What was not reached is marked as not tested.", "warn")
	}
	for _, w := range r.Warnings {
		say(w, "warn")
	}
	row++
	b.put(s, 1, row, "The test", "section")
	row++
	fact("Tested against", r.Standard)
	fact("Address", r.Options.Address)
	fact("Date", r.Started.Format("2 January 2006, 15:04 MST"))
	fact("Duration", r.Finished.Sub(r.Started).Round(time.Second).String())
	fact("How far the test went", levels[r.Options.Level])
	if len(r.Options.Require) > 0 {
		fact("Required by you", strings.Join(r.Options.Require, ", "))
	}
	row++
	b.put(s, 1, row, "Results", "section")
	row++
	first, last := 2, len(r.Results)+1
	start := row
	for _, v := range exercise.Verdicts {
		b.put(s, 1, row, string(v), string(v))
		b.formula(s, 2, row, fmt.Sprintf("COUNTIF(Results!$D$%d:$D$%d,A%d)", first, last, row), r.Count(v), "number")
		b.put(s, 3, row, meaning[v], "text")
		row++
	}
	b.put(s, 1, row, "Total", "totalname")
	b.formula(s, 2, row, fmt.Sprintf("SUM(B%d:B%d)", start, row-1), len(r.Results), "total")
	b.put(s, 3, row, "", "total")
	row += 2
	b.put(s, 1, row, "The sign", "section")
	row++
	for _, f := range r.Facts {
		fact(f.Name, f.Value)
	}
	row++
	if r.Count(exercise.Fail) == 0 {
		b.put(s, 1, row, "Nothing failed", "section")
		row++
		return
	}
	b.put(s, 1, row, "What failed", "section")
	row++
	for i, x := range r.Results {
		if x.Verdict != exercise.Fail {
			continue
		}
		b.put(s, 1, row, x.Title, "text")
		b.put(s, 2, row, x.Number, "link")
		b.link(s, 2, row, "Results", at[i])
		b.put(s, 3, row, x.Why, "text")
		row++
	}
}

// formula writes a formula together with its result, for programs that show
// a workbook without calculating.
func (b *book) formula(sheet string, col, row int, f string, value int, style string) {
	b.put(sheet, col, row, value, style)
	b.check(b.SetCellFormula(sheet, cell(col, row), f))
}

func (b *book) results(r *exercise.Report) map[int]int {
	const s = "Results"
	b.table(s, len(r.Results), column{"Number", 14}, column{"Requirement", 40}, column{"Needed", 24}, column{"Result", 15}, column{"Why", 90}, column{"Exchange", 10}, column{"The standard's own test cases", 34})
	at := map[int]int{}
	for i, x := range r.Results {
		row := i + 2
		at[i] = row
		b.put(s, 1, row, x.Number, "text")
		b.put(s, 2, row, x.Title, "text")
		b.put(s, 3, row, x.Need, "text")
		b.put(s, 4, row, string(x.Verdict), string(x.Verdict))
		b.put(s, 5, row, x.Why, "text")
		b.exchange(s, 6, row, x.Exchange)
		b.put(s, 7, row, x.Cases, "text")
	}
	return at
}

// exchange writes the number of an exchange as a link to its line.
func (b *book) exchange(sheet string, col, row, number int) {
	if number == 0 {
		b.put(sheet, col, row, "", "text")
		return
	}
	b.put(sheet, col, row, number, "link")
	b.link(sheet, col, row, "Exchanges", number+1)
}

func (b *book) values(r *exercise.Report) {
	const s = "Values"
	n := 0
	for _, x := range r.Results {
		n += len(x.Readings)
	}
	b.table(s, n, column{"Number", 14}, column{"Requirement", 40}, column{"Object", 38}, column{"Value", 50}, column{"Allowed by the standard", 50}, column{"Problem", 50}, column{"Exchange", 10})
	row := 2
	for _, x := range r.Results {
		for _, v := range x.Readings {
			for i, t := range []string{x.Number, x.Title, v.Object, v.Value, v.Allowed} {
				b.put(s, i+1, row, t, "text")
			}
			b.put(s, 6, row, v.Problem, "bad")
			b.exchange(s, 7, row, v.Exchange)
			row++
		}
	}
}

func (b *book) objects(r *exercise.Report) {
	const s = "Objects"
	b.table(s, len(r.Objects)+len(r.Unknown), column{"Object", 38}, column{"Object identifier", 36}, column{"On the sign", 14}, column{"Rows", 8}, column{"Example value", 44}, column{"Allowed by the standard", 50}, column{"Access in the standard", 22}, column{"Problem", 50})
	row := 2
	for _, x := range r.Objects {
		b.put(s, 1, row, x.Name, "text")
		b.put(s, 2, row, x.OID, "text")
		b.put(s, 3, row, x.State, "text")
		b.put(s, 4, row, x.Instances, "number")
		b.put(s, 5, row, x.Example, "text")
		b.put(s, 6, row, x.Allowed, "text")
		b.put(s, 7, row, x.Access, "text")
		b.put(s, 8, row, x.Problem, "bad")
		row++
	}
	for _, x := range r.Unknown {
		b.put(s, 1, row, "(not in this standard)", "text")
		b.put(s, 2, row, x.Object, "text")
		b.put(s, 3, row, "Present", "text")
		b.put(s, 4, row, 1, "number")
		b.put(s, 5, row, x.Value, "text")
		for col := 6; col <= 8; col++ {
			b.put(s, col, row, "", "text")
		}
		row++
	}
}

func show(m *mib.MIB, vars []snmp.Var, values bool) string {
	parts := make([]string, len(vars))
	for i, v := range vars {
		parts[i] = m.Name(v.OID)
		if !values {
			continue
		}
		if o, _ := m.Find(v.OID); o != nil {
			parts[i] += " = " + o.Show(v.Value)
		} else {
			parts[i] += " = " + v.Value.String()
		}
	}
	return strings.Join(parts, "\n")
}

func (b *book) exchanges(r *exercise.Report) {
	const s = "Exchanges"
	b.table(s, len(r.Exchanges), column{"Exchange", 10}, column{"Time", 14}, column{"Test", 34}, column{"Request", 10}, column{"Sent", 56}, column{"Answer", 24}, column{"Received", 56}, column{"Milliseconds", 13}, column{"Tries", 7})
	for i, e := range r.Exchanges {
		row := i + 2
		b.put(s, 1, row, e.Number, "number")
		b.put(s, 2, row, e.Time.Format("15:04:05.000"), "text")
		b.put(s, 3, row, e.Test, "text")
		b.put(s, 4, row, e.Op, "text")
		b.put(s, 5, row, show(r.MIB, e.Sent, e.Op == "SET"), "text")
		style := "text"
		if !e.OK() {
			style = "bad"
		}
		b.put(s, 6, row, e.Outcome(), style)
		got := ""
		if e.OK() {
			got = show(r.MIB, e.Received, true)
		}
		b.put(s, 7, row, got, "text")
		b.put(s, 8, row, int(e.Duration.Milliseconds()), "number")
		b.put(s, 9, row, e.Attempts, "number")
	}
}

func (b *book) about(r *exercise.Report) {
	const s = "About"
	_, err := b.NewSheet(s)
	b.check(err)
	b.printed(s)
	b.check(b.SetColWidth(s, "A", "A", 130))
	b.check(b.SetSheetView(s, 0, &excelize.ViewOptions{ShowGridLines: ptr(false)}))
	lines := []struct{ text, style string }{
		{"How to read this report", "section"},
		{"Results has one line for every requirement, Values the values that were read for each, Objects every object of the standard and whether the sign has it, and Exchanges every request that was sent with its answer. The exchange numbers link to that last sheet.", "plain"},
		{"Numbers such as 3.5.1.1.1 are requirement numbers of the standard, and numbers such as C.3.1.1 its own test cases. Version 1 has no numbered requirements; there the number is the section of its conformance group. The test cases are those of version 03, also for the older versions, which have none of their own.", "plain"},
		{"", "plain"},
		{"What this program cannot tell", "section"},
		{"It sees what the sign says, not what the sign does. Whether the right pixels light up, whether values match the real size of the sign, and whether faults are noticed needs a person.", "plain"},
		{"A choice in the standard, such as one of several ways to color text, is reported way by way. Whether the sign offers enough of them is for your specification to say.", "plain"},
		{"Passwords are left out of this report. Messages and addresses are in it, so look at it before you share it.", "plain"},
		{"", "plain"},
		{"Sources", "section"},
	}
	for _, c := range r.Credit {
		lines = append(lines, struct{ text, style string }{c, "plain"})
	}
	for i, l := range lines {
		b.put(s, 1, i+1, l.text, l.style)
	}
}
