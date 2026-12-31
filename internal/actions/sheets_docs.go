package actions

import (
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"strings"
)

const (
	SheetsValueMaxRows      = 500
	SheetsValueMaxColumns   = 50
	SheetsCellMax           = 10000
	SheetsValuesMaxBytes    = 1 << 20
	SheetsFormatMaxRows     = 100
	SheetsFormatMaxColumns  = 20
	DocsInsertMaxParagraphs = 200
	DocsInsertMaxBytes      = 100000
	DocsParagraphMaxBytes   = 50000
	DocsReplaceMaxFound     = 100
	DocsFormatMaxTargets    = 50
	DocsTableRowsMax        = 50
)

var (
	hexColor     = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
	fileID       = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
	sheetsHAlign = map[string]bool{"LEFT": true, "CENTER": true, "RIGHT": true}
	sheetsVAlign = map[string]bool{"TOP": true, "MIDDLE": true, "BOTTOM": true}
	sheetsWrap   = map[string]bool{"WRAP": true, "OVERFLOW": true, "CLIP": true}
	docsNamed    = map[string]bool{"NORMAL_TEXT": true, "TITLE": true, "SUBTITLE": true, "HEADING_1": true, "HEADING_2": true, "HEADING_3": true, "HEADING_4": true, "HEADING_5": true, "HEADING_6": true, "BULLET": true, "NUMBERED": true}
	docsAlign    = map[string]bool{"START": true, "CENTER": true, "END": true, "JUSTIFIED": true}
	docsFonts    = map[string]bool{"Arial": true, "Calibri": true, "Cambria": true, "Comic Sans MS": true, "Courier New": true, "Georgia": true, "Impact": true, "Roboto": true, "Times New Roman": true, "Trebuchet MS": true, "Verdana": true}
)

// Sheets inputs are what the caller writes; the same structs are frozen inside the plan.

type SheetsCellStyle struct {
	Bold            *bool  `json:"bold,omitempty"`
	Italic          *bool  `json:"italic,omitempty"`
	Underline       *bool  `json:"underline,omitempty"`
	Strikethrough   *bool  `json:"strikethrough,omitempty"`
	FontSize        int64  `json:"font_size,omitempty"`
	TextColor       string `json:"text_color,omitempty"`
	BackgroundColor string `json:"background_color,omitempty"`
	HAlign          string `json:"h_align,omitempty"`
	VAlign          string `json:"v_align,omitempty"`
	Wrap            string `json:"wrap,omitempty"`
	NumberFormat    string `json:"number_format,omitempty"`
}

func (s *SheetsCellStyle) Validate() error {
	if s == nil {
		return nil
	}
	if s.Bold == nil && s.Italic == nil && s.Underline == nil && s.Strikethrough == nil && s.FontSize == 0 && s.TextColor == "" && s.BackgroundColor == "" && s.HAlign == "" && s.VAlign == "" && s.Wrap == "" && s.NumberFormat == "" {
		return errors.New("cells needs at least one format field")
	}
	if s.FontSize < 0 || s.FontSize > 400 || !hexOrEmpty(s.TextColor) || !hexOrEmpty(s.BackgroundColor) || !inOrEmpty(sheetsHAlign, s.HAlign) || !inOrEmpty(sheetsVAlign, s.VAlign) || !inOrEmpty(sheetsWrap, s.Wrap) || len(s.NumberFormat) > 255 || strings.ContainsAny(s.NumberFormat, "\r\n\x00") {
		return errors.New("unsupported cell format; colors are #RRGGBB, font size 1-400, h_align LEFT|CENTER|RIGHT, v_align TOP|MIDDLE|BOTTOM, wrap WRAP|OVERFLOW|CLIP")
	}
	return nil
}

type SheetsBlock struct {
	Tab    string     `json:"tab"`
	Values [][]string `json:"values"`
}

type SheetsCreateInput struct {
	Title   string       `json:"title"`
	Tabs    []string     `json:"tabs"`
	Initial *SheetsBlock `json:"initial,omitempty"`
}

type SheetsAddTabInput struct {
	SpreadsheetID string `json:"spreadsheet_id"`
	Title         string `json:"title"`
	Rows          int64  `json:"rows,omitempty"`
	Columns       int64  `json:"columns,omitempty"`
}

type SheetsSetInput struct {
	SpreadsheetID string     `json:"spreadsheet_id"`
	Range         string     `json:"range"`
	Values        [][]string `json:"values"`
}

type SheetsAppendInput struct {
	SpreadsheetID string     `json:"spreadsheet_id"`
	Range         string     `json:"range"`
	Values        [][]string `json:"values"`
}

type SheetsFormatInput struct {
	SpreadsheetID string           `json:"spreadsheet_id"`
	Range         string           `json:"range"`
	Cells         *SheetsCellStyle `json:"cells,omitempty"`
	ColumnWidth   int64            `json:"column_width,omitempty"`
	FreezeRows    *int64           `json:"freeze_rows,omitempty"`
	FreezeColumns *int64           `json:"freeze_columns,omitempty"`
}

type SheetsPlan struct {
	SpreadsheetID string             `json:"spreadsheet_id,omitempty"`
	FileTitle     string             `json:"file_title,omitempty"`
	Before        json.RawMessage    `json:"before,omitempty"`
	Create        *SheetsCreateInput `json:"create,omitempty"`
	AddTab        *SheetsAddTabInput `json:"add_tab,omitempty"`
	Set           *SheetsSetInput    `json:"set,omitempty"`
	Append        *SheetsAppendInput `json:"append,omitempty"`
	Format        *SheetsFormatInput `json:"format,omitempty"`
}

func ValidFileID(id string) bool { return fileID.MatchString(id) }

func validTabTitle(title string) error {
	if strings.TrimSpace(title) == "" || len(title) > 100 || strings.ContainsAny(title, "\r\n\x00") {
		return errors.New("tab titles are required, at most 100 characters, without line breaks")
	}
	return nil
}

func ValidateSheetsValues(values [][]string, maxRows, maxCols, cellMax, totalMax int) error {
	if len(values) == 0 || len(values) > maxRows {
		return errors.New("values needs 1 row or more, within the row limit")
	}
	total := 0
	for _, row := range values {
		if len(row) == 0 || len(row) != len(values[0]) || len(row) > maxCols {
			return errors.New("values must be a rectangle of equal rows, within the column limit")
		}
		for _, cell := range row {
			total += len(cell)
			if len(cell) > cellMax || strings.ContainsAny(cell, "\x00") {
				return errors.New("a cell is too long or contains a NUL character")
			}
		}
	}
	if total > totalMax {
		return errors.New("values exceed the total size limit")
	}
	return nil
}

func (in *SheetsCreateInput) Validate() error {
	if strings.TrimSpace(in.Title) == "" || len(in.Title) > 200 || strings.ContainsAny(in.Title, "\r\n\x00") {
		return errors.New("title is required, at most 200 characters, on one line")
	}
	if len(in.Tabs) == 0 || len(in.Tabs) > 50 {
		return errors.New("create needs 1-50 tab titles")
	}
	seen := map[string]bool{}
	for _, tab := range in.Tabs {
		if err := validTabTitle(tab); err != nil || seen[tab] {
			return errors.New("tab titles are required, unique, at most 100 characters, without line breaks")
		}
		seen[tab] = true
	}
	if in.Initial != nil {
		if !seen[in.Initial.Tab] {
			return errors.New("initial block must name one of the new tabs")
		}
		if err := ValidateSheetsValues(in.Initial.Values, SheetsValueMaxRows, SheetsValueMaxColumns, SheetsCellMax, SheetsValuesMaxBytes); err != nil {
			return err
		}
	}
	return nil
}

func (in *SheetsAddTabInput) Validate() error {
	if !ValidFileID(in.SpreadsheetID) || validTabTitle(in.Title) != nil {
		return errors.New("spreadsheet_id and a new tab title are required")
	}
	if in.Rows < 0 || in.Columns < 0 || in.Rows*in.Columns > 10000000 {
		return errors.New("rows and columns must be non-negative and fit ten million cells")
	}
	return nil
}

func (in *SheetsSetInput) Validate() error {
	if !ValidFileID(in.SpreadsheetID) || in.Range == "" {
		return errors.New("spreadsheet_id and range are required")
	}
	return ValidateSheetsValues(in.Values, SheetsValueMaxRows, SheetsValueMaxColumns, SheetsCellMax, SheetsValuesMaxBytes)
}

func (in *SheetsAppendInput) Validate() error {
	if !ValidFileID(in.SpreadsheetID) || in.Range == "" {
		return errors.New("spreadsheet_id and the table range are required")
	}
	return ValidateSheetsValues(in.Values, SheetsValueMaxRows, SheetsValueMaxColumns, SheetsCellMax, SheetsValuesMaxBytes)
}

func (in *SheetsFormatInput) Validate() error {
	if !ValidFileID(in.SpreadsheetID) || in.Range == "" {
		return errors.New("spreadsheet_id and range are required")
	}
	if err := in.Cells.Validate(); err != nil {
		return err
	}
	for _, freeze := range []*int64{in.FreezeRows, in.FreezeColumns} {
		if freeze != nil && (*freeze < 0 || *freeze > 100) {
			return errors.New("freeze_rows and freeze_columns are 0-100")
		}
	}
	if in.ColumnWidth < 0 || in.ColumnWidth > 1024 || in.ColumnWidth == 0 && in.Cells == nil && in.FreezeRows == nil && in.FreezeColumns == nil {
		return errors.New("format needs cells, column_width 1-1024, freeze_rows or freeze_columns")
	}
	return nil
}

func (p *SheetsPlan) Validate(action string) error {
	var input interface{ Validate() error }
	switch action {
	case "sheets.create":
		input = p.Create
	case "sheets.add-tab":
		input = p.AddTab
	case "sheets.set":
		input = p.Set
	case "sheets.append":
		input = p.Append
	case "sheets.format":
		input = p.Format
	default:
		return errors.New("unsupported Sheets action")
	}
	if countSet(p.Create, p.AddTab, p.Set, p.Append, p.Format) != 1 || input == nil || reflect.ValueOf(input).IsNil() {
		return errors.New("a plan carries exactly one input matching its action")
	}
	if p.SpreadsheetID != "" && !ValidFileID(p.SpreadsheetID) {
		return errors.New("invalid spreadsheet ID")
	}
	return input.Validate()
}

func countSet(pointers ...any) int {
	n := 0
	for _, p := range pointers {
		if p != nil && !reflect.ValueOf(p).IsNil() {
			n++
		}
	}
	return n
}

type DocsAnchor struct {
	End       bool   `json:"end,omitempty"`
	AfterText string `json:"after_text,omitempty"`
}

func (a DocsAnchor) Validate() error {
	if a.End == (a.AfterText != "") || !a.End && (len(a.AfterText) > DocsParagraphMaxBytes || strings.ContainsAny(a.AfterText, "\r\n\x00")) {
		return errors.New("at needs exactly one of end or after_text (one exact full paragraph, no line breaks)")
	}
	return nil
}

type DocsTextStyle struct {
	Bold            *bool  `json:"bold,omitempty"`
	Italic          *bool  `json:"italic,omitempty"`
	Underline       *bool  `json:"underline,omitempty"`
	Strikethrough   *bool  `json:"strikethrough,omitempty"`
	FontSize        int64  `json:"font_size,omitempty"`
	TextColor       string `json:"text_color,omitempty"`
	BackgroundColor string `json:"background_color,omitempty"`
	FontFamily      string `json:"font_family,omitempty"`
}

func (s *DocsTextStyle) Validate() error {
	if s == nil {
		return nil
	}
	if s.Bold == nil && s.Italic == nil && s.Underline == nil && s.Strikethrough == nil && s.FontSize == 0 && s.TextColor == "" && s.BackgroundColor == "" && s.FontFamily == "" {
		return errors.New("text needs at least one style field")
	}
	if s.FontSize < 0 || s.FontSize > 400 || !hexOrEmpty(s.TextColor) || !hexOrEmpty(s.BackgroundColor) || s.FontFamily != "" && !docsFonts[s.FontFamily] {
		return errors.New("unsupported text style; colors are #RRGGBB, font size 1-400, font family from the fixed list in the skill")
	}
	return nil
}

type DocsParagraph struct {
	Style  string         `json:"style,omitempty"`
	Text   string         `json:"text"`
	Format *DocsTextStyle `json:"format,omitempty"`
}

type DocsInsertInput struct {
	DocumentID string          `json:"document_id"`
	At         DocsAnchor      `json:"at"`
	Paragraphs []DocsParagraph `json:"paragraphs"`
}

type DocsReplaceAllInput struct {
	DocumentID string `json:"document_id"`
	Find       string `json:"find"`
	Replace    string `json:"replace"`
	MatchCase  bool   `json:"match_case"`
}

type DocsParagraphStyle struct {
	NamedStyle  string  `json:"named_style,omitempty"`
	Alignment   string  `json:"alignment,omitempty"`
	LineSpacing int64   `json:"line_spacing,omitempty"`
	SpaceAbove  float64 `json:"space_above,omitempty"`
	SpaceBelow  float64 `json:"space_below,omitempty"`
}

type DocsFormatTarget struct {
	Paragraph      string              `json:"paragraph"`
	Substring      string              `json:"substring,omitempty"`
	ParagraphStyle *DocsParagraphStyle `json:"paragraph_style,omitempty"`
	Text           *DocsTextStyle      `json:"text,omitempty"`
}

type DocsFormatInput struct {
	DocumentID string             `json:"document_id"`
	Targets    []DocsFormatTarget `json:"targets"`
}

type DocsAddTableRowsInput struct {
	DocumentID string     `json:"document_id"`
	Table      string     `json:"table"`
	Values     [][]string `json:"values"`
}

type DocsPlan struct {
	DocumentID   string                 `json:"document_id,omitempty"`
	Title        string                 `json:"title,omitempty"`
	RevisionID   string                 `json:"revision_id,omitempty"`
	Before       json.RawMessage        `json:"before,omitempty"`
	Insert       *DocsInsertInput       `json:"insert,omitempty"`
	ReplaceAll   *DocsReplaceAllInput   `json:"replace_all,omitempty"`
	Format       *DocsFormatInput       `json:"format,omitempty"`
	AddTableRows *DocsAddTableRowsInput `json:"add_table_rows,omitempty"`
}

func paragraphTextOK(text string, max int) bool {
	return strings.TrimSpace(text) != "" && len(text) <= max && !strings.ContainsAny(text, "\r\n\x00")
}

func (in *DocsInsertInput) Validate() error {
	if !ValidFileID(in.DocumentID) || in.At.Validate() != nil {
		return errors.New("document_id and at (end or after_text) are required")
	}
	if len(in.Paragraphs) == 0 || len(in.Paragraphs) > DocsInsertMaxParagraphs {
		return errors.New("insert needs 1-200 paragraphs")
	}
	total := 0
	for i := range in.Paragraphs {
		p := &in.Paragraphs[i]
		if p.Style == "" {
			p.Style = "NORMAL_TEXT"
		}
		if !docsNamed[p.Style] || !paragraphTextOK(p.Text, DocsParagraphMaxBytes) || p.Format.Validate() != nil {
			return errors.New("each paragraph needs text on one line and a style from the fixed list; text style is optional")
		}
		total += len(p.Text)
	}
	if total > DocsInsertMaxBytes {
		return errors.New("insert exceeds 100,000 characters")
	}
	return nil
}

func (in *DocsReplaceAllInput) Validate() error {
	if !ValidFileID(in.DocumentID) || len(in.Find) < 2 || len(in.Find) > 1000 || len(in.Replace) > 10000 || in.Find == in.Replace || strings.ContainsAny(in.Find+in.Replace, "\r\n\x00") {
		return errors.New("replace-all needs find (2-1000 characters) different from replace (up to 10,000), both on one line")
	}
	return nil
}

func (s *DocsParagraphStyle) Validate() error {
	if s == nil {
		return nil
	}
	if s.NamedStyle == "" && s.Alignment == "" && s.LineSpacing == 0 && s.SpaceAbove == 0 && s.SpaceBelow == 0 {
		return errors.New("paragraph_style needs at least one field")
	}
	if s.NamedStyle != "" && !docsNamed[s.NamedStyle] || !inOrEmpty(docsAlign, s.Alignment) || s.LineSpacing != 0 && (s.LineSpacing < 50 || s.LineSpacing > 300) || s.SpaceAbove < 0 || s.SpaceAbove > 100 || s.SpaceBelow < 0 || s.SpaceBelow > 100 {
		return errors.New("unsupported paragraph style; alignment START|CENTER|END|JUSTIFIED, line_spacing 50-300, space 0-100 pt")
	}
	return nil
}

func (t *DocsFormatTarget) Validate() error {
	if !paragraphTextOK(t.Paragraph, DocsParagraphMaxBytes) || t.ParagraphStyle.Validate() != nil || t.Text.Validate() != nil || t.ParagraphStyle == nil && t.Text == nil {
		return errors.New("each target needs one exact full paragraph and a paragraph_style or text style")
	}
	if t.Substring != "" {
		if !paragraphTextOK(t.Substring, 10000) || t.ParagraphStyle != nil || !strings.Contains(t.Paragraph, t.Substring) {
			return errors.New("substring must occur in the paragraph and can only carry text style")
		}
	}
	return nil
}

func (in *DocsFormatInput) Validate() error {
	if !ValidFileID(in.DocumentID) || len(in.Targets) == 0 || len(in.Targets) > DocsFormatMaxTargets {
		return errors.New("document_id and 1-50 targets are required")
	}
	for i := range in.Targets {
		if err := in.Targets[i].Validate(); err != nil {
			return err
		}
	}
	return nil
}

func (in *DocsAddTableRowsInput) Validate() error {
	if !ValidFileID(in.DocumentID) || !paragraphTextOK(in.Table, 5000) {
		return errors.New("document_id and the first cell text of the table are required")
	}
	// Rows may be shorter than the table; the preview pads them with empty cells.
	if len(in.Values) == 0 || len(in.Values) > DocsTableRowsMax {
		return errors.New("add-table-rows needs 1-50 rows")
	}
	for _, row := range in.Values {
		if len(row) == 0 || len(row) > SheetsValueMaxColumns {
			return errors.New("each added row needs 1-50 cells")
		}
		for _, cell := range row {
			if len(cell) > 5000 || strings.ContainsAny(cell, "\r\n\x00") {
				return errors.New("table cells hold one line of at most 5,000 characters")
			}
		}
	}
	return nil
}

func (p *DocsPlan) Validate(action string) error {
	var input interface{ Validate() error }
	switch action {
	case "docs.insert":
		input = p.Insert
	case "docs.replace-all":
		input = p.ReplaceAll
	case "docs.format":
		input = p.Format
	case "docs.add-table-rows":
		input = p.AddTableRows
	default:
		return errors.New("unsupported Docs action")
	}
	if countSet(p.Insert, p.ReplaceAll, p.Format, p.AddTableRows) != 1 || input == nil || reflect.ValueOf(input).IsNil() {
		return errors.New("a plan carries exactly one input matching its action")
	}
	if p.DocumentID != "" && !ValidFileID(p.DocumentID) {
		return errors.New("invalid document ID")
	}
	return input.Validate()
}

func hexOrEmpty(s string) bool                   { return s == "" || hexColor.MatchString(s) }
func inOrEmpty(m map[string]bool, s string) bool { return s == "" || m[s] }
