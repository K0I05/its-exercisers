package report

import (
	"bytes"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/K0I05/its-exercisers/internal/exercise"
	"github.com/K0I05/its-exercisers/internal/mib"
	"github.com/K0I05/its-exercisers/internal/snmp"
)

func TestWorkbook(t *testing.T) {
	m, err := mib.Load("1203v2")
	if err != nil {
		t.Fatal(err)
	}
	admin := m.Object("communityNameAdmin").OID.Append(0)
	name := m.Object("fontName").OID.Append(1)
	r := &exercise.Report{Title: "Message sign", Noun: "sign", Standard: "NTCIP 1203 version 02", Started: time.Now(), Finished: time.Now(), MIB: m,
		Options: exercise.Options{Device: "dms", Version: 2, Address: "10.0.0.5:161", Community: "hush", WriteCommunity: "hush", AdminCommunity: "hush"},
		Results: []exercise.Result{
			{Number: "3.1", Title: "One", Need: "Mandatory", Verdict: exercise.Pass, Why: "Fine.", Exchange: 1, Readings: []exercise.Reading{{Object: "fontName.1", Value: "=1+1", Exchange: 2}}},
			{Number: "3.2", Title: "Two", Need: "Mandatory", Verdict: exercise.Fail, Why: "Missing.", Exchange: 2},
			{Number: "3.3", Title: "Three", Need: "Optional", Verdict: exercise.NotTested, Why: "Later."}},
		Exchanges: []*snmp.Exchange{
			{Number: 1, Time: time.Now(), Op: "GET", Sent: []snmp.Var{{OID: admin, Value: snmp.Null()}}, Received: []snmp.Var{{OID: admin, Value: snmp.Text("hush")}}, Attempts: 1},
			{Number: 2, Time: time.Now(), Op: "GET", Sent: []snmp.Var{{OID: name, Value: snmp.Null()}}, Received: []snmp.Var{{OID: name, Value: snmp.Text("=HYPERLINK(1)")}}, Attempts: 1}}}
	var file bytes.Buffer
	if err := Write(&file, r); err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(&file)
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	want := []string{"Summary", "Results", "Values", "Objects", "Exchanges", "About"}
	if got := book.GetSheetList(); len(got) != len(want) {
		t.Fatalf("sheets %v", got)
	}
	count := map[string]string{}
	for _, sheet := range want {
		rows, err := book.GetRows(sheet)
		if err != nil {
			t.Fatal(err)
		}
		for i, row := range rows {
			for j, text := range row {
				if bytes.Contains([]byte(text), []byte("hush")) {
					t.Errorf("a community name is in %s: %q", sheet, text)
				}
				// What a sign sends must never become a formula.
				at, _ := excelize.CoordinatesToCellName(j+1, i+1)
				if f, _ := book.GetCellFormula(sheet, at); f != "" && sheet != "Summary" {
					t.Errorf("%s!%s is the formula %q", sheet, at, f)
				}
			}
			if sheet == "Summary" && len(row) > 1 {
				if _, seen := count[row[0]]; !seen {
					count[row[0]] = row[1]
				}
			}
		}
	}
	for v, n := range map[string]string{"Pass": "1", "Fail": "1", "Not tested": "1", "Not supported": "0", "Total": "3"} {
		if count[v] != n {
			t.Errorf("Summary says %s %q, not %s", v, count[v], n)
		}
	}
}
