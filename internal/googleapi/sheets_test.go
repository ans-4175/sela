package googleapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestValidateSheetsTabKeepsExactTitle(t *testing.T) {
	for _, tab := range []string{"Scoring ", " Januari", "It's 2027"} {
		if err := ValidateSheetsTab(tab); err != nil {
			t.Fatal("exact tab title refused", tab, err)
		}
	}
	for _, tab := range []string{"", "   ", "a\nb", strings.Repeat("x", 201)} {
		if err := ValidateSheetsTab(tab); err == nil {
			t.Fatal("invalid tab title accepted", tab)
		}
	}
}

func TestValidateSheetsRange(t *testing.T) {
	for _, tc := range []struct {
		rangeIn, want     string
		limit, rows, cols int64
	}{
		{"Tab!A1:F50", "'Tab'!A1:F50", 200, 50, 6},
		{"'My Tab'!B2", "'My Tab'!B2:B2", 200, 1, 1},
		{"'It''s'!$A$1:$B$2", "'It''s'!A1:B2", 200, 2, 2},
		{"Tab!A1:F500", "'Tab'!A1:F500", 500, 500, 6},
	} {
		got, rows, cols, err := ValidateSheetsRange(tc.rangeIn, tc.limit)
		if err != nil || got != tc.want || rows != tc.rows || cols != tc.cols {
			t.Fatal("range accepted incorrectly", tc.rangeIn, got, rows, cols, err)
		}
	}
	for _, tc := range []struct {
		rangeIn string
		limit   int64
	}{
		{"A1:B2", 200}, {"Tab!A:A", 200}, {"Tab!1:2", 200}, {"Tab!A1:F501", 500}, {"Tab!A1:F50", 49},
		{"Tab!A1:AZ1", 200}, {"Tab!B2:A1", 200}, {"Tab!A0:B2", 200}, {"''!A1", 200}, {"Tab!A1:B2 ", 200},
		{"Tab!A1", 0}, {"Tab!A1", 501},
	} {
		if got, _, _, err := ValidateSheetsRange(tc.rangeIn, tc.limit); err == nil || got != "" {
			t.Fatal("invalid range accepted", tc.rangeIn, tc.limit, err)
		}
	}
}

func TestSheetsReadsUseBoundedGetRequests(t *testing.T) {
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" {
			t.Fatal("unexpected write", r.Method)
		}
		switch r.URL.Path {
		case "/v4/spreadsheets/sheet1":
			if !strings.Contains(r.URL.Query().Get("fields"), "sheets(properties") || !strings.Contains(r.URL.Query().Get("fields"), "gridProperties") {
				t.Fatal("metadata read is not bounded to tab properties", r.URL.String())
			}
			return reply(200, `{"spreadsheetId":"sheet1","spreadsheetUrl":"https://docs.google.com/spreadsheets/d/sheet1","properties":{"title":"Keuangan"},"sheets":[{"properties":{"sheetId":1,"title":"Januari","gridProperties":{"rowCount":1000,"columnCount":26,"frozenRowCount":1}},"data":[{"rowData":[{"values":[{"formattedValue":"secret"}]}]}]},{"properties":{"sheetId":2,"title":"Februari"}}]}`), nil
		case "/v4/spreadsheets/sheet1/values/'Januari'!A1:C3":
			q := r.URL.Query()
			if q.Get("valueRenderOption") != "FORMATTED_VALUE" || q.Get("majorDimension") != "ROWS" || q.Get("fields") != "range,majorDimension,values" {
				t.Fatal("values read options", r.URL.String())
			}
			return reply(200, `{"range":"Januari!A1:C3","majorDimension":"ROWS","values":[["a","b"],["c"]]}`), nil
		}
		return reply(404, `{}`), nil
	})})
	info, err := c.SheetsMetadata(context.Background(), "sheet1")
	if err != nil || calls != 1 || info.Title != "Keuangan" || len(info.Tabs) != 2 || info.Tabs[0].Title != "Januari" || info.Tabs[0].Rows != 1000 || info.Tabs[0].FrozenRows != 1 || info.Tabs[1].Rows != 0 || info.URL != "https://docs.google.com/spreadsheets/d/sheet1" {
		t.Fatal("metadata contract", info, err, calls)
	}
	values, err := c.SheetsValues(context.Background(), "sheet1", "Januari!A1:C3", 200)
	if err != nil || calls != 2 || values.Range != "'Januari'!A1:C3" || values.RowsReturned != 2 || len(values.Rows) != 2 || len(values.Rows[0]) != 3 || values.Rows[0][2] != "" || values.Rows[1][0] != "c" {
		t.Fatal("values contract", values, err, calls)
	}
}

func TestSheetsReadsRefuseBeforeRequestAndReportBounds(t *testing.T) {
	for _, id := range []string{"", "../sheet", strings.Repeat("a", 257)} {
		calls := 0
		c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(*http.Request) (*http.Response, error) { calls++; return reply(200, "{}"), nil })})
		if _, err := c.SheetsMetadata(context.Background(), id); err == nil || !strings.Contains(err.Error(), "exact spreadsheet ID") || calls != 0 {
			t.Fatal("invalid ID reached the request", id, err, calls)
		}
	}
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		switch r.URL.Path {
		case "/v4/spreadsheets/sheet1":
			return reply(200, `{"spreadsheetId":"other","properties":{"title":"x"}}`), nil
		case "/v4/spreadsheets/sheet1/values/'Januari'!A1:A2":
			return reply(200, `{"range":"Januari!A1:A2","values":[["`+strings.Repeat("é", 1200)+`"],["tiny"]]}`), nil
		case "/v4/spreadsheets/big/values/'Januari'!A1:A1":
			return reply(200, strings.Repeat("x", maxContextResponse+1)), nil
		}
		return reply(404, `{}`), nil
	})})
	if _, err := c.SheetsMetadata(context.Background(), "sheet1"); err == nil || !strings.Contains(err.Error(), "ID mismatch") || calls != 1 {
		t.Fatal("mismatched spreadsheet accepted", err, calls)
	}
	values, err := c.SheetsValues(context.Background(), "sheet1", "Januari!A1:A2", 200)
	if err != nil || values.TruncatedCells != 1 || len(values.Rows[0][0]) != sheetsCellMax || values.Rows[1][0] != "tiny" || !utf8.ValidString(values.Rows[0][0]) {
		t.Fatal("cell truncation not reported", err, values.TruncatedCells)
	}
	if _, err := c.SheetsValues(context.Background(), "big", "Januari!A1", 200); err == nil || !strings.Contains(err.Error(), "2 MiB read limit") {
		t.Fatal("oversized values response not explained", err)
	}
	if _, err := c.SheetsValues(context.Background(), "sheet1", "Januari!A1", 200); err == nil {
		t.Fatal("invalid range reached the request")
	}
}

func TestSheetsProviderErrorsStaySanitized(t *testing.T) {
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(*http.Request) (*http.Response, error) {
		return reply(403, `{"error":{"message":"PRIVATE_PROVIDER_DETAIL"}}`), nil
	})})
	if _, err := c.SheetsValues(context.Background(), "sheet1", "Tab!A1:A1", 200); err == nil || !strings.Contains(err.Error(), "HTTP 403") || strings.Contains(err.Error(), "PRIVATE") {
		t.Fatal("provider error not sanitized", err)
	}
}

func TestSheetsTabReadsUsedAreaThroughWindow(t *testing.T) {
	metadata := `{"spreadsheetId":"sheet1","properties":{"title":"Keuangan"},"sheets":[{"properties":{"sheetId":1,"title":"Januari","gridProperties":{"rowCount":1000,"columnCount":26}}},{"properties":{"sheetId":2,"title":"Lebar","gridProperties":{"rowCount":10,"columnCount":60}}},{"properties":{"sheetId":3,"title":"Kecil","gridProperties":{"rowCount":5,"columnCount":3}}}]}`
	full := []string{}
	for i := 0; i < 50; i++ {
		full = append(full, `["x","y"]`)
	}
	for _, tc := range []struct {
		tab, wantWindow, wantUsed string
		startRow, limit           int64
		body                      string
		reached, cut, empty       bool
	}{
		{"Januari", "/v4/spreadsheets/sheet1/values/'Januari'!A1:Z50", "'Januari'!A1:B50", 1, 50, `{"values":[` + strings.Join(full, ",") + `]}`, true, false, false},
		{"Januari", "/v4/spreadsheets/sheet1/values/'Januari'!A1:Z200", "'Januari'!A1:B2", 1, 200, `{"values":[["h1","h2"],["a"]]}`, false, false, false},
		{"Januari", "/v4/spreadsheets/sheet1/values/'Januari'!A51:Z250", "'Januari'!A51:A51", 51, 200, `{"values":[["tail"],["","",""]]}`, false, false, false},
		{"Lebar", "/v4/spreadsheets/sheet1/values/'Lebar'!A1:AX10", "'Lebar'!A1:A1", 1, 200, `{"values":[["only"]]}`, false, true, false},
		{"Kecil", "", "", 6, 200, `{"values":[]}`, false, false, true},
	} {
		calls := 0
		c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
			calls++
			switch r.URL.Path {
			case "/v4/spreadsheets/sheet1":
				return reply(200, metadata), nil
			case tc.wantWindow:
				return reply(200, tc.body), nil
			}
			return reply(404, `{}`), nil
		})})
		out, err := c.SheetsTab(context.Background(), "sheet1", tc.tab, tc.startRow, tc.limit)
		wantCalls := 2
		if tc.empty {
			wantCalls = 1
		}
		if err != nil || calls != wantCalls || out.Tab != tc.tab || out.UsedRange != tc.wantUsed || out.LimitReached != tc.reached || out.ColumnsCut != tc.cut || (len(out.Rows) == 0) != tc.empty {
			t.Fatal("tab window contract", tc.tab, tc.startRow, out, err, calls)
		}
	}
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(*http.Request) (*http.Response, error) {
		calls++
		return reply(200, metadata), nil
	})})
	if _, err := c.SheetsTab(context.Background(), "sheet1", "Februari", 1, 200); err == nil || !strings.Contains(err.Error(), `tab "Februari" not found`) || !strings.Contains(err.Error(), "Januari, Lebar, Kecil") || calls != 1 {
		t.Fatal("missing tab not refused with the tab list", err, calls)
	}
	if _, err := c.SheetsTab(context.Background(), "sheet1", "Januari", 0, 200); err == nil || calls != 1 {
		t.Fatal("invalid start row reached the request", err)
	}
}
