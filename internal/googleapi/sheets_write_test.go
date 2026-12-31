package googleapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/plans"
)

type sheetsState struct {
	tabs     []map[string]any
	values   map[string]string
	afterPut string
	batches  []map[string]any
	puts     []string
	created  []map[string]any
	bold     bool
	pattern  string
	width    int64
	frozen   [2]int64
	readback string
}

func sheetsClient(t *testing.T, state *sheetsState) *Clients {
	t.Helper()
	metadata := func(id string) string {
		tabs := []any{}
		for _, tab := range state.tabs {
			if tab["id"] == id {
				tabs = append(tabs, map[string]any{"properties": map[string]any{"sheetId": tab["sheetId"], "title": tab["title"], "gridProperties": map[string]any{"rowCount": tab["rows"], "columnCount": tab["columns"], "frozenRowCount": state.frozen[0], "frozenColumnCount": state.frozen[1]}}, "data": []any{map[string]any{"startRow": 0, "startColumn": 0, "columnMetadata": sizedColumns(state), "rowData": []any{map[string]any{"values": formattedCells(state)}}}}})
			}
		}
		b, _ := json.Marshal(map[string]any{"spreadsheetId": id, "spreadsheetUrl": "https://docs.google.com/spreadsheets/d/" + id, "properties": map[string]any{"title": "Keuangan"}, "sheets": tabs})
		return string(b)
	}
	c, err := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		path := r.URL.Path
		raw := []byte{}
		if r.Body != nil {
			raw, _ = io.ReadAll(r.Body)
		}
		switch {
		case r.Method == "POST" && path == "/v4/spreadsheets":
			var body map[string]any
			json.Unmarshal(raw, &body)
			state.created = append(state.created, body)
			for i, sheet := range body["sheets"].([]any) {
				title := sheet.(map[string]any)["properties"].(map[string]any)["title"].(string)
				state.tabs = append(state.tabs, map[string]any{"id": "new1", "sheetId": int64(i), "title": title, "rows": int64(1000), "columns": int64(26)})
			}
			return reply(200, `{"spreadsheetId":"new1","spreadsheetUrl":"https://docs.google.com/spreadsheets/d/new1","properties":{"title":`+mustJSON(t, body["properties"].(map[string]any)["title"])+`}}`), nil
		case r.Method == "POST" && strings.HasSuffix(path, ":batchUpdate"):
			var body map[string]any
			json.Unmarshal(raw, &body)
			state.batches = append(state.batches, body)
			for _, request := range body["requests"].([]any) {
				req := request.(map[string]any)
				if add, ok := req["addSheet"].(map[string]any); ok {
					props := add["properties"].(map[string]any)
					grid := props["gridProperties"].(map[string]any)
					state.tabs = append(state.tabs, map[string]any{"id": "sheet1", "sheetId": int64(len(state.tabs) + 1), "title": props["title"], "rows": grid["rowCount"].(float64), "columns": grid["columnCount"].(float64)})
				}
				if repeat, ok := req["repeatCell"].(map[string]any); ok {
					format := repeat["cell"].(map[string]any)["userEnteredFormat"].(map[string]any)
					if text, ok := format["textFormat"].(map[string]any); ok {
						if bold, ok := text["bold"].(bool); ok {
							state.bold = bold
						}
					}
					if number, ok := format["numberFormat"].(map[string]any); ok {
						state.pattern = number["pattern"].(string)
					}
				}
				if dim, ok := req["updateDimensionProperties"].(map[string]any); ok {
					state.width = fnum(dim["properties"].(map[string]any)["pixelSize"])
				}
				if sheet, ok := req["updateSheetProperties"].(map[string]any); ok {
					grid := sheet["properties"].(map[string]any)["gridProperties"].(map[string]any)
					state.frozen = [2]int64{fnum(grid["frozenRowCount"]), fnum(grid["frozenColumnCount"])}
				}
			}
			return reply(200, `{"spreadsheetId":"sheet1"}`), nil
		case r.Method == "PUT" && strings.Contains(path, "/values/"):
			id := strings.Split(strings.TrimPrefix(path, "/v4/spreadsheets/"), "/")[0]
			block := path[strings.Index(path, "/values/")+len("/values/"):]
			state.puts = append(state.puts, block+"?"+r.URL.Query().Get("valueInputOption"))
			if state.readback != "" {
				state.values[block] = state.readback
			} else {
				state.values[block] = string(raw)
			}
			return reply(200, `{"spreadsheetId":"`+id+`","updatedRange":"`+block+`","updatedRows":2,"updatedColumns":2,"updatedCells":4}`), nil
		case r.Method == "POST" && strings.HasSuffix(path, ":append"):
			block := path[strings.Index(path, "/values/")+len("/values/") : len(path)-len(":append")]
			state.puts = append(state.puts, block+"?"+r.URL.Query().Get("valueInputOption")+"&"+r.URL.Query().Get("insertDataOption"))
			state.values[`'Januari'!A4:C4`] = string(raw)
			return reply(200, `{"spreadsheetId":"sheet1","tableRange":"Januari!A1:C3","updates":{"spreadsheetId":"sheet1","updatedRange":"Januari!A4:C4","updatedRows":1,"updatedColumns":3,"updatedCells":3}}`), nil
		case r.Method == "GET" && strings.Contains(path, "/values/"):
			block := path[strings.Index(path, "/values/")+len("/values/"):]
			if value, ok := state.values[block]; ok {
				return reply(200, value), nil
			}
			return reply(200, `{"range":"`+block+`","values":[]}`), nil
		case r.Method == "GET" && strings.HasPrefix(path, "/v4/spreadsheets/"):
			return reply(200, metadata(strings.TrimPrefix(path, "/v4/spreadsheets/"))), nil
		}
		return reply(404, `{}`), nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func sizedColumns(state *sheetsState) []any {
	columns := []any{}
	for i := 0; i < 20; i++ {
		columns = append(columns, map[string]any{"pixelSize": state.width})
	}
	return columns
}

func formattedCells(state *sheetsState) []any {
	cells := []any{}
	for i := 0; i < 20; i++ {
		cells = append(cells, map[string]any{"effectiveFormat": map[string]any{"textFormat": map[string]any{"bold": state.bold}, "numberFormat": map[string]any{"pattern": state.pattern}}})
	}
	return cells
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func sheetsFixture() *sheetsState {
	return &sheetsState{
		tabs: []map[string]any{{"id": "sheet1", "sheetId": int64(1), "title": "Januari", "rows": int64(100), "columns": int64(10)}, {"id": "sheet1", "sheetId": int64(2), "title": "Februari", "rows": int64(100), "columns": int64(10)}},
		values: map[string]string{
			`'Januari'!B2:C3`:   `{"range":"Januari!B2:C3","values":[["x","y"],["z"]]}`,
			`'Januari'!A1:C100`: `{"range":"Januari!A1:C100","values":[["tanggal","nama","jumlah"],["2026-01-01","Bahan","125000"],["2026-01-02","Upah","80000"]]}`,
		},
	}
}

func TestSheetsPreviewAndExecuteSet(t *testing.T) {
	in := &actions.SheetsSetInput{SpreadsheetID: "sheet1", Range: "Januari!B2:C3", Values: [][]string{{"a", "b"}, {"c", "d"}}}
	state := sheetsFixture()
	c := sheetsClient(t, state)
	plan, review, err := c.SheetsPreviewSet(context.Background(), in)
	if err != nil || plan.FileTitle != "Keuangan" || review["non_empty_cells_replaced"] != 3 || in.Range != `'Januari'!B2:C3` {
		t.Fatal("set preview", err, review)
	}
	result, err := c.SheetsPerform(context.Background(), planOf(t, "sheets.set", plan))
	var verified struct{ Verified bool }
	json.Unmarshal(result, &verified)
	if err != nil || !verified.Verified || len(state.puts) != 1 || state.puts[0] != `'Januari'!B2:C3?RAW` {
		t.Fatal("set execute", err, string(result), state.puts)
	}
	if !strings.Contains(state.values[`'Januari'!B2:C3`], `"=SUM(A1:A2)"`) && !strings.Contains(state.values[`'Januari'!B2:C3`], `"a"`) {
		t.Fatal("written body missing")
	}
	state = sheetsFixture()
	c = sheetsClient(t, state)
	plan, _, _ = c.SheetsPreviewSet(context.Background(), &actions.SheetsSetInput{SpreadsheetID: "sheet1", Range: "Januari!B2:C3", Values: [][]string{{"a", "b"}, {"c", "d"}}})
	state.values[`'Januari'!B2:C3`] = `{"range":"Januari!B2:C3","values":[["changed","y"],["z"]]}`
	if _, err = c.SheetsPerform(context.Background(), planOf(t, "sheets.set", plan)); err == nil || len(state.puts) != 0 {
		t.Fatal("stale block reached the write", err)
	}
	state = sheetsFixture()
	state.readback = `{"range":"Januari!B2:C3","values":[["a","b"],["c","other"]]}`
	c = sheetsClient(t, state)
	plan, _, _ = c.SheetsPreviewSet(context.Background(), in)
	_, err = c.SheetsPerform(context.Background(), planOf(t, "sheets.set", plan))
	var unverified *plans.WrittenUnverified
	if err == nil || !errors.As(err, &unverified) {
		t.Fatal("mismatching read-back not reported unverified", err)
	}
	c = sheetsClient(t, sheetsFixture())
	for _, bad := range []*actions.SheetsSetInput{
		{SpreadsheetID: "sheet1", Range: "Januari!B2:C3", Values: [][]string{{"a"}}},
		{SpreadsheetID: "sheet1", Range: "Januari!Z9:Z10", Values: [][]string{{"a"}, {"b"}}},
		{SpreadsheetID: "sheet1", Range: "Maret!A1", Values: [][]string{{"a"}}},
		{SpreadsheetID: "sheet1", Range: "Januari!A105", Values: [][]string{{"a"}}},
	} {
		if _, _, err = c.SheetsPreviewSet(context.Background(), bad); err == nil {
			t.Fatal("bad set accepted", bad.Range)
		}
	}
}

func TestSheetsPreviewAndExecuteAppend(t *testing.T) {
	in := &actions.SheetsAppendInput{SpreadsheetID: "sheet1", Range: "Januari!A:C", Values: [][]string{{"2026-01-03", "Sewa", "50000"}}}
	state := sheetsFixture()
	c := sheetsClient(t, state)
	plan, review, err := c.SheetsPreviewAppend(context.Background(), in)
	if err != nil || plan.FileTitle != "Keuangan" || review["used_rows_in_window"] != 3 || len(review["last_rows"].([][]string)) != 3 || in.Range != `'Januari'!A:C` {
		t.Fatal("append preview", err, review)
	}
	result, err := c.SheetsPerform(context.Background(), planOf(t, "sheets.append", plan))
	var verified struct {
		Verified bool
		Updated  string `json:"updated_range"`
	}
	json.Unmarshal(result, &verified)
	if err != nil || !verified.Verified || verified.Updated != "Januari!A4:C4" || len(state.puts) != 1 || state.puts[0] != "'Januari'!A:C?RAW&INSERT_ROWS" {
		t.Fatal("append execute", err, string(result), state.puts)
	}
	state = sheetsFixture()
	c = sheetsClient(t, state)
	plan, _, _ = c.SheetsPreviewAppend(context.Background(), in)
	state.values[`'Januari'!A1:C100`] = `{"range":"Januari!A1:C100","values":[["tanggal","nama","jumlah"]]}`
	if _, err = c.SheetsPerform(context.Background(), planOf(t, "sheets.append", plan)); err == nil || len(state.puts) != 0 {
		t.Fatal("stale table reached the write", err)
	}
	if _, _, err = c.SheetsPreviewAppend(context.Background(), &actions.SheetsAppendInput{SpreadsheetID: "sheet1", Range: "Januari!A:C1", Values: [][]string{{"a", "b", "c"}}}); err == nil {
		t.Fatal("bad table range accepted")
	}
}

func TestSheetsPreviewAndExecuteAddTab(t *testing.T) {
	state := sheetsFixture()
	c := sheetsClient(t, state)
	if _, _, err := c.SheetsPreviewAddTab(context.Background(), &actions.SheetsAddTabInput{SpreadsheetID: "sheet1", Title: "Februari"}); err == nil {
		t.Fatal("existing tab accepted")
	}
	plan, review, err := c.SheetsPreviewAddTab(context.Background(), &actions.SheetsAddTabInput{SpreadsheetID: "sheet1", Title: "Maret"})
	if err != nil || plan.AddTab.Rows != 1000 || plan.AddTab.Columns != 26 || review["rows"] != int64(1000) {
		t.Fatal("add-tab preview", err, review)
	}
	result, err := c.SheetsPerform(context.Background(), planOf(t, "sheets.add-tab", plan))
	var verified struct{ Verified bool }
	json.Unmarshal(result, &verified)
	add := state.batches[0]["requests"].([]any)[0].(map[string]any)["addSheet"].(map[string]any)["properties"].(map[string]any)
	if err != nil || !verified.Verified || add["title"] != "Maret" {
		t.Fatal("add-tab execute", err, string(result))
	}
	state = sheetsFixture()
	c = sheetsClient(t, state)
	plan, _, _ = c.SheetsPreviewAddTab(context.Background(), &actions.SheetsAddTabInput{SpreadsheetID: "sheet1", Title: "Maret"})
	state.tabs = append(state.tabs, map[string]any{"id": "sheet1", "sheetId": int64(3), "title": "April", "rows": int64(10), "columns": int64(10)})
	if _, err = c.SheetsPerform(context.Background(), planOf(t, "sheets.add-tab", plan)); err == nil || len(state.batches) != 0 {
		t.Fatal("stale tab list reached the write", err)
	}
}

func TestSheetsCreateWritesTabsAndInitialBlock(t *testing.T) {
	state := sheetsFixture()
	c := sheetsClient(t, state)
	in := &actions.SheetsCreateInput{Title: "Keuangan 2027", Tabs: []string{"Januari", "Februari"}, Initial: &actions.SheetsBlock{Tab: "Februari", Values: [][]string{{"tanggal", "jumlah"}}}}
	plan, review, err := c.SheetsPreviewCreate(context.Background(), in)
	if err != nil || review["tabs"] == nil {
		t.Fatal("create preview", err)
	}
	result, err := c.SheetsPerform(context.Background(), planOf(t, "sheets.create", plan))
	var created struct {
		Verified       bool
		SpreadsheetID  string `json:"spreadsheet_id"`
		InitialWritten bool   `json:"initial_block_written"`
	}
	json.Unmarshal(result, &created)
	if err != nil || !created.Verified || created.SpreadsheetID != "new1" || !created.InitialWritten || len(state.puts) != 1 || state.puts[0] != `'Februari'!A1:B1?RAW` {
		t.Fatal("create execute", err, string(result), state.puts)
	}
}

func TestSheetsFormatBuildsMaskFromAllowList(t *testing.T) {
	state := sheetsFixture()
	c := sheetsClient(t, state)
	in := &actions.SheetsFormatInput{SpreadsheetID: "sheet1", Range: "Januari!A1:C1", Cells: &actions.SheetsCellStyle{Bold: boolPtr(true), NumberFormat: "#,##0"}, ColumnWidth: 140, FreezeRows: intPtr(1)}
	plan, review, err := c.SheetsPreviewFormat(context.Background(), in)
	if err != nil || plan.FileTitle != "Keuangan" || review["before"] == nil {
		t.Fatal("format preview", err)
	}
	result, err := c.SheetsPerform(context.Background(), planOf(t, "sheets.format", plan))
	var verified struct{ Verified bool }
	json.Unmarshal(result, &verified)
	requests := state.batches[0]["requests"].([]any)
	repeat := requests[0].(map[string]any)["repeatCell"].(map[string]any)
	mask := repeat["fields"].(string)
	numberFormat := repeat["cell"].(map[string]any)["userEnteredFormat"].(map[string]any)["numberFormat"].(map[string]any)
	if err != nil || !verified.Verified || !strings.Contains(mask, "userEnteredFormat.textFormat.bold") || strings.Contains(mask, "italic") || numberFormat["type"] != "NUMBER" || state.width != 140 || state.frozen != [2]int64{1, 0} {
		t.Fatal("format execute", err, string(result), mask, state.width, state.frozen)
	}
	for _, tc := range []struct{ pattern, want string }{{"0.0%", "PERCENT"}, {"dd/mm/yyyy", "DATE"}, {"hh:mm", "TIME"}, {"[$Rp-421] #,##0", "CURRENCY"}, {"@", "TEXT"}} {
		if numberType(tc.pattern) != tc.want {
			t.Fatal("number type", tc.pattern, numberType(tc.pattern))
		}
	}
}

func boolPtr(b bool) *bool  { return &b }
func intPtr(n int64) *int64 { return &n }

func fnum(v any) int64 {
	if n, ok := v.(float64); ok {
		return int64(n)
	}
	return 0
}
