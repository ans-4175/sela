package actions

import (
	"encoding/json"
	"strings"
	"testing"
)

func flag(b bool) *bool { return &b }

func num(n int64) *int64 { return &n }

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
	if (&SheetsPlan{Set: set}).Validate("sheets.set") != nil {
		t.Fatal("valid set plan refused")
	}
	for action, plan := range map[string]*SheetsPlan{
		"sheets.set":     {Set: set, Append: &SheetsAppendInput{SpreadsheetID: "sheet1", Range: "Tab!A:A", Values: [][]string{{"a"}}}},
		"sheets.add-tab": {Set: set},
		"sheets.delete":  {Set: set},
		"sheets.append":  {Append: &SheetsAppendInput{SpreadsheetID: "sheet1", Values: [][]string{{"a"}}}},
	} {
		if err := plan.Validate(action); err == nil {
			t.Fatal("wrong or missing input accepted", action)
		}
	}
	if err := (&SheetsPlan{SpreadsheetID: "bad id", Set: set}).Validate("sheets.set"); err == nil {
		t.Fatal("bad plan spreadsheet ID accepted")
	}
}

func TestDocsInputsValidate(t *testing.T) {
	valid := map[string]interface{ Validate() error }{
		"insert":  &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "Judul", Style: "HEADING_2"}, {Text: "poin", Style: "BULLET"}, {Text: "biasa", Format: &DocsTextStyle{Bold: flag(true), FontSize: 12, TextColor: "#112233", FontFamily: "Arial"}}}},
		"after":   &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{AfterText: "Paragraf pembuka"}, Paragraphs: []DocsParagraph{{Text: "lanjutan"}}},
		"replace": &DocsReplaceAllInput{DocumentID: "doc1", Find: "old phrase", Replace: "new", MatchCase: true},
		"format":  &DocsFormatInput{DocumentID: "doc1", Targets: []DocsFormatTarget{{Paragraph: "satu frasa di sini", Substring: "frasa", Text: &DocsTextStyle{Italic: flag(true)}}, {Paragraph: "Judul", ParagraphStyle: &DocsParagraphStyle{NamedStyle: "HEADING_1", Alignment: "CENTER", LineSpacing: 150, SpaceAbove: 6}}}},
		"rows":    &DocsAddTableRowsInput{DocumentID: "doc1", Table: "Nama", Values: [][]string{{"a", "b"}, {"c", ""}}},
	}
	for name, in := range valid {
		if err := in.Validate(); err != nil {
			t.Fatal("valid input refused", name, err)
		}
	}
	invalid := map[string]interface{ Validate() error }{
		"both anchors":  &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true, AfterText: "x"}, Paragraphs: []DocsParagraph{{Text: "a"}}},
		"no anchor":     &DocsInsertInput{DocumentID: "doc1", Paragraphs: []DocsParagraph{{Text: "a"}}},
		"no paragraphs": &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}},
		"newline":       &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "a\nb"}}},
		"blank":         &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "  "}}},
		"bad style":     &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "a", Style: "H1"}}},
		"bad font":      &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "a", Format: &DocsTextStyle{FontFamily: "Comic Neue"}}}},
		"empty style":   &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "a", Format: &DocsTextStyle{}}}},
		"short find":    &DocsReplaceAllInput{DocumentID: "doc1", Find: "a", Replace: "b"},
		"same":          &DocsReplaceAllInput{DocumentID: "doc1", Find: "ab", Replace: "ab"},
		"missing sub":   &DocsFormatInput{DocumentID: "doc1", Targets: []DocsFormatTarget{{Paragraph: "abc def", Substring: "xyz", Text: &DocsTextStyle{Bold: flag(true)}}}},
		"sub with para": &DocsFormatInput{DocumentID: "doc1", Targets: []DocsFormatTarget{{Paragraph: "abc def", Substring: "abc", ParagraphStyle: &DocsParagraphStyle{NamedStyle: "TITLE"}}}},
		"nothing":       &DocsFormatInput{DocumentID: "doc1", Targets: []DocsFormatTarget{{Paragraph: "abc"}}},
		"bad align":     &DocsFormatInput{DocumentID: "doc1", Targets: []DocsFormatTarget{{Paragraph: "abc", ParagraphStyle: &DocsParagraphStyle{Alignment: "RIGHT"}}}},
		"no targets":    &DocsFormatInput{DocumentID: "doc1"},
		"cell newline":  &DocsAddTableRowsInput{DocumentID: "doc1", Table: "Nama", Values: [][]string{{"a\nb"}}},
		"empty row":     &DocsAddTableRowsInput{DocumentID: "doc1", Table: "Nama", Values: [][]string{{"a"}, {}}},
		"no table":      &DocsAddTableRowsInput{DocumentID: "doc1", Values: [][]string{{"a"}}},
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
	if (&DocsPlan{ReplaceAll: in}).Validate("docs.replace-all") != nil {
		t.Fatal("valid plan refused")
	}
	for action, plan := range map[string]*DocsPlan{"docs.replace-all": {ReplaceAll: in, Insert: &DocsInsertInput{DocumentID: "doc1", At: DocsAnchor{End: true}, Paragraphs: []DocsParagraph{{Text: "a"}}}}, "docs.insert": {ReplaceAll: in}, "docs.delete": {ReplaceAll: in}} {
		if err := plan.Validate(action); err == nil {
			t.Fatal("wrong or missing input accepted", action)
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
