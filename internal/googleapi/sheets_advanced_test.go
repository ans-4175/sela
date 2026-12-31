package googleapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/actions"
)

// advancedState extends the plain sheets fake with typed values, validation rules, conditional rules and merges.
type advancedState struct {
	sheetsState
	entered    string
	validation string
	rules      []map[string]any
	rowHeight  int64
	merged     bool
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func advancedMetadata(state *advancedState) string {
	merges := []any{}
	if state.merged {
		merges = append(merges, map[string]any{"startRowIndex": 0, "endRowIndex": 1, "startColumnIndex": 0, "endColumnIndex": 3})
	}
	values := []any{}
	for j := 0; j < 3; j++ {
		cell := map[string]any{}
		if parts := strings.Split(state.entered, ";"); state.entered != "" && j < len(parts) {
			if strings.HasPrefix(parts[j], "=") {
				cell["userEnteredValue"] = map[string]any{"formulaValue": parts[j]}
			} else if strings.HasPrefix(parts[j], "#") {
				var number float64
				json.Unmarshal([]byte(parts[j][1:]), &number)
				cell["userEnteredValue"] = map[string]any{"numberValue": number}
			} else {
				cell["userEnteredValue"] = map[string]any{"stringValue": parts[j]}
			}
		}
		if state.validation != "" {
			cell["dataValidation"] = map[string]any{"condition": map[string]any{"type": "ONE_OF_LIST", "values": []any{map[string]any{"userEnteredValue": "Baru"}, map[string]any{"userEnteredValue": "Selesai"}}}, "strict": state.validation == "strict", "inputMessage": "Pilih status", "showCustomUi": true}
		}
		values = append(values, cell)
	}
	rules := []any{}
	for _, rule := range state.rules {
		rules = append(rules, rule)
	}
	tab := map[string]any{
		"properties": map[string]any{"sheetId": 1, "title": "Januari", "gridProperties": map[string]any{"rowCount": 100, "columnCount": 10}},
		"merges":     merges, "conditionalFormats": rules,
		"data": []any{map[string]any{"startRow": 0, "startColumn": 0,
			"rowMetadata":    []any{map[string]any{"pixelSize": state.rowHeight}, map[string]any{"pixelSize": state.rowHeight}},
			"columnMetadata": []any{map[string]any{"pixelSize": 100}, map[string]any{"pixelSize": 100}, map[string]any{"pixelSize": 100}},
			"rowData":        []any{map[string]any{"values": values}}}},
	}
	return `{"spreadsheetId":"sheet1","spreadsheetUrl":"https://docs.google.com/spreadsheets/d/sheet1","properties":{"title":"Keuangan"},"sheets":[` + jsonOf(tab) + `]}`
}

func enteredOf(update map[string]any) string {
	parts := []string{}
	for _, row := range update["rows"].([]any) {
		for _, cell := range row.(map[string]any)["values"].([]any) {
			value := cell.(map[string]any)["userEnteredValue"].(map[string]any)
			if formula, ok := value["formulaValue"].(string); ok {
				parts = append(parts, formula)
			} else if number, ok := value["numberValue"].(float64); ok {
				parts = append(parts, "#"+jsonOf(number))
			} else {
				parts = append(parts, value["stringValue"].(string))
			}
		}
	}
	return strings.Join(parts, ";")
}

func advancedClient(t *testing.T, state *advancedState) *Clients {
	t.Helper()
	c, err := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		raw := []byte{}
		if r.Body != nil {
			raw, _ = io.ReadAll(r.Body)
		}
		switch {
		case r.Method == "GET" && strings.Contains(r.URL.Path, "/values/"):
			return reply(200, `{"range":"Januari!A1:C3","values":[["x","y"],["z"]]}`), nil
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/v4/spreadsheets/sheet1"):
			return reply(200, advancedMetadata(state)), nil
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, ":batchUpdate"):
			var body map[string]any
			json.Unmarshal(raw, &body)
			state.batches = append(state.batches, body)
			for _, request := range body["requests"].([]any) {
				req := request.(map[string]any)
				switch kind := req["updateCells"]; {
				case kind != nil:
					state.entered = enteredOf(kind.(map[string]any))
				}
				if set, ok := req["setDataValidation"].(map[string]any); ok {
					rule := set["rule"].(map[string]any)
					state.validation = "lenient"
					if strict, ok := rule["strict"].(bool); ok && strict {
						state.validation = "strict"
					}
				}
				if add, ok := req["addConditionalFormatRule"].(map[string]any); ok {
					state.rules = append([]map[string]any{add["rule"].(map[string]any)}, state.rules...)
				}
				if _, ok := req["mergeCells"].(map[string]any); ok {
					state.merged = true
				}
				if _, ok := req["unmergeCells"].(map[string]any); ok {
					state.merged = false
				}
				if dim, ok := req["updateDimensionProperties"].(map[string]any); ok && dim["range"].(map[string]any)["dimension"] == "ROWS" {
					state.rowHeight = fnum(dim["properties"].(map[string]any)["pixelSize"])
				}
			}
			return reply(200, `{"spreadsheetId":"sheet1"}`), nil
		}
		return reply(404, `{}`), nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSheetsSetWithFormulasWritesTypedCellsAndVerifiesFormulaText(t *testing.T) {
	in := &actions.SheetsSetInput{SpreadsheetID: "sheet1", Range: "Januari!A1:C1", Values: [][]string{{"total", "", ""}}, Formulas: map[string]string{"B1": "=SUM(D2:D5)", "C1": "=B1*0.11"}}
	state := &advancedState{sheetsState: *sheetsFixture()}
	c := advancedClient(t, state)
	plan, review, err := c.SheetsPreviewSet(context.Background(), in)
	if err != nil || review["formulas"] != 2 || plan.Set.Range != `'Januari'!A1:C1` {
		t.Fatal("formula preview", err, review)
	}
	result, err := c.SheetsPerform(context.Background(), planOf(t, "sheets.set", plan))
	var verified struct{ Verified bool }
	json.Unmarshal(result, &verified)
	if err != nil || !verified.Verified || len(state.puts) != 0 {
		t.Fatal("formula execute", err, string(result))
	}
	update := state.batches[0]["requests"].([]any)[0].(map[string]any)["updateCells"].(map[string]any)
	if update["fields"] != "userEnteredValue" || update["start"].(map[string]any)["rowIndex"] != nil {
		t.Fatal("updateCells request shape", update)
	}
	cells := update["rows"].([]any)[0].(map[string]any)["values"].([]any)
	if cells[1].(map[string]any)["userEnteredValue"].(map[string]any)["formulaValue"] != "=SUM(D2:D5)" || cells[0].(map[string]any)["userEnteredValue"].(map[string]any)["stringValue"] != "total" {
		t.Fatal("typed cells not written as planned", cells)
	}
	for _, bad := range []*actions.SheetsSetInput{
		{SpreadsheetID: "sheet1", Range: "Januari!A1:C1", Values: [][]string{{"a", "b", "c"}}, Formulas: map[string]string{"Z9": "=1+1"}},
		{SpreadsheetID: "sheet1", Range: "Januari!A1:C1", Values: [][]string{{"a", "b", "c"}}, Formulas: map[string]string{"B1": "SUM(A1)"}},
	} {
		if _, _, err = c.SheetsPreviewSet(context.Background(), bad); err == nil {
			t.Fatal("bad formula accepted", bad.Formulas)
		}
	}
}

func TestSheetsValidationPreviewAndExecute(t *testing.T) {
	in := &actions.SheetsValidateInput{SpreadsheetID: "sheet1", Range: "Januari!A1:C1", List: []string{"Baru", "Selesai"}, Message: "Pilih status", Strict: true}
	state := &advancedState{sheetsState: *sheetsFixture()}
	c := advancedClient(t, state)
	plan, review, err := c.SheetsPreviewValidation(context.Background(), in)
	if err != nil || review["cells_with_existing_rule"] != 0 {
		t.Fatal("validation preview", err, review)
	}
	result, err := c.SheetsPerform(context.Background(), planOf(t, "sheets.validate", plan))
	var verified struct{ Verified bool }
	json.Unmarshal(result, &verified)
	if err != nil || !verified.Verified || state.validation != "strict" {
		t.Fatal("validation execute", err, string(result), state.validation)
	}
	rule := state.batches[0]["requests"].([]any)[0].(map[string]any)["setDataValidation"].(map[string]any)["rule"].(map[string]any)
	if rule["condition"].(map[string]any)["type"] != "ONE_OF_LIST" || rule["showCustomUi"] != true {
		t.Fatal("validation rule shape", rule)
	}
	stale := &advancedState{sheetsState: *sheetsFixture()}
	c = advancedClient(t, stale)
	plan, _, _ = c.SheetsPreviewValidation(context.Background(), in)
	stale.validation = "lenient"
	if _, err = c.SheetsPerform(context.Background(), planOf(t, "sheets.validate", plan)); err == nil || len(stale.batches) != 0 {
		t.Fatal("stale validation reached the write", err)
	}
}

func TestSheetsConditionalPreviewAndExecute(t *testing.T) {
	in := &actions.SheetsConditionalInput{SpreadsheetID: "sheet1", Range: "Januari!A1:C9", When: actions.SheetsCondition{TextEquals: "Lunas"}, Cells: &actions.SheetsCellStyle{Bold: boolPtr(true), BackgroundColor: "#d9ead3"}}
	state := &advancedState{sheetsState: *sheetsFixture()}
	c := advancedClient(t, state)
	plan, review, err := c.SheetsPreviewConditional(context.Background(), in)
	if err != nil || review["existing_rules"] != 0 {
		t.Fatal("conditional preview", err, review)
	}
	result, err := c.SheetsPerform(context.Background(), planOf(t, "sheets.conditional-format", plan))
	var verified struct{ Verified bool }
	json.Unmarshal(result, &verified)
	if err != nil || !verified.Verified || len(state.rules) != 1 {
		t.Fatal("conditional execute", err, string(result))
	}
	add := state.batches[0]["requests"].([]any)[0].(map[string]any)["addConditionalFormatRule"].(map[string]any)
	if add["index"] != nil || add["rule"].(map[string]any)["booleanRule"].(map[string]any)["condition"].(map[string]any)["type"] != "TEXT_EQ" {
		t.Fatal("conditional rule shape", add)
	}
}

func TestSheetsFormatMergesAndSizesRows(t *testing.T) {
	merge := true
	in := &actions.SheetsFormatInput{SpreadsheetID: "sheet1", Range: "Januari!A1:C1", Merge: &merge, RowHeight: 36}
	state := &advancedState{sheetsState: *sheetsFixture()}
	c := advancedClient(t, state)
	plan, review, err := c.SheetsPreviewFormat(context.Background(), in)
	if err != nil || review["merge"] != true {
		t.Fatal("format preview", err, review)
	}
	result, err := c.SheetsPerform(context.Background(), planOf(t, "sheets.format", plan))
	var verified struct{ Verified bool }
	json.Unmarshal(result, &verified)
	if err != nil || !verified.Verified || !state.merged || state.rowHeight != 36 {
		t.Fatal("format execute", err, string(result), state.merged, state.rowHeight)
	}
	if _, _, err = c.SheetsPreviewFormat(context.Background(), &actions.SheetsFormatInput{SpreadsheetID: "sheet1", Range: "Januari!A1:C2", Merge: &merge}); err == nil {
		t.Fatal("multi-row merge accepted")
	}
}

func TestSheetsSetWritesListedNumbersAsNumbers(t *testing.T) {
	in := &actions.SheetsSetInput{SpreadsheetID: "sheet1", Range: "Januari!A1:C1", Values: [][]string{{"tagihan", "12500000", "0.5"}}, Numbers: []string{"B1", "C1"}}
	state := &advancedState{sheetsState: *sheetsFixture()}
	c := advancedClient(t, state)
	plan, review, err := c.SheetsPreviewSet(context.Background(), in)
	if err != nil || review["numbers"] != 2 {
		t.Fatal("number preview", err, review)
	}
	result, err := c.SheetsPerform(context.Background(), planOf(t, "sheets.set", plan))
	var verified struct{ Verified bool }
	json.Unmarshal(result, &verified)
	if err != nil || !verified.Verified || state.entered != "tagihan;#12500000;#0.5" {
		t.Fatal("number execute", err, string(result), state.entered)
	}
	for _, bad := range []*actions.SheetsSetInput{
		{SpreadsheetID: "sheet1", Range: "Januari!A1:C1", Values: [][]string{{"a", "dua", "c"}}, Numbers: []string{"B1"}},
		{SpreadsheetID: "sheet1", Range: "Januari!A1:C1", Values: [][]string{{"a", "2", "c"}}, Numbers: []string{"Z9"}},
	} {
		if _, _, err = c.SheetsPreviewSet(context.Background(), bad); err == nil {
			t.Fatal("bad numbers accepted", bad.Numbers)
		}
	}
}
