// Sheets and Docs inputs are what the caller writes; the same structs are frozen inside plans.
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
	SheetsFormulasMax       = 25000
	SheetsValidateListMax   = 500
	DocsInsertMaxParagraphs = 200
	DocsInsertMaxBytes      = 100000
	DocsParagraphMaxBytes   = 50000
	DocsReplaceMaxFound     = 100
	DocsFormatMaxTargets    = 50
	DocsTableRowsMax        = 50
	DocsIndentMax           = 720
)

var (
	hexColor     = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
	fileID       = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
	fontName     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 .,&+'()/\-]{0,79}$`)
	sheetsHAlign = map[string]bool{"LEFT": true, "CENTER": true, "RIGHT": true}
	sheetsVAlign = map[string]bool{"TOP": true, "MIDDLE": true, "BOTTOM": true}
	sheetsWrap   = map[string]bool{"WRAP": true, "OVERFLOW": true, "CLIP": true}
	docsNamed    = map[string]bool{"NORMAL_TEXT": true, "TITLE": true, "SUBTITLE": true, "HEADING_1": true, "HEADING_2": true, "HEADING_3": true, "HEADING_4": true, "HEADING_5": true, "HEADING_6": true, "BULLET": true, "NUMBERED": true}
	docsAlign    = map[string]bool{"START": true, "CENTER": true, "END": true, "JUSTIFIED": true}
	docsPapers   = map[string]bool{"A4": true, "LETTER": true, "LEGAL": true}
)

func hexOrEmpty(s string) bool                   { return s == "" || hexColor.MatchString(s) }
func inOrEmpty(m map[string]bool, s string) bool { return s == "" || m[s] }
func ValidFileID(id string) bool                 { return fileID.MatchString(id) }
func validFont(family string) bool               { return family != "" && fontName.MatchString(family) }

func paragraphTextOK(text string, max int) bool {
	return strings.TrimSpace(text) != "" && len(text) <= max && !strings.ContainsAny(text, "\r\n\x00")
}

func validTabTitle(title string) error {
	if strings.TrimSpace(title) == "" || len(title) > 100 || strings.ContainsAny(title, "\r\n\x00") {
		return errors.New("tab titles are required, at most 100 characters, without line breaks")
	}
	return nil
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

// ValidateSheetsValues requires a rectangle within the row, column, cell and total limits.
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

func validateFormulas(formulas map[string]string) error {
	if len(formulas) > SheetsFormulasMax {
		return errors.New("too many formulas in one plan")
	}
	for _, formula := range formulas {
		if !strings.HasPrefix(formula, "=") || len(formula) < 2 || len(formula) > 2000 || strings.ContainsAny(formula, "\x00") {
			return errors.New("every formula starts with = and is 2-2,000 characters")
		}
	}
	return nil
}

// SheetsCellStyle is the allow-list of cell formatting; the Google field mask is built from its set fields.
type SheetsCellStyle struct {
	Bold            *bool  `json:"bold,omitempty"`
	Italic          *bool  `json:"italic,omitempty"`
	Underline       *bool  `json:"underline,omitempty"`
	Strikethrough   *bool  `json:"strikethrough,omitempty"`
	FontSize        int64  `json:"font_size,omitempty"`
	FontFamily      string `json:"font_family,omitempty"`
	TextColor       string `json:"text_color,omitempty"`
	BackgroundColor string `json:"background_color,omitempty"`
	HAlign          string `json:"h_align,omitempty"`
	VAlign          string `json:"v_align,omitempty"`
	Wrap            string `json:"wrap,omitempty"`
	NumberFormat    string `json:"number_format,omitempty"`
}

func (s *SheetsCellStyle) empty() bool {
	return s.Bold == nil && s.Italic == nil && s.Underline == nil && s.Strikethrough == nil && s.FontSize == 0 && s.FontFamily == "" && s.TextColor == "" && s.BackgroundColor == "" && s.HAlign == "" && s.VAlign == "" && s.Wrap == "" && s.NumberFormat == ""
}

func (s *SheetsCellStyle) Validate() error {
	if s == nil {
		return nil
	}
	if s.empty() {
		return errors.New("cells needs at least one format field")
	}
	if s.FontSize < 0 || s.FontSize > 400 || !hexOrEmpty(s.TextColor) || !hexOrEmpty(s.BackgroundColor) || !inOrEmpty(sheetsHAlign, s.HAlign) || !inOrEmpty(sheetsVAlign, s.VAlign) || !inOrEmpty(sheetsWrap, s.Wrap) || len(s.NumberFormat) > 255 || strings.ContainsAny(s.NumberFormat, "\r\n\x00") || s.FontFamily != "" && !validFont(s.FontFamily) {
		return errors.New("unsupported cell format; colors are #RRGGBB, font size 1-400, h_align LEFT|CENTER|RIGHT, v_align TOP|MIDDLE|BOTTOM, wrap WRAP|OVERFLOW|CLIP")
	}
	return nil
}

// ValidateConditional restricts a style to what a conditional format rule may carry.
func (s *SheetsCellStyle) ValidateConditional() error {
	if err := s.Validate(); err != nil {
		return err
	}
	if s != nil && (s.FontSize != 0 || s.FontFamily != "" || s.Underline != nil || s.HAlign != "" || s.VAlign != "" || s.Wrap != "" || s.NumberFormat != "") {
		return errors.New("conditional formats accept bold, italic, strikethrough, text_color and background_color only")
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

type SheetsAddTabInput struct {
	SpreadsheetID string `json:"spreadsheet_id"`
	Title         string `json:"title"`
	Rows          int64  `json:"rows,omitempty"`
	Columns       int64  `json:"columns,omitempty"`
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

// SheetsSetInput replaces one block; values are stored as typed text, formulas are stored only when listed.
// SheetsSetInput replaces one block. Values are typed text; only cells listed in numbers or formulas get another type.
type SheetsSetInput struct {
	SpreadsheetID string            `json:"spreadsheet_id"`
	Range         string            `json:"range"`
	Values        [][]string        `json:"values"`
	Numbers       []string          `json:"numbers,omitempty"`
	Formulas      map[string]string `json:"formulas,omitempty"`
}

func (in *SheetsSetInput) Validate() error {
	if !ValidFileID(in.SpreadsheetID) || in.Range == "" {
		return errors.New("spreadsheet_id and range are required")
	}
	if err := validateFormulas(in.Formulas); err != nil {
		return err
	}
	if len(in.Numbers) > SheetsValueMaxRows*SheetsValueMaxColumns {
		return errors.New("too many numbers in one plan")
	}
	for _, ref := range in.Numbers {
		if !strings.HasPrefix(ref, "$") && (ref == "" || strings.ContainsAny(ref, " \t")) {
			return errors.New("numbers are A1 cells such as E2 whose text parses as a number")
		}
	}
	return ValidateSheetsValues(in.Values, SheetsValueMaxRows, SheetsValueMaxColumns, SheetsCellMax, SheetsValuesMaxBytes)
}

type SheetsAppendInput struct {
	SpreadsheetID string     `json:"spreadsheet_id"`
	Range         string     `json:"range"`
	Values        [][]string `json:"values"`
}

func (in *SheetsAppendInput) Validate() error {
	if !ValidFileID(in.SpreadsheetID) || in.Range == "" {
		return errors.New("spreadsheet_id and the table range are required")
	}
	return ValidateSheetsValues(in.Values, SheetsValueMaxRows, SheetsValueMaxColumns, SheetsCellMax, SheetsValuesMaxBytes)
}

type SheetsFormatInput struct {
	SpreadsheetID string           `json:"spreadsheet_id"`
	Range         string           `json:"range"`
	Cells         *SheetsCellStyle `json:"cells,omitempty"`
	ColumnWidth   int64            `json:"column_width,omitempty"`
	RowHeight     int64            `json:"row_height,omitempty"`
	Merge         *bool            `json:"merge,omitempty"`
	FreezeRows    *int64           `json:"freeze_rows,omitempty"`
	FreezeColumns *int64           `json:"freeze_columns,omitempty"`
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
	if in.ColumnWidth < 0 || in.ColumnWidth > 1024 || in.RowHeight < 0 || in.RowHeight > 400 {
		return errors.New("column_width is 1-1024 pixels and row_height is 1-400 pixels")
	}
	if in.ColumnWidth == 0 && in.RowHeight == 0 && in.Cells == nil && in.FreezeRows == nil && in.FreezeColumns == nil && (in.Merge == nil || !*in.Merge) {
		return errors.New("format needs cells, column_width, row_height, merge, freeze_rows or freeze_columns")
	}
	return nil
}

// SheetsValidateInput adds a dropdown (list or list_range) to a block.
type SheetsValidateInput struct {
	SpreadsheetID string   `json:"spreadsheet_id"`
	Range         string   `json:"range"`
	List          []string `json:"list,omitempty"`
	ListRange     string   `json:"list_range,omitempty"`
	Message       string   `json:"message,omitempty"`
	Strict        bool     `json:"strict,omitempty"`
}

func (in *SheetsValidateInput) Validate() error {
	if !ValidFileID(in.SpreadsheetID) || in.Range == "" {
		return errors.New("spreadsheet_id and range are required")
	}
	if (len(in.List) == 0) == (in.ListRange == "") || len(in.List) > SheetsValidateListMax || len(in.Message) > 250 || strings.ContainsAny(in.Message, "\x00") {
		return errors.New("validate needs exactly one of list (1-500 items) or list_range; message up to 250 characters")
	}
	for _, item := range in.List {
		if item == "" || len(item) > 500 || strings.ContainsAny(item, "\x00") {
			return errors.New("each list item is 1-500 characters")
		}
	}
	return nil
}

// SheetsCondition is exactly one simple condition for a conditional format.
type SheetsCondition struct {
	TextEquals    string   `json:"text_equals,omitempty"`
	TextContains  string   `json:"text_contains,omitempty"`
	NumberGreater *float64 `json:"number_greater,omitempty"`
	NumberLess    *float64 `json:"number_less,omitempty"`
	NumberEquals  *float64 `json:"number_equals,omitempty"`
}

func (c *SheetsCondition) Validate() error {
	set := 0
	for _, value := range []string{c.TextEquals, c.TextContains} {
		if value != "" {
			set++
		}
	}
	for _, value := range []*float64{c.NumberGreater, c.NumberLess, c.NumberEquals} {
		if value != nil {
			set++
		}
	}
	if set != 1 || len(c.TextEquals)+len(c.TextContains) > 500 || strings.ContainsAny(c.TextEquals+c.TextContains, "\x00") {
		return errors.New("when needs exactly one of text_equals, text_contains, number_greater, number_less or number_equals")
	}
	return nil
}

type SheetsConditionalInput struct {
	SpreadsheetID string           `json:"spreadsheet_id"`
	Range         string           `json:"range"`
	When          SheetsCondition  `json:"when"`
	Cells         *SheetsCellStyle `json:"cells,omitempty"`
}

func (in *SheetsConditionalInput) Validate() error {
	if !ValidFileID(in.SpreadsheetID) || in.Range == "" {
		return errors.New("spreadsheet_id and range are required")
	}
	if in.Cells == nil || in.Cells.empty() {
		return errors.New("conditional-format needs cells with at least one style")
	}
	if err := in.When.Validate(); err != nil {
		return err
	}
	return in.Cells.ValidateConditional()
}

type SheetsPlan struct {
	SpreadsheetID string                  `json:"spreadsheet_id,omitempty"`
	FileTitle     string                  `json:"file_title,omitempty"`
	Before        json.RawMessage         `json:"before,omitempty"`
	Create        *SheetsCreateInput      `json:"create,omitempty"`
	AddTab        *SheetsAddTabInput      `json:"add_tab,omitempty"`
	Set           *SheetsSetInput         `json:"set,omitempty"`
	Append        *SheetsAppendInput      `json:"append,omitempty"`
	Format        *SheetsFormatInput      `json:"format,omitempty"`
	Validation    *SheetsValidateInput    `json:"validation,omitempty"`
	Conditional   *SheetsConditionalInput `json:"conditional,omitempty"`
}

func (p *SheetsPlan) Validate(action string) error {
	inputs := map[string]interface{ Validate() error }{
		"sheets.create": p.Create, "sheets.add-tab": p.AddTab, "sheets.set": p.Set, "sheets.append": p.Append,
		"sheets.format": p.Format, "sheets.validate": p.Validation, "sheets.conditional-format": p.Conditional,
	}
	input, ok := inputs[action]
	if !ok || input == nil || reflect.ValueOf(input).IsNil() {
		return errors.New("unsupported Sheets action or missing input")
	}
	if countSet(p.Create, p.AddTab, p.Set, p.Append, p.Format, p.Validation, p.Conditional) != 1 {
		return errors.New("a plan carries exactly one input matching its action")
	}
	if p.SpreadsheetID != sheetsInputID(input) || p.SpreadsheetID != "" && !ValidFileID(p.SpreadsheetID) {
		return errors.New("plan spreadsheet ID does not match its input")
	}
	return input.Validate()
}

func sheetsInputID(input any) string {
	switch v := input.(type) {
	case *SheetsAddTabInput:
		return v.SpreadsheetID
	case *SheetsSetInput:
		return v.SpreadsheetID
	case *SheetsAppendInput:
		return v.SpreadsheetID
	case *SheetsFormatInput:
		return v.SpreadsheetID
	case *SheetsValidateInput:
		return v.SpreadsheetID
	case *SheetsConditionalInput:
		return v.SpreadsheetID
	}
	return ""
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

// DocsTextStyle is the allow-list of text formatting.
type DocsTextStyle struct {
	Bold            *bool  `json:"bold,omitempty"`
	Italic          *bool  `json:"italic,omitempty"`
	Underline       *bool  `json:"underline,omitempty"`
	Strikethrough   *bool  `json:"strikethrough,omitempty"`
	SmallCaps       *bool  `json:"small_caps,omitempty"`
	FontSize        int64  `json:"font_size,omitempty"`
	TextColor       string `json:"text_color,omitempty"`
	BackgroundColor string `json:"background_color,omitempty"`
	FontFamily      string `json:"font_family,omitempty"`
}

func (s *DocsTextStyle) Validate() error {
	if s == nil {
		return nil
	}
	if s.Bold == nil && s.Italic == nil && s.Underline == nil && s.Strikethrough == nil && s.SmallCaps == nil && s.FontSize == 0 && s.TextColor == "" && s.BackgroundColor == "" && s.FontFamily == "" {
		return errors.New("text needs at least one style field")
	}
	if s.FontSize < 0 || s.FontSize > 400 || !hexOrEmpty(s.TextColor) || !hexOrEmpty(s.BackgroundColor) || s.FontFamily != "" && !validFont(s.FontFamily) {
		return errors.New("unsupported text style; colors are #RRGGBB, font size 1-400, font family is a Google font name")
	}
	return nil
}

// DocsParagraphStyle is the allow-list of paragraph formatting. Named styles BULLET and NUMBERED create lists.
type DocsParagraphStyle struct {
	NamedStyle      string  `json:"named_style,omitempty"`
	Alignment       string  `json:"alignment,omitempty"`
	LineSpacing     int64   `json:"line_spacing,omitempty"`
	SpaceAbove      float64 `json:"space_above,omitempty"`
	SpaceBelow      float64 `json:"space_below,omitempty"`
	IndentStart     float64 `json:"indent_start,omitempty"`
	IndentFirstLine float64 `json:"indent_first_line,omitempty"`
	BorderBottom    string  `json:"border_bottom,omitempty"`
	PageBreakBefore *bool   `json:"page_break_before,omitempty"`
}

func (s *DocsParagraphStyle) Validate() error {
	if s == nil {
		return nil
	}
	if s.NamedStyle == "" && s.Alignment == "" && s.LineSpacing == 0 && s.SpaceAbove == 0 && s.SpaceBelow == 0 && s.IndentStart == 0 && s.IndentFirstLine == 0 && s.BorderBottom == "" && s.PageBreakBefore == nil {
		return errors.New("paragraph_style needs at least one field")
	}
	if s.NamedStyle != "" && !docsNamed[s.NamedStyle] || !inOrEmpty(docsAlign, s.Alignment) || s.LineSpacing != 0 && (s.LineSpacing < 50 || s.LineSpacing > 300) || s.SpaceAbove < 0 || s.SpaceAbove > 100 || s.SpaceBelow < 0 || s.SpaceBelow > 100 || s.IndentStart < 0 || s.IndentStart > DocsIndentMax || s.IndentFirstLine < -DocsIndentMax || s.IndentFirstLine > DocsIndentMax || !hexOrEmpty(s.BorderBottom) {
		return errors.New("unsupported paragraph style; alignment START|CENTER|END|JUSTIFIED, line_spacing 50-300, space 0-100 pt, indent_start 0-720 pt, indent_first_line -720-720 pt, border_bottom #RRGGBB")
	}
	return nil
}

type DocsParagraph struct {
	Style     string              `json:"style,omitempty"`
	Text      string              `json:"text"`
	Format    *DocsTextStyle      `json:"format,omitempty"`
	Paragraph *DocsParagraphStyle `json:"paragraph,omitempty"`
}

type DocsInsertInput struct {
	DocumentID string          `json:"document_id"`
	At         DocsAnchor      `json:"at"`
	Paragraphs []DocsParagraph `json:"paragraphs"`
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
		if !docsNamed[p.Style] || p.Text != "" && !paragraphTextOK(p.Text, DocsParagraphMaxBytes) || p.Format.Validate() != nil || p.Paragraph.Validate() != nil {
			return errors.New("each paragraph needs text on one line (an empty paragraph is a spacer) and a style from the fixed list; text and paragraph styles are optional")
		}
		if p.Paragraph != nil && p.Paragraph.NamedStyle != "" {
			return errors.New("inside insert use style for the named style; paragraph carries alignment, spacing, indent and border only")
		}
		total += len(p.Text)
	}
	if total > DocsInsertMaxBytes {
		return errors.New("insert exceeds 100,000 characters")
	}
	return nil
}

type DocsReplaceAllInput struct {
	DocumentID string `json:"document_id"`
	Find       string `json:"find"`
	Replace    string `json:"replace"`
	MatchCase  bool   `json:"match_case"`
}

func (in *DocsReplaceAllInput) Validate() error {
	if !ValidFileID(in.DocumentID) || len(in.Find) < 2 || len(in.Find) > 1000 || len(in.Replace) > 10000 || in.Find == in.Replace || strings.ContainsAny(in.Find+in.Replace, "\r\n\x00") {
		return errors.New("replace-all needs find (2-1000 characters) different from replace (up to 10,000), both on one line")
	}
	return nil
}

type DocsFormatTarget struct {
	Paragraph      string              `json:"paragraph"`
	Substring      string              `json:"substring,omitempty"`
	ParagraphStyle *DocsParagraphStyle `json:"paragraph_style,omitempty"`
	Text           *DocsTextStyle      `json:"text,omitempty"`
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

type DocsFormatInput struct {
	DocumentID string             `json:"document_id"`
	Targets    []DocsFormatTarget `json:"targets"`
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

type DocsAddTableRowsInput struct {
	DocumentID string     `json:"document_id"`
	Table      string     `json:"table"`
	Values     [][]string `json:"values"`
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

type DocsMargins struct {
	Top    *float64 `json:"top,omitempty"`
	Bottom *float64 `json:"bottom,omitempty"`
	Left   *float64 `json:"left,omitempty"`
	Right  *float64 `json:"right,omitempty"`
}

// DocsLayoutInput sets page paper, margins and the document's default font.
type DocsLayoutInput struct {
	DocumentID         string       `json:"document_id"`
	Paper              string       `json:"paper,omitempty"`
	Landscape          bool         `json:"landscape,omitempty"`
	Margins            *DocsMargins `json:"margins,omitempty"`
	DefaultFont        string       `json:"default_font,omitempty"`
	DefaultFontSize    int64        `json:"default_font_size,omitempty"`
	DefaultLineSpacing int64        `json:"default_line_spacing,omitempty"`
}

func (in *DocsLayoutInput) Validate() error {
	if !ValidFileID(in.DocumentID) {
		return errors.New("document_id is required")
	}
	if in.Paper == "" && in.Margins == nil && in.DefaultFont == "" && in.DefaultFontSize == 0 && in.DefaultLineSpacing == 0 {
		return errors.New("layout needs paper, margins, default_font, default_font_size or default_line_spacing")
	}
	if in.Paper != "" && !docsPapers[in.Paper] || in.Landscape && in.Paper == "" || in.DefaultFont != "" && !validFont(in.DefaultFont) || in.DefaultFontSize < 0 || in.DefaultFontSize > 400 || in.DefaultLineSpacing != 0 && (in.DefaultLineSpacing < 50 || in.DefaultLineSpacing > 300) {
		return errors.New("layout: paper A4|LETTER|LEGAL, default_font is a Google font name, default_font_size 1-400, default_line_spacing 50-300")
	}
	if in.Margins != nil {
		for _, cm := range []*float64{in.Margins.Top, in.Margins.Bottom, in.Margins.Left, in.Margins.Right} {
			if cm != nil && (*cm < 0 || *cm > 10) {
				return errors.New("margins are 0-10 centimetres")
			}
		}
	}
	return nil
}

type DocsCreateInput struct {
	Title string `json:"title"`
}

func (in *DocsCreateInput) Validate() error {
	if strings.TrimSpace(in.Title) == "" || len(in.Title) > 200 || strings.ContainsAny(in.Title, "\r\n\x00") {
		return errors.New("title is required, at most 200 characters, on one line")
	}
	return nil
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
	Layout       *DocsLayoutInput       `json:"layout,omitempty"`
	Create       *DocsCreateInput       `json:"create,omitempty"`
}

func (p *DocsPlan) Validate(action string) error {
	inputs := map[string]interface{ Validate() error }{
		"docs.insert": p.Insert, "docs.replace-all": p.ReplaceAll, "docs.format": p.Format,
		"docs.add-table-rows": p.AddTableRows, "docs.layout": p.Layout, "docs.create": p.Create,
	}
	input, ok := inputs[action]
	if !ok || input == nil || reflect.ValueOf(input).IsNil() {
		return errors.New("unsupported Docs action or missing input")
	}
	if countSet(p.Insert, p.ReplaceAll, p.Format, p.AddTableRows, p.Layout, p.Create) != 1 {
		return errors.New("a plan carries exactly one input matching its action")
	}
	if p.DocumentID != docsInputID(input) || p.DocumentID != "" && !ValidFileID(p.DocumentID) {
		return errors.New("plan document ID does not match its input")
	}
	return input.Validate()
}

func docsInputID(input any) string {
	switch v := input.(type) {
	case *DocsInsertInput:
		return v.DocumentID
	case *DocsReplaceAllInput:
		return v.DocumentID
	case *DocsFormatInput:
		return v.DocumentID
	case *DocsAddTableRowsInput:
		return v.DocumentID
	case *DocsLayoutInput:
		return v.DocumentID
	}
	return ""
}
