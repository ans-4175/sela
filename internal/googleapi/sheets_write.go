package googleapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/plans"
	googleerrors "google.golang.org/api/googleapi"
	"google.golang.org/api/sheets/v4"
)

func refuse(reason string) error {
	return &plans.NothingWritten{Stage: "precheck_refused", Reason: reason}
}
func unverified(detail string) error { return &plans.WrittenUnverified{Detail: detail} }

// writeFailure separates a Google rejection (nothing happened) from a transport failure (unknown).
func writeFailure(stage string, err error) error {
	var rejected *googleerrors.Error
	if errors.As(err, &rejected) {
		return &plans.NothingWritten{Stage: "write_rejected", Reason: fmt.Sprintf("%s was rejected by Google (HTTP %d)", stage, rejected.Code)}
	}
	return unverified(stage + " call failed")
}

func rawValues(values [][]string) [][]interface{} {
	out := make([][]interface{}, len(values))
	for i, row := range values {
		line := make([]interface{}, len(row))
		for j, cell := range row {
			line[j] = cell
		}
		out[i] = line
	}
	return out
}

func sameValues(want, got [][]string) bool {
	if len(want) != len(got) {
		return false
	}
	for i := range want {
		if len(want[i]) != len(got[i]) {
			return false
		}
		for j := range want[i] {
			if want[i][j] != got[i][j] {
				return false
			}
		}
	}
	return true
}

// compactEqual compares JSON structurally; the plan store re-indents payloads on disk.
func compactEqual(a, b []byte) bool {
	var ca, cb bytes.Buffer
	if json.Compact(&ca, a) != nil || json.Compact(&cb, b) != nil {
		return false
	}
	return bytes.Equal(ca.Bytes(), cb.Bytes())
}

func sameJSON(current any, before json.RawMessage) (bool, error) {
	raw, err := json.Marshal(current)
	return err == nil && compactEqual(raw, before), err
}

func tabsSnapshot(info SheetsInfo) []map[string]any {
	out := []map[string]any{}
	for _, tab := range info.Tabs {
		out = append(out, map[string]any{"sheet_id": tab.ID, "title": tab.Title})
	}
	return out
}

func (c *Clients) sheetTab(ctx context.Context, id, title string) (SheetsInfo, *SheetTab, error) {
	info, err := c.SheetsMetadata(ctx, id)
	if err != nil {
		return info, nil, err
	}
	for i := range info.Tabs {
		if info.Tabs[i].Title == title {
			return info, &info.Tabs[i], nil
		}
	}
	titles := []string{}
	for _, tab := range info.Tabs {
		titles = append(titles, tab.Title)
	}
	return info, nil, fmt.Errorf("tab %q not found; tabs are %s", title, strings.Join(titles, ", "))
}

// Preview functions freeze the caller's input together with what the file looks like now.

func (c *Clients) SheetsPreviewCreate(ctx context.Context, in *actions.SheetsCreateInput) (actions.SheetsPlan, map[string]any, error) {
	if err := in.Validate(); err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	return actions.SheetsPlan{Create: in}, map[string]any{"new_spreadsheet": in.Title, "tabs": in.Tabs, "initial_block": blockShape(in.Initial)}, nil
}

func blockShape(block *actions.SheetsBlock) map[string]any {
	if block == nil {
		return nil
	}
	return map[string]any{"tab": block.Tab, "rows": len(block.Values), "columns": len(block.Values[0])}
}

func (c *Clients) SheetsPreviewAddTab(ctx context.Context, in *actions.SheetsAddTabInput) (actions.SheetsPlan, map[string]any, error) {
	if err := in.Validate(); err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	info, _, err := c.sheetTab(ctx, in.SpreadsheetID, in.Title)
	if err == nil {
		return actions.SheetsPlan{}, nil, fmt.Errorf("tab %q already exists; nothing planned", in.Title)
	}
	if !strings.Contains(err.Error(), "not found; tabs are") {
		return actions.SheetsPlan{}, nil, err
	}
	if in.Rows == 0 {
		in.Rows = 1000
	}
	if in.Columns == 0 {
		in.Columns = 26
	}
	if in.Rows*in.Columns > 10000000 {
		return actions.SheetsPlan{}, nil, errors.New("rows times columns exceeds ten million cells")
	}
	before, _ := json.Marshal(tabsSnapshot(info))
	plan := actions.SheetsPlan{SpreadsheetID: in.SpreadsheetID, FileTitle: info.Title, Before: before, AddTab: in}
	return plan, map[string]any{"spreadsheet_id": in.SpreadsheetID, "title": info.Title, "new_tab": in.Title, "rows": in.Rows, "columns": in.Columns, "existing_tabs": info.Tabs}, nil
}

func (c *Clients) SheetsPreviewSet(ctx context.Context, in *actions.SheetsSetInput) (actions.SheetsPlan, map[string]any, error) {
	if err := in.Validate(); err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	block, err := parseSheetBlock(in.Range, actions.SheetsValueMaxRows)
	if err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	if int64(len(in.Values)) != block.Rows || int64(len(in.Values[0])) != block.Cols {
		return actions.SheetsPlan{}, nil, fmt.Errorf("values are %dx%d but the block is %dx%d; they must match", len(in.Values), len(in.Values[0]), block.Rows, block.Cols)
	}
	in.Range = block.quoted()
	info, tab, err := c.sheetTab(ctx, in.SpreadsheetID, block.Tab)
	if err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	formulas, err := formulaCells(in, block)
	if err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	if _, err = numberCells(in, block); err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	if block.Row0+block.Rows > tab.Rows || block.Col0+block.Cols > tab.Columns {
		return actions.SheetsPlan{}, nil, errors.New("the block lies outside the tab's grid; nothing planned")
	}
	current, err := c.SheetsValues(ctx, in.SpreadsheetID, in.Range, actions.SheetsValueMaxRows)
	if err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	replaced := 0
	for _, row := range current.Rows {
		for _, cell := range row {
			if cell != "" {
				replaced++
			}
		}
	}
	before, _ := json.Marshal(current)
	plan := actions.SheetsPlan{SpreadsheetID: in.SpreadsheetID, FileTitle: info.Title, Before: before, Set: in}
	return plan, map[string]any{"spreadsheet_id": in.SpreadsheetID, "title": info.Title, "range": in.Range, "rows": block.Rows, "columns": block.Cols, "non_empty_cells_replaced": replaced, "formulas": len(formulas), "numbers": len(in.Numbers), "before": current.Rows, "after": in.Values}, nil
}

func (c *Clients) SheetsPreviewAppend(ctx context.Context, in *actions.SheetsAppendInput) (actions.SheetsPlan, map[string]any, error) {
	if err := in.Validate(); err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	cols, err := parseSheetColumns(in.Range)
	if err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	info, tab, err := c.sheetTab(ctx, in.SpreadsheetID, cols.Tab)
	if err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	if cols.Col0+cols.Cols > tab.Columns {
		return actions.SheetsPlan{}, nil, errors.New("the columns lie outside the tab's grid; nothing planned")
	}
	window := sheetBlockRange{Tab: cols.Tab, Col0: cols.Col0, Cols: cols.Cols, Rows: min(tab.Rows, SheetsMaxRows)}
	current, err := c.SheetsValues(ctx, in.SpreadsheetID, window.quoted(), SheetsMaxRows)
	if err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	tail := [][]string{}
	used := 0
	for i, row := range current.Rows {
		for _, cell := range row {
			if cell != "" {
				used = i + 1
				break
			}
		}
	}
	for i := max(0, used-5); i < used; i++ {
		tail = append(tail, current.Rows[i])
	}
	in.Range = "'" + strings.ReplaceAll(cols.Tab, "'", "''") + "'!" + columnLetters(cols.Col0+1) + ":" + columnLetters(cols.Col0+cols.Cols)
	type appendBefore struct {
		Window         string     `json:"window"`
		Rows           [][]string `json:"rows"`
		WindowComplete bool       `json:"window_complete"`
	}
	before, _ := json.Marshal(appendBefore{Window: current.Range, Rows: current.Rows, WindowComplete: current.RowsReturned < int(window.Rows)})
	plan := actions.SheetsPlan{SpreadsheetID: in.SpreadsheetID, FileTitle: info.Title, Before: before, Append: in}
	return plan, map[string]any{"spreadsheet_id": in.SpreadsheetID, "title": info.Title, "table_columns": in.Range, "rows_appended": len(in.Values), "used_rows_in_window": used, "window_complete": current.RowsReturned < int(window.Rows), "last_rows": tail, "after": in.Values}, nil
}

type sheetsFormatCell struct {
	Bold            bool   `json:"bold,omitempty"`
	Italic          bool   `json:"italic,omitempty"`
	Underline       bool   `json:"underline,omitempty"`
	Strike          bool   `json:"strike,omitempty"`
	FontSize        int64  `json:"font_size,omitempty"`
	TextColor       string `json:"text_color,omitempty"`
	BackgroundColor string `json:"background,omitempty"`
	HAlign          string `json:"h_align,omitempty"`
	VAlign          string `json:"v_align,omitempty"`
	Wrap            string `json:"wrap,omitempty"`
	NumberPattern   string `json:"number_pattern,omitempty"`
	FontFamily      string `json:"font_family,omitempty"`
}

type sheetsFormatSnapshot struct {
	Frozen  [2]int64             `json:"frozen"`
	Widths  []int64              `json:"widths"`
	Heights []int64              `json:"heights"`
	Merges  [][4]int64           `json:"merges"`
	Cells   [][]sheetsFormatCell `json:"cells"`
}

const sheetsFormatFields = "sheets(properties(sheetId,title,gridProperties(frozenRowCount,frozenColumnCount)),merges(startRowIndex,endRowIndex,startColumnIndex,endColumnIndex),data(startRow,startColumn,rowMetadata(pixelSize),rowData(values(effectiveFormat(textFormat(bold,italic,underline,strikethrough,fontSize,fontFamily,foregroundColor(red,green,blue),foregroundColorStyle(rgbColor(red,green,blue))),backgroundColor(red,green,blue),backgroundColorStyle(rgbColor(red,green,blue)),numberFormat(pattern),horizontalAlignment,verticalAlignment,wrapStrategy))),columnMetadata(pixelSize)))"

func hexColor(r, g, b float64) string {
	return fmt.Sprintf("#%02X%02X%02X", int(r*255+0.5), int(g*255+0.5), int(b*255+0.5))
}

func colorHex(c *sheets.Color, style *sheets.ColorStyle) string {
	if style != nil && style.RgbColor != nil {
		c = style.RgbColor
	}
	if c == nil {
		return ""
	}
	return hexColor(c.Red, c.Green, c.Blue)
}

func formatCell(cell *sheets.CellData) sheetsFormatCell {
	var out sheetsFormatCell
	if cell == nil || cell.EffectiveFormat == nil {
		return out
	}
	f := cell.EffectiveFormat
	if f.TextFormat != nil {
		out.Bold, out.Italic, out.Underline, out.Strike, out.FontSize, out.FontFamily = f.TextFormat.Bold, f.TextFormat.Italic, f.TextFormat.Underline, f.TextFormat.Strikethrough, f.TextFormat.FontSize, f.TextFormat.FontFamily
		out.TextColor = colorHex(f.TextFormat.ForegroundColor, f.TextFormat.ForegroundColorStyle)
	}
	out.BackgroundColor = colorHex(f.BackgroundColor, f.BackgroundColorStyle)
	out.HAlign, out.VAlign, out.Wrap = f.HorizontalAlignment, f.VerticalAlignment, f.WrapStrategy
	if f.NumberFormat != nil {
		out.NumberPattern = f.NumberFormat.Pattern
	}
	return out
}

// sheetsFormatSnapshot reads the current formatting of one block and the tab's frozen rows and column widths.
func (c *Clients) sheetsFormatSnapshot(ctx context.Context, id string, block sheetBlockRange) (sheetsFormatSnapshot, *sheets.Sheet, error) {
	var snap sheetsFormatSnapshot
	file, err := c.sheets.Spreadsheets.Get(id).Ranges(block.quoted()).Fields(sheetsFormatFields).Context(ctx).Do()
	if err != nil {
		if errors.Is(err, errResponseTooLarge) {
			return snap, nil, errors.New("format block response exceeds the 2 MiB limit; read a smaller block")
		}
		return snap, nil, safe(err)
	}
	var sheet *sheets.Sheet
	for _, candidate := range file.Sheets {
		if candidate.Properties != nil && candidate.Properties.Title == block.Tab {
			sheet = candidate
		}
	}
	if sheet == nil {
		return snap, nil, fmt.Errorf("tab %q not found", block.Tab)
	}
	if sheet.Properties.GridProperties != nil {
		snap.Frozen = [2]int64{sheet.Properties.GridProperties.FrozenRowCount, sheet.Properties.GridProperties.FrozenColumnCount}
	}
	snap.Widths, snap.Heights, snap.Cells = make([]int64, block.Cols), make([]int64, block.Rows), make([][]sheetsFormatCell, block.Rows)
	for _, merge := range sheet.Merges {
		if merge.EndRowIndex > block.Row0 && merge.StartRowIndex < block.Row0+block.Rows && merge.EndColumnIndex > block.Col0 && merge.StartColumnIndex < block.Col0+block.Cols {
			snap.Merges = append(snap.Merges, [4]int64{merge.StartRowIndex, merge.EndRowIndex, merge.StartColumnIndex, merge.EndColumnIndex})
		}
	}
	for i := range snap.Cells {
		snap.Cells[i] = make([]sheetsFormatCell, block.Cols)
	}
	if len(sheet.Data) > 0 {
		data := sheet.Data[0]
		// With an explicit range the returned row and column metadata lines up with the block.
		for i, row := range data.RowMetadata {
			if int64(i) < block.Rows {
				snap.Heights[i] = row.PixelSize
			}
		}
		for i, column := range data.ColumnMetadata {
			if int64(i) < block.Cols {
				snap.Widths[i] = column.PixelSize
			}
		}
		for r, row := range data.RowData {
			if int64(r) >= block.Rows {
				break
			}
			for cidx, cell := range row.Values {
				if int64(cidx) >= block.Cols {
					break
				}
				snap.Cells[r][cidx] = formatCell(cell)
			}
		}
	}
	return snap, sheet, nil
}

func numberType(pattern string) string {
	switch {
	case strings.Contains(pattern, "%"):
		return "PERCENT"
	case pattern == "@":
		return "TEXT"
	case regexp.MustCompile(`[$€£¥]|\[\$`).MatchString(pattern) || regexp.MustCompile(`(?i)\brp\b`).MatchString(pattern):
		return "CURRENCY"
	case regexp.MustCompile(`(?i)(yyyy|mmmm|dddd|mmm|ddd)`).MatchString(pattern):
		return "DATE"
	case regexp.MustCompile(`[hHsS]`).MatchString(pattern) && strings.Contains(pattern, ":"):
		return "TIME"
	}
	return "NUMBER"
}

func parseHex(s string) (*sheets.Color, error) {
	var r, g, b int
	if n, err := fmt.Sscanf(strings.ToUpper(s), "#%02X%02X%02X", &r, &g, &b); err != nil || n != 3 {
		return nil, errors.New("invalid color")
	}
	return &sheets.Color{Red: float64(r) / 255, Green: float64(g) / 255, Blue: float64(b) / 255}, nil
}

// cellFormat builds the Google cell format from the allow-listed fields and the matching field mask.
func cellFormat(style *actions.SheetsCellStyle) (*sheets.CellFormat, string, error) {
	format := &sheets.CellFormat{}
	if style == nil {
		return format, "", nil
	}
	if style == nil {
		return format, "", nil
	}
	text := &sheets.TextFormat{}
	var fields []string
	flag := func(set *bool, name string) {
		if set != nil {
			fields = append(fields, "userEnteredFormat.textFormat."+name)
		}
	}
	flag(style.Bold, "bold")
	flag(style.Italic, "italic")
	flag(style.Underline, "underline")
	flag(style.Strikethrough, "strikethrough")
	text.Bold, text.Italic, text.Underline, text.Strikethrough = style.Bold != nil && *style.Bold, style.Italic != nil && *style.Italic, style.Underline != nil && *style.Underline, style.Strikethrough != nil && *style.Strikethrough
	if style.FontSize != 0 {
		text.FontSize, fields = style.FontSize, append(fields, "userEnteredFormat.textFormat.fontSize")
	}
	if style.FontFamily != "" {
		text.FontFamily, fields = style.FontFamily, append(fields, "userEnteredFormat.textFormat.fontFamily")
	}
	if style.FontFamily != "" {
		text.FontFamily, fields = style.FontFamily, append(fields, "userEnteredFormat.textFormat.fontFamily")
	}
	if style.TextColor != "" {
		color, err := parseHex(style.TextColor)
		if err != nil {
			return nil, "", err
		}
		text.ForegroundColorStyle, fields = &sheets.ColorStyle{RgbColor: color}, append(fields, "userEnteredFormat.textFormat.foregroundColorStyle.rgbColor")
	}
	if style.BackgroundColor != "" {
		color, err := parseHex(style.BackgroundColor)
		if err != nil {
			return nil, "", err
		}
		format.BackgroundColorStyle, fields = &sheets.ColorStyle{RgbColor: color}, append(fields, "userEnteredFormat.backgroundColorStyle.rgbColor")
	}
	if style.HAlign != "" {
		format.HorizontalAlignment, fields = style.HAlign, append(fields, "userEnteredFormat.horizontalAlignment")
	}
	if style.VAlign != "" {
		format.VerticalAlignment, fields = style.VAlign, append(fields, "userEnteredFormat.verticalAlignment")
	}
	if style.Wrap != "" {
		format.WrapStrategy, fields = style.Wrap, append(fields, "userEnteredFormat.wrapStrategy")
	}
	if style.NumberFormat != "" {
		format.NumberFormat, fields = &sheets.NumberFormat{Type: numberType(style.NumberFormat), Pattern: style.NumberFormat}, append(fields, "userEnteredFormat.numberFormat")
	}
	if style.FontFamily != "" || style.Bold != nil || style.Italic != nil || style.Underline != nil || style.Strikethrough != nil || style.FontSize != 0 || style.TextColor != "" {
		format.TextFormat = text
	}
	return format, strings.Join(fields, ","), nil
}

func (c *Clients) SheetsPreviewFormat(ctx context.Context, in *actions.SheetsFormatInput) (actions.SheetsPlan, map[string]any, error) {
	if err := in.Validate(); err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	block, err := parseSheetBlock(in.Range, actions.SheetsFormatMaxRows)
	if err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	if block.Cols > actions.SheetsFormatMaxColumns {
		return actions.SheetsPlan{}, nil, errors.New("a format block is at most 100 rows and 20 columns")
	}
	in.Range = block.quoted()
	info, tab, err := c.sheetTab(ctx, in.SpreadsheetID, block.Tab)
	if err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	if block.Row0+block.Rows > tab.Rows || block.Col0+block.Cols > tab.Columns {
		return actions.SheetsPlan{}, nil, errors.New("the block lies outside the tab's grid; nothing planned")
	}
	if in.Merge != nil && *in.Merge && block.Rows != 1 && block.Cols != 1 {
		return actions.SheetsPlan{}, nil, errors.New("merge needs one row or one column of at least two cells")
	}
	snapshot, sheet, err := c.sheetsFormatSnapshot(ctx, in.SpreadsheetID, block)
	if err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	if _, _, err = cellFormat(in.Cells); err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	if len(sheet.Merges) > 500 {
		return actions.SheetsPlan{}, nil, errors.New("the tab has too many merged ranges to check")
	}
	before, _ := json.Marshal(snapshot)
	plan := actions.SheetsPlan{SpreadsheetID: in.SpreadsheetID, FileTitle: info.Title, Before: before, Format: in}
	return plan, map[string]any{"spreadsheet_id": in.SpreadsheetID, "title": info.Title, "range": in.Range, "block": []int64{block.Rows, block.Cols}, "cells": in.Cells, "column_width": in.ColumnWidth, "row_height": in.RowHeight, "merge": in.Merge != nil && *in.Merge, "freeze_rows": in.FreezeRows, "freeze_columns": in.FreezeColumns, "before": snapshot}, nil
}

func formatHolds(cell sheetsFormatCell, style *actions.SheetsCellStyle) bool {
	if style == nil {
		return true
	}
	if style.Bold != nil && cell.Bold != *style.Bold || style.Italic != nil && cell.Italic != *style.Italic || style.Underline != nil && cell.Underline != *style.Underline || style.Strikethrough != nil && cell.Strike != *style.Strikethrough {
		return false
	}
	if style.FontSize != 0 && cell.FontSize != style.FontSize || style.TextColor != "" && !strings.EqualFold(cell.TextColor, style.TextColor) || style.BackgroundColor != "" && !strings.EqualFold(cell.BackgroundColor, style.BackgroundColor) {
		return false
	}
	return (style.FontFamily == "" || cell.FontFamily == style.FontFamily) && (style.HAlign == "" || cell.HAlign == style.HAlign) && (style.VAlign == "" || cell.VAlign == style.VAlign) && (style.Wrap == "" || cell.Wrap == style.Wrap) && (style.NumberFormat == "" || cell.NumberPattern == style.NumberFormat)
}

// SheetsPerform runs one approved Sheets plan: precheck, one write, read-back.
func (c *Clients) SheetsPerform(ctx context.Context, p plans.Plan) (json.RawMessage, error) {
	var plan actions.SheetsPlan
	if json.Unmarshal(p.Scope.Payload, &plan) != nil || plan.Validate(p.Scope.Action) != nil {
		return nil, errors.New("invalid Sheets snapshot")
	}
	switch p.Scope.Action {
	case "sheets.create":
		return c.sheetsCreate(ctx, plan.Create)
	case "sheets.add-tab":
		return c.sheetsAddTab(ctx, plan)
	case "sheets.set":
		return c.sheetsSet(ctx, plan)
	case "sheets.append":
		return c.sheetsAppend(ctx, plan)
	case "sheets.format":
		return c.sheetsFormat(ctx, plan)
	case "sheets.validate":
		return c.sheetsValidationExecute(ctx, plan)
	case "sheets.conditional-format":
		return c.sheetsConditionalExecute(ctx, plan)
	}
	return nil, errors.New("unsupported Sheets action")
}

func (c *Clients) sheetsCreate(ctx context.Context, in *actions.SheetsCreateInput) (json.RawMessage, error) {
	tabs := []*sheets.Sheet{}
	for _, title := range in.Tabs {
		tabs = append(tabs, &sheets.Sheet{Properties: &sheets.SheetProperties{Title: title}})
	}
	file, err := c.sheets.Spreadsheets.Create(&sheets.Spreadsheet{Properties: &sheets.SpreadsheetProperties{Title: in.Title}, Sheets: tabs}).Context(ctx).Do()
	if err != nil {
		return nil, writeFailure("spreadsheet creation", err)
	}
	if file.SpreadsheetId == "" {
		return nil, unverified("spreadsheet creation returned no ID")
	}
	verified, titles := false, []string{}
	if in.Initial != nil {
		block := sheetBlockRange{Tab: in.Initial.Tab, Rows: int64(len(in.Initial.Values)), Cols: int64(len(in.Initial.Values[0]))}
		if _, err = c.sheets.Spreadsheets.Values.Update(file.SpreadsheetId, block.quoted(), &sheets.ValueRange{Range: block.quoted(), MajorDimension: "ROWS", Values: rawValues(in.Initial.Values)}).ValueInputOption("RAW").Context(ctx).Do(); err != nil {
			return json.RawMessage(fmt.Sprintf(`{"spreadsheet_id":%q,"url":%q,"initial_block_written":false}`, file.SpreadsheetId, file.SpreadsheetUrl)), writeFailure("initial block write", err)
		}
		current, err := c.SheetsValues(ctx, file.SpreadsheetId, block.quoted(), actions.SheetsValueMaxRows)
		if err != nil || !sameValues(in.Initial.Values, current.Rows) {
			return json.RawMessage(fmt.Sprintf(`{"spreadsheet_id":%q,"url":%q,"initial_block_written":true,"verified":false}`, file.SpreadsheetId, file.SpreadsheetUrl)), unverified("the initial block does not read back as written")
		}
	}
	info, err := c.SheetsMetadata(ctx, file.SpreadsheetId)
	if err == nil {
		for _, tab := range info.Tabs {
			titles = append(titles, tab.Title)
		}
		verified = len(titles) == len(in.Tabs)
		for i := range titles {
			if verified && in.Tabs[i] != titles[i] {
				verified = false
			}
		}
	}
	if !verified {
		return json.RawMessage(fmt.Sprintf(`{"spreadsheet_id":%q,"url":%q,"verified":false}`, file.SpreadsheetId, file.SpreadsheetUrl)), unverified("the new spreadsheet's tabs do not read back as planned")
	}
	return json.Marshal(map[string]any{"spreadsheet_id": file.SpreadsheetId, "url": file.SpreadsheetUrl, "title": in.Title, "tabs": titles, "initial_block_written": in.Initial != nil, "verified": true})
}

func (c *Clients) sheetsAddTab(ctx context.Context, plan actions.SheetsPlan) (json.RawMessage, error) {
	in := plan.AddTab
	info, err := c.SheetsMetadata(ctx, in.SpreadsheetID)
	if err != nil {
		return nil, err
	}
	if same, _ := sameJSON(tabsSnapshot(info), plan.Before); !same {
		return nil, refuse("the spreadsheet's tabs changed since the preview")
	}
	_, err = c.sheets.Spreadsheets.BatchUpdate(in.SpreadsheetID, &sheets.BatchUpdateSpreadsheetRequest{Requests: []*sheets.Request{{AddSheet: &sheets.AddSheetRequest{Properties: &sheets.SheetProperties{Title: in.Title, GridProperties: &sheets.GridProperties{RowCount: in.Rows, ColumnCount: in.Columns}}}}}}).Context(ctx).Do()
	if err != nil {
		return nil, writeFailure("add tab", err)
	}
	_, tab, err := c.sheetTab(ctx, in.SpreadsheetID, in.Title)
	if err != nil || tab.Rows != in.Rows || tab.Columns != in.Columns {
		return nil, unverified("the new tab does not read back with the planned title and size")
	}
	return json.Marshal(map[string]any{"spreadsheet_id": in.SpreadsheetID, "sheet_id": tab.ID, "title": in.Title, "rows": tab.Rows, "columns": tab.Columns, "verified": true})
}

func (c *Clients) sheetsSet(ctx context.Context, plan actions.SheetsPlan) (json.RawMessage, error) {
	in := plan.Set
	current, err := c.SheetsValues(ctx, in.SpreadsheetID, in.Range, actions.SheetsValueMaxRows)
	if err != nil {
		return nil, err
	}
	if same, _ := sameJSON(current, plan.Before); !same {
		return nil, refuse("the block changed since the preview")
	}
	block, err := parseSheetBlock(in.Range, actions.SheetsValueMaxRows)
	if err != nil {
		return nil, errors.New("invalid set block")
	}
	if len(in.Formulas) > 0 || len(in.Numbers) > 0 {
		formulas, err := formulaCells(in, block)
		if err != nil {
			return nil, refuse(err.Error())
		}
		numbers, err := numberCells(in, block)
		if err != nil {
			return nil, refuse(err.Error())
		}
		return c.sheetsSetTyped(ctx, in, block, formulas, numbers)
	}
	if _, err = c.sheets.Spreadsheets.Values.Update(in.SpreadsheetID, in.Range, &sheets.ValueRange{Range: in.Range, MajorDimension: "ROWS", Values: rawValues(in.Values)}).ValueInputOption("RAW").Context(ctx).Do(); err != nil {
		return nil, writeFailure("cell write", err)
	}
	after, err := c.SheetsValues(ctx, in.SpreadsheetID, in.Range, actions.SheetsValueMaxRows)
	if err != nil || !sameValues(in.Values, after.Rows) {
		return nil, unverified("the block does not read back as written")
	}
	return json.Marshal(map[string]any{"spreadsheet_id": in.SpreadsheetID, "range": in.Range, "cells_written": len(in.Values) * len(in.Values[0]), "verified": true})
}

func (c *Clients) sheetsAppend(ctx context.Context, plan actions.SheetsPlan) (json.RawMessage, error) {
	in := plan.Append
	var before struct {
		Window         string     `json:"window"`
		Rows           [][]string `json:"rows"`
		WindowComplete bool       `json:"window_complete"`
	}
	if json.Unmarshal(plan.Before, &before) != nil {
		return nil, errors.New("invalid append snapshot")
	}
	current, err := c.SheetsValues(ctx, in.SpreadsheetID, before.Window, SheetsMaxRows)
	if err != nil {
		return nil, err
	}
	if !sameValues(before.Rows, current.Rows) {
		return nil, refuse("the table's visible rows changed since the preview")
	}
	response, err := c.sheets.Spreadsheets.Values.Append(in.SpreadsheetID, in.Range, &sheets.ValueRange{Range: in.Range, MajorDimension: "ROWS", Values: rawValues(in.Values)}).ValueInputOption("RAW").InsertDataOption("INSERT_ROWS").Context(ctx).Do()
	if err != nil || response.Updates == nil || response.Updates.UpdatedRange == "" {
		if err != nil {
			return nil, writeFailure("row append", err)
		}
		return nil, unverified("the append response named no updated range")
	}
	updated := response.Updates.UpdatedRange
	if !strings.Contains(updated, "!") {
		updated = strings.SplitN(in.Range, "!", 2)[0] + "!" + updated
	}
	after, err := c.SheetsValues(ctx, in.SpreadsheetID, updated, actions.SheetsValueMaxRows)
	if err != nil || !sameValues(in.Values, after.Rows) {
		return nil, unverified("the appended rows do not read back as written (" + updated + ")")
	}
	return json.Marshal(map[string]any{"spreadsheet_id": in.SpreadsheetID, "updated_range": updated, "rows_appended": len(in.Values), "verified": true})
}

func (c *Clients) sheetsFormat(ctx context.Context, plan actions.SheetsPlan) (json.RawMessage, error) {
	in := plan.Format
	block, err := parseSheetBlock(in.Range, actions.SheetsFormatMaxRows)
	if err != nil {
		return nil, errors.New("invalid format block")
	}
	snapshot, sheet, err := c.sheetsFormatSnapshot(ctx, in.SpreadsheetID, block)
	if err != nil {
		return nil, err
	}
	if same, _ := sameJSON(snapshot, plan.Before); !same {
		return nil, refuse("the block's formatting changed since the preview")
	}
	requests := []*sheets.Request{}
	if in.Cells != nil {
		format, fields, err := cellFormat(in.Cells)
		if err != nil || fields == "" {
			return nil, err
		}
		requests = append(requests, &sheets.Request{RepeatCell: &sheets.RepeatCellRequest{Range: &sheets.GridRange{SheetId: sheet.Properties.SheetId, StartRowIndex: block.Row0, EndRowIndex: block.Row0 + block.Rows, StartColumnIndex: block.Col0, EndColumnIndex: block.Col0 + block.Cols}, Cell: &sheets.CellData{UserEnteredFormat: format}, Fields: fields}})
	}
	if in.ColumnWidth != 0 {
		requests = append(requests, &sheets.Request{UpdateDimensionProperties: &sheets.UpdateDimensionPropertiesRequest{Range: &sheets.DimensionRange{SheetId: sheet.Properties.SheetId, Dimension: "COLUMNS", StartIndex: block.Col0, EndIndex: block.Col0 + block.Cols}, Properties: &sheets.DimensionProperties{PixelSize: in.ColumnWidth}, Fields: "pixelSize"}})
	}
	if in.RowHeight != 0 {
		requests = append(requests, &sheets.Request{UpdateDimensionProperties: &sheets.UpdateDimensionPropertiesRequest{Range: &sheets.DimensionRange{SheetId: sheet.Properties.SheetId, Dimension: "ROWS", StartIndex: block.Row0, EndIndex: block.Row0 + block.Rows}, Properties: &sheets.DimensionProperties{PixelSize: in.RowHeight}, Fields: "pixelSize"}})
	}
	if in.Merge != nil {
		grid := &sheets.GridRange{SheetId: sheet.Properties.SheetId, StartRowIndex: block.Row0, EndRowIndex: block.Row0 + block.Rows, StartColumnIndex: block.Col0, EndColumnIndex: block.Col0 + block.Cols}
		if *in.Merge {
			requests = append(requests, &sheets.Request{MergeCells: &sheets.MergeCellsRequest{Range: grid, MergeType: "MERGE_ALL"}})
		} else {
			requests = append(requests, &sheets.Request{UnmergeCells: &sheets.UnmergeCellsRequest{Range: grid}})
		}
	}
	if in.FreezeRows != nil || in.FreezeColumns != nil {
		rows, columns := snapshot.Frozen[0], snapshot.Frozen[1]
		if in.FreezeRows != nil {
			rows = *in.FreezeRows
		}
		if in.FreezeColumns != nil {
			columns = *in.FreezeColumns
		}
		requests = append(requests, &sheets.Request{UpdateSheetProperties: &sheets.UpdateSheetPropertiesRequest{Properties: &sheets.SheetProperties{SheetId: sheet.Properties.SheetId, GridProperties: &sheets.GridProperties{FrozenRowCount: rows, FrozenColumnCount: columns}}, Fields: "gridProperties.frozenRowCount,gridProperties.frozenColumnCount"}})
	}
	if _, err := c.sheets.Spreadsheets.BatchUpdate(in.SpreadsheetID, &sheets.BatchUpdateSpreadsheetRequest{Requests: requests}).Context(ctx).Do(); err != nil {
		return nil, writeFailure("format", err)
	}
	after, _, err := c.sheetsFormatSnapshot(ctx, in.SpreadsheetID, block)
	if err != nil {
		return nil, unverified("format read-back failed")
	}
	// After a merge only the top-left cell keeps its own format; the other cells read back empty.
	checked := after.Cells
	if in.Merge != nil && *in.Merge && len(after.Cells) > 0 && len(after.Cells[0]) > 0 {
		checked = [][]sheetsFormatCell{{after.Cells[0][0]}}
	}
	for _, row := range checked {
		for _, cell := range row {
			if !formatHolds(cell, in.Cells) {
				return nil, unverified("a cell does not read back with the planned format")
			}
		}
	}
	if in.ColumnWidth != 0 {
		for _, width := range after.Widths {
			if width != in.ColumnWidth {
				return nil, unverified("a column does not read back with the planned width")
			}
		}
	}
	if (in.FreezeRows != nil && after.Frozen[0] != *in.FreezeRows) || (in.FreezeColumns != nil && after.Frozen[1] != *in.FreezeColumns) {
		return nil, unverified("frozen rows or columns do not read back as planned")
	}
	if in.RowHeight != 0 {
		for _, height := range after.Heights {
			if height != in.RowHeight {
				return nil, unverified("a row does not read back with the planned height")
			}
		}
	}
	if in.Merge != nil && !mergeHolds(after.Merges, block, *in.Merge) {
		return nil, unverified("merged cells do not read back as planned")
	}
	return json.Marshal(map[string]any{"spreadsheet_id": in.SpreadsheetID, "range": in.Range, "cells": in.Cells, "column_width": in.ColumnWidth, "row_height": in.RowHeight, "merged": in.Merge != nil && *in.Merge, "frozen": after.Frozen, "verified": true})
}
