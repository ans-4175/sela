package actions

import (
	"encoding/json"
	"strings"
	"testing"
)

func flag(b bool) *bool { return &b }

func num(n int64) *int64 { return &n }

func numf(f float64) *float64 { return &f }

func TestSheetsInputsValidate(t *testing.T) {
	valid := map[string]interface{ Validate() error }{
		"create":  &SheetsCreateInput{Title: "Keuangan 2027", Tabs: []string{"Januari", "Februari"}, Initial: &SheetsBlock{Tab: "Januari", Values: [][]string{{"a", "b"}, {"1", "2"}}}},
		"add-tab": &SheetsAddTabInput{SpreadsheetID: "sheet1", Title: "Maret", Rows: 200, Columns: 10},
		"set":     &SheetsSetInput{SpreadsheetID: "sheet1", Range: "Tab!A1:B2", Values: [][]string{{"a", "b"}, {"", ""}}},
		"append":  &SheetsAppendInput{SpreadsheetID: "sheet1", Range: "Tab!A:C", Values: [][]string{{"2026-12-30", "Bahan", "125000"}}},
		"format":  &SheetsFormatInput{SpreadsheetID: "sheet1", Range: "Tab!A1:C1", Cells: &SheetsCellStyle{Bold: flag(true), BackgroundColor: "#D9EAD3", HAlign: "CENTER", NumberFormat: "#,##0"}, ColumnWidth: 140, FreezeRows: num(1)},
		"freeze0": &SheetsFormatInput{SpreadsheetID: "sheet1", Range: "Tab!A1", FreezeRows: num(0)},
		"formula": &SheetsSetInput{SpreadsheetID: "sheet1", Range: "Tab!A1", Values: [][]string{{"=SUM(A1:A2)"}}},
	}
	for name, in := range valid {
		if err := in.Validate(); err != nil {
			t.Fatal("valid input refused", name, err)
		}
	}
	invalid := map[string]interface{ Validate() error }{
		"title":      &SheetsCreateInput{Title: " ", Tabs: []string{"A"}},
		"no tabs":    &SheetsCreateInput{Title: "x"},
		"dup tabs":   &SheetsCreateInput{Title: "x", Tabs: []string{"A", "A"}},
		"other tab":  &SheetsCreateInput{Title: "x", Tabs: []string{"A"}, Initial: &SheetsBlock{Tab: "B", Values: [][]string{{"a"}}}},
		"bad id":     &SheetsAddTabInput{SpreadsheetID: "../x", Title: "A"},
		"huge tab":   &SheetsAddTabInput{SpreadsheetID: "s", Title: "A", Rows: 100000, Columns: 100000},
		"ragged":     &SheetsSetInput{SpreadsheetID: "s", Range: "Tab!A1:B2", Values: [][]string{{"a", "b"}, {"c"}}},
		"empty":      &SheetsSetInput{SpreadsheetID: "s", Range: "Tab!A1:B2"},
		"too many":   &SheetsSetInput{SpreadsheetID: "s", Range: "Tab!A1:B2", Values: make([][]string, 501)},
		"wide":       &SheetsAppendInput{SpreadsheetID: "s", Range: "Tab!A:C", Values: [][]string{make([]string, 51)}},
		"long cell":  &SheetsSetInput{SpreadsheetID: "s", Range: "Tab!A1", Values: [][]string{{strings.Repeat("x", 10001)}}},
		"nul":        &SheetsSetInput{SpreadsheetID: "s", Range: "Tab!A1", Values: [][]string{{"a\x00b"}}},
		"bad color":  &SheetsFormatInput{SpreadsheetID: "s", Range: "Tab!A1", Cells: &SheetsCellStyle{TextColor: "red"}},
		"bad align":  &SheetsFormatInput{SpreadsheetID: "s", Range: "Tab!A1", Cells: &SheetsCellStyle{HAlign: "MIDDLE"}},
		"font big":   &SheetsFormatInput{SpreadsheetID: "s", Range: "Tab!A1", Cells: &SheetsCellStyle{FontSize: 500}},
		"nothing":    &SheetsFormatInput{SpreadsheetID: "s", Range: "Tab!A1"},
		"freeze big": &SheetsFormatInput{SpreadsheetID: "s", Range: "Tab!A1", FreezeRows: num(101)},
		"width big":  &SheetsFormatInput{SpreadsheetID: "s", Range: "Tab!A1", ColumnWidth: 5000},
	}
	for name, in := range invalid {
		if err := in.Validate(); err == nil {
			t.Fatal("invalid input accepted", name)
		}
	}
}

func TestSheetsPlanValidateBindsOneInputPerAction(t *testing.T) {
	set := &SheetsSetInput{SpreadsheetID: "sheet1", Range: "Tab!A1", Values: [][]string{{"a"}}}
	if (&SheetsPlan{SpreadsheetID: "sheet1", Set: set}).Validate("sheets.set") != nil {
		t.Fatal("valid set plan refused")
	}
	for _, tc := range []struct {
		action string
		plan   *SheetsPlan
	}{
		{"sheets.set", &SheetsPlan{SpreadsheetID: "sheet1", Set: set, Append: &SheetsAppendInput{SpreadsheetID: "sheet1", Range: "Tab!A:A", Values: [][]string{{"a"}}}}},
		{"sheets.add-tab", &SheetsPlan{SpreadsheetID: "sheet1", Set: set}},
		{"sheets.delete", &SheetsPlan{SpreadsheetID: "sheet1", Set: set}},
		{"sheets.append", &SheetsPlan{SpreadsheetID: "sheet1", Append: &SheetsAppendInput{SpreadsheetID: "sheet1", Values: [][]string{{"a"}}}}},
		{"sheets.set", &SheetsPlan{SpreadsheetID: "other", Set: set}},
		{"sheets.set", &SheetsPlan{Set: set}},
		{"sheets.validate", &SheetsPlan{SpreadsheetID: "sheet1", Validation: &SheetsValidateInput{SpreadsheetID: "sheet1", Range: "Tab!A1"}}},
		{"sheets.conditional-format", &SheetsPlan{SpreadsheetID: "sheet1", Conditional: &SheetsConditionalInput{SpreadsheetID: "sheet1", Range: "Tab!A1", When: SheetsCondition{TextEquals: "a"}}}},
	} {
		if err := tc.plan.Validate(tc.action); err == nil {
			t.Fatal("wrong, mismatched or missing input accepted", tc.action)
		}
	}
}

func TestDocsInputsValidate(t *testing.T) {
	valid := map[string]interface{ Validate() error }{
		"insert":            &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "Judul", Style: "HEADING_2"}, {Text: "poin", Style: "BULLET"}, {Text: "biasa", Format: &DocsTextStyle{Bold: flag(true), FontSize: 12, TextColor: "#112233", FontFamily: "Arial"}}}},
		"after":             &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{AfterText: "Paragraf pembuka"}, Paragraphs: []DocsParagraph{{Text: "lanjutan"}}},
		"replace":           &DocsReplaceAllInput{DocumentID: "doc1", Find: "old phrase", Replace: "new", MatchCase: true},
		"format":            &DocsFormatInput{DocumentID: "doc1", Targets: []DocsFormatTarget{{Paragraph: "satu frasa di sini", Substring: "frasa", Text: &DocsTextStyle{Italic: flag(true)}}, {Paragraph: "Judul", ParagraphStyle: &DocsParagraphStyle{NamedStyle: "HEADING_1", Alignment: "CENTER", LineSpacing: 150, SpaceAbove: 6}}}},
		"rows":              &DocsAddTableRowsInput{DocumentID: "doc1", Table: "Nama", Values: [][]string{{"a", "b"}, {"c", ""}}},
		"any google font":   &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "a", Format: &DocsTextStyle{FontFamily: "Playfair Display"}}}},
		"page break before": &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "a", Paragraph: &DocsParagraphStyle{PageBreakBefore: flag(true)}}}},
		"layout":            &DocsLayoutInput{DocumentID: "doc1", Paper: "A4", Margins: &DocsMargins{Top: numf(2.5), Left: numf(2)}, DefaultFont: "Times New Roman", DefaultFontSize: 12, DefaultLineSpacing: 115},
		"create":            &DocsCreateInput{Title: "Surat"},
		"validate":          &SheetsValidateInput{SpreadsheetID: "sheet1", Range: "Tab!A1:A10", List: []string{"Baru", "Selesai"}, Message: "Pilih status"},
		"validate range":    &SheetsValidateInput{SpreadsheetID: "sheet1", Range: "Tab!A1:A10", ListRange: "Tab!Z1:Z3"},
		"conditional":       &SheetsConditionalInput{SpreadsheetID: "sheet1", Range: "Tab!A1:C9", When: SheetsCondition{TextEquals: "Lunas"}, Cells: &SheetsCellStyle{Bold: flag(true), BackgroundColor: "#D9EAD3"}},
		"merge":             &SheetsFormatInput{SpreadsheetID: "sheet1", Range: "Tab!A1:C1", Merge: flag(true), RowHeight: 32},
		"formulas":          &SheetsSetInput{SpreadsheetID: "sheet1", Range: "Tab!A1:B1", Values: [][]string{{"total", ""}}, Formulas: map[string]string{"B1": "=SUM(A2:A5)"}},
	}
	for name, in := range valid {
		if err := in.Validate(); err != nil {
			t.Fatal("valid input refused", name, err)
		}
	}
	invalid := map[string]interface{ Validate() error }{
		"both anchors":       &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true, AfterText: "x"}, Paragraphs: []DocsParagraph{{Text: "a"}}},
		"no anchor":          &DocsInsertInput{DocumentID: "doc1", Paragraphs: []DocsParagraph{{Text: "a"}}},
		"no paragraphs":      &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}},
		"newline":            &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "a\nb"}}},
		"blank":              &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "  "}}},
		"bad style":          &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "a", Style: "H1"}}},
		"bad font":           &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "a", Format: &DocsTextStyle{FontFamily: "Bad<Font>"}}}},
		"empty style":        &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "a", Format: &DocsTextStyle{}}}},
		"short find":         &DocsReplaceAllInput{DocumentID: "doc1", Find: "a", Replace: "b"},
		"same":               &DocsReplaceAllInput{DocumentID: "doc1", Find: "ab", Replace: "ab"},
		"missing sub":        &DocsFormatInput{DocumentID: "doc1", Targets: []DocsFormatTarget{{Paragraph: "abc def", Substring: "xyz", Text: &DocsTextStyle{Bold: flag(true)}}}},
		"sub with para":      &DocsFormatInput{DocumentID: "doc1", Targets: []DocsFormatTarget{{Paragraph: "abc def", Substring: "abc", ParagraphStyle: &DocsParagraphStyle{NamedStyle: "TITLE"}}}},
		"nothing":            &DocsFormatInput{DocumentID: "doc1", Targets: []DocsFormatTarget{{Paragraph: "abc"}}},
		"bad align":          &DocsFormatInput{DocumentID: "doc1", Targets: []DocsFormatTarget{{Paragraph: "abc", ParagraphStyle: &DocsParagraphStyle{Alignment: "RIGHT"}}}},
		"no targets":         &DocsFormatInput{DocumentID: "doc1"},
		"cell newline":       &DocsAddTableRowsInput{DocumentID: "doc1", Table: "Nama", Values: [][]string{{"a\nb"}}},
		"empty row":          &DocsAddTableRowsInput{DocumentID: "doc1", Table: "Nama", Values: [][]string{{"a"}, {}}},
		"no table":           &DocsAddTableRowsInput{DocumentID: "doc1", Values: [][]string{{"a"}}},
		"named in insert":    &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "a", Paragraph: &DocsParagraphStyle{NamedStyle: "TITLE"}}}},
		"bad paper":          &DocsLayoutInput{DocumentID: "doc1", Paper: "F4"},
		"landscape no paper": &DocsLayoutInput{DocumentID: "doc1", Landscape: true},
		"layout nothing":     &DocsLayoutInput{DocumentID: "doc1"},
		"margin huge":        &DocsLayoutInput{DocumentID: "doc1", Margins: &DocsMargins{Top: numf(12)}},
		"create blank":       &DocsCreateInput{Title: " "},
		"validate both":      &SheetsValidateInput{SpreadsheetID: "sheet1", Range: "Tab!A1", List: []string{"a"}, ListRange: "Tab!Z1"},
		"validate none":      &SheetsValidateInput{SpreadsheetID: "sheet1", Range: "Tab!A1"},
		"cond nothing":       &SheetsConditionalInput{SpreadsheetID: "sheet1", Range: "Tab!A1", When: SheetsCondition{TextEquals: "a"}},
		"cond two":           &SheetsConditionalInput{SpreadsheetID: "sheet1", Range: "Tab!A1", When: SheetsCondition{TextEquals: "a", NumberLess: numf(3)}, Cells: &SheetsCellStyle{Bold: flag(true)}},
		"cond wide":          &SheetsConditionalInput{SpreadsheetID: "sheet1", Range: "Tab!A1", When: SheetsCondition{TextEquals: "a"}, Cells: &SheetsCellStyle{NumberFormat: "#,##0"}},
		"formula no eq":      &SheetsSetInput{SpreadsheetID: "sheet1", Range: "Tab!A1", Values: [][]string{{"a"}}, Formulas: map[string]string{"A1": "SUM(A2)"}},
	}
	for name, in := range invalid {
		if err := in.Validate(); err == nil {
			t.Fatal("invalid input accepted", name)
		}
	}
	insert := &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "a"}}}
	if err := insert.Validate(); err != nil || insert.Paragraphs[0].Style != "NORMAL_TEXT" {
		t.Fatal("default style not applied", err)
	}
}

func TestDocsPlanValidateAndJSONShape(t *testing.T) {
	in := &DocsReplaceAllInput{DocumentID: "doc1", Find: "ab", Replace: "ba"}
	if (&DocsPlan{DocumentID: "doc1", ReplaceAll: in}).Validate("docs.replace-all") != nil || (&DocsPlan{Create: &DocsCreateInput{Title: "x"}}).Validate("docs.create") != nil {
		t.Fatal("valid plan refused")
	}
	for _, tc := range []struct {
		action string
		plan   *DocsPlan
	}{
		{"docs.replace-all", &DocsPlan{DocumentID: "doc1", ReplaceAll: in, Insert: &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "a"}}}}},
		{"docs.insert", &DocsPlan{DocumentID: "doc1", ReplaceAll: in}},
		{"docs.delete", &DocsPlan{DocumentID: "doc1", ReplaceAll: in}},
		{"docs.create", &DocsPlan{DocumentID: "doc1", Create: &DocsCreateInput{Title: "x"}}},
		{"docs.replace-all", &DocsPlan{ReplaceAll: in}},
		{"docs.layout", &DocsPlan{DocumentID: "doc1", Layout: &DocsLayoutInput{DocumentID: "doc1"}}},
	} {
		if err := tc.plan.Validate(tc.action); err == nil {
			t.Fatal("wrong, mismatched or missing input accepted", tc.action)
		}
	}
	raw, err := json.Marshal(&SheetsFormatInput{SpreadsheetID: "s", Range: "Tab!A1", FreezeRows: num(0)})
	if err != nil || !strings.Contains(string(raw), `"freeze_rows":0`) {
		t.Fatal("explicit zero freeze not preserved", string(raw), err)
	}
	var back SheetsFormatInput
	if json.Unmarshal(raw, &back) != nil || back.FreezeRows == nil || *back.FreezeRows != 0 {
		t.Fatal("explicit zero freeze not round-tripped")
	}
}
