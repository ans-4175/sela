package googleapi

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const SheetsMaxRows = 500
const SheetsMaxColumns = 50
const sheetsCellMax = 2000

var sheetBlock = regexp.MustCompile(`^(?:'((?:[^']|'')+)'|([^'!]+))!\$?([A-Z]{1,3})\$?([1-9][0-9]{0,6})(?::\$?([A-Z]{1,3})\$?([1-9][0-9]{0,6}))?$`)

func columnIndex(letters string) int64 {
	n := int64(0)
	for _, l := range letters {
		n = n*26 + int64(l-'A') + 1
	}
	return n
}

func columnLetters(n int64) string {
	s := ""
	for n > 0 {
		n--
		s = string(rune('A'+n%26)) + s
		n /= 26
	}
	return s
}

type sheetBlockRange struct {
	Tab        string
	Row0, Col0 int64
	Rows, Cols int64
}

func (b sheetBlockRange) a1() string {
	return columnLetters(b.Col0+1) + strconv.FormatInt(b.Row0+1, 10) + ":" + columnLetters(b.Col0+b.Cols) + strconv.FormatInt(b.Row0+b.Rows, 10)
}

func (b sheetBlockRange) quoted() string {
	return "'" + strings.ReplaceAll(b.Tab, "'", "''") + "'!" + b.a1()
}

// parseSheetBlock accepts one explicit A1 block on one named tab.
func parseSheetBlock(r string, limit int64) (sheetBlockRange, error) {
	var b sheetBlockRange
	m := sheetBlock.FindStringSubmatch(r)
	if m == nil || limit < 1 || limit > SheetsMaxRows {
		return b, errors.New("range must be one A1 block on one tab, for example Tab!A1:F50, with limit 1-500")
	}
	tab := m[2]
	if m[1] != "" {
		tab = strings.ReplaceAll(m[1], "''", "'")
	}
	if strings.TrimSpace(tab) == "" || len(tab) > 200 {
		return b, errors.New("range must name one tab of at most 200 characters")
	}
	b.Tab, b.Col0, b.Row0 = tab, columnIndex(m[3])-1, atoi(m[4])-1
	col1, row1 := b.Col0, b.Row0
	if m[5] != "" {
		col1, row1 = columnIndex(m[5])-1, atoi(m[6])-1
	}
	if col1 < b.Col0 || row1 < b.Row0 || row1-b.Row0+1 > limit || col1-b.Col0+1 > SheetsMaxColumns {
		return b, errors.New("range block exceeds the row limit or 50 columns, or ends before it starts")
	}
	b.Rows, b.Cols = row1-b.Row0+1, col1-b.Col0+1
	return b, nil
}

func atoi(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

// ValidateSheetsRange accepts one explicit A1 block on one named tab and returns its normalized form and size.
func ValidateSheetsRange(r string, limit int64) (string, int64, int64, error) {
	b, err := parseSheetBlock(r, limit)
	if err != nil {
		return "", 0, 0, err
	}
	return b.quoted(), b.Rows, b.Cols, nil
}

var sheetColumns = regexp.MustCompile(`^(?:'((?:[^']|'')+)'|([^'!]+))!\$?([A-Z]{1,3}):\$?([A-Z]{1,3})$`)

// parseSheetColumns accepts the column span of one table, for example Tab!A:C.
func parseSheetColumns(r string) (sheetBlockRange, error) {
	var b sheetBlockRange
	m := sheetColumns.FindStringSubmatch(r)
	if m == nil {
		return b, errors.New("the table range must be one tab and a column span, for example Tab!A:C")
	}
	tab := m[2]
	if m[1] != "" {
		tab = strings.ReplaceAll(m[1], "''", "'")
	}
	first, last := columnIndex(m[3])-1, columnIndex(m[4])-1
	if strings.TrimSpace(tab) == "" || len(tab) > 200 || last < first || last-first+1 > SheetsMaxColumns {
		return b, errors.New("the table range must be one tab and at most 50 columns")
	}
	return sheetBlockRange{Tab: tab, Col0: first, Cols: last - first + 1}, nil
}

type SheetTab struct {
	ID            int64  `json:"sheet_id"`
	Title         string `json:"title"`
	Rows          int64  `json:"rows"`
	Columns       int64  `json:"columns"`
	FrozenRows    int64  `json:"frozen_rows"`
	FrozenColumns int64  `json:"frozen_columns"`
}

type SheetsInfo struct {
	ID    string     `json:"id"`
	Title string     `json:"title"`
	URL   string     `json:"url,omitempty"`
	Tabs  []SheetTab `json:"tabs"`
}

func (c *Clients) SheetsMetadata(ctx context.Context, id string) (SheetsInfo, error) {
	out := SheetsInfo{ID: id, Tabs: []SheetTab{}}
	if !ValidDriveID(id) {
		return out, errors.New("exact spreadsheet ID required")
	}
	file, err := c.sheets.Spreadsheets.Get(id).Fields("spreadsheetId,spreadsheetUrl,properties/title,sheets(properties(sheetId,title,gridProperties(frozenRowCount,frozenColumnCount,rowCount,columnCount)))").Context(ctx).Do()
	if err != nil {
		if errors.Is(err, errResponseTooLarge) {
			return out, errors.New("spreadsheet has too many tabs to read within the 2 MiB limit")
		}
		return out, safe(err)
	}
	if file.SpreadsheetId != id {
		return out, errors.New("spreadsheet ID mismatch; nothing returned")
	}
	if file.Properties != nil {
		out.Title = file.Properties.Title
	}
	out.URL = file.SpreadsheetUrl
	for _, sheet := range file.Sheets {
		tab := SheetTab{}
		if props := sheet.Properties; props != nil {
			tab.ID, tab.Title = props.SheetId, props.Title
			if grid := props.GridProperties; grid != nil {
				tab.Rows, tab.Columns, tab.FrozenRows, tab.FrozenColumns = grid.RowCount, grid.ColumnCount, grid.FrozenRowCount, grid.FrozenColumnCount
			}
		}
		out.Tabs = append(out.Tabs, tab)
	}
	return out, nil
}

type SheetValues struct {
	Range          string     `json:"range"`
	UsedRange      string     `json:"used_range,omitempty"`
	Tab            string     `json:"tab,omitempty"`
	Rows           [][]string `json:"rows"`
	RowsReturned   int        `json:"rows_returned"`
	TruncatedCells int        `json:"truncated_cells"`
	LimitReached   bool       `json:"limit_reached,omitempty"`
	ColumnsCut     bool       `json:"columns_cut,omitempty"`
}

func ValidateSheetsTab(tab string) error {
	if strings.TrimSpace(tab) == "" || len(tab) > 200 || strings.ContainsAny(tab, "\r\n\x00") {
		return errors.New("tab title must be the exact title, at most 200 characters, without line breaks")
	}
	return nil
}

// SheetsTab reads the used area of one tab through a bounded window: limit rows from startRow and at most 50 columns.
func (c *Clients) SheetsTab(ctx context.Context, id, tab string, startRow, limit int64) (SheetValues, error) {
	out := SheetValues{Rows: [][]string{}, Tab: tab}
	if err := ValidateSheetsTab(tab); err != nil {
		return out, err
	}
	if startRow < 1 || startRow > 10000000 || limit < 1 || limit > SheetsMaxRows {
		return out, errors.New("start row 1-10000000 and limit 1-500 required")
	}
	info, err := c.SheetsMetadata(ctx, id)
	if err != nil {
		return out, err
	}
	var found *SheetTab
	for i := range info.Tabs {
		if info.Tabs[i].Title == tab {
			found = &info.Tabs[i]
			break
		}
	}
	if found == nil {
		titles := []string{}
		for _, t := range info.Tabs[:min(len(info.Tabs), 30)] {
			titles = append(titles, t.Title)
		}
		return out, fmt.Errorf("tab %q not found; tabs are %s", tab, strings.Join(titles, ", "))
	}
	rows := limit
	if found.Rows > 0 && startRow+limit-1 > found.Rows {
		rows = found.Rows - startRow + 1
	}
	if rows <= 0 {
		return out, nil
	}
	var cols int64 = SheetsMaxColumns
	if found.Columns > 0 && found.Columns < cols {
		cols = found.Columns
	}
	window := fmt.Sprintf("'%s'!A%d:%s%d", strings.ReplaceAll(tab, "'", "''"), startRow, columnLetters(cols), startRow+rows-1)
	values, err := c.SheetsValues(ctx, id, window, limit)
	if err != nil {
		return out, err
	}
	values.Tab, values.ColumnsCut, values.LimitReached = tab, found.Columns > SheetsMaxColumns, rows == limit && int64(values.RowsReturned) == rows
	last, width := -1, 0
	for i, row := range values.Rows {
		for _, cell := range row {
			if cell != "" {
				last = i
				break
			}
		}
	}
	values.Rows = values.Rows[:last+1]
	for _, row := range values.Rows {
		for j := len(row) - 1; j >= 0; j-- {
			if row[j] != "" {
				if j+1 > width {
					width = j + 1
				}
				break
			}
		}
	}
	for i, row := range values.Rows {
		values.Rows[i] = row[:width]
	}
	if last >= 0 {
		values.UsedRange = fmt.Sprintf("'%s'!A%d:%s%d", strings.ReplaceAll(tab, "'", "''"), startRow, columnLetters(int64(width)), startRow+int64(last))
	}
	return values, nil
}

func (c *Clients) SheetsValues(ctx context.Context, id, r string, limit int64) (SheetValues, error) {
	normalized, rows, cols, err := ValidateSheetsRange(r, limit)
	out := SheetValues{Range: normalized, Rows: [][]string{}}
	if err != nil {
		return out, err
	}
	if !ValidDriveID(id) {
		return out, errors.New("exact spreadsheet ID required")
	}
	values, err := c.sheets.Spreadsheets.Values.Get(id, normalized).ValueRenderOption("FORMATTED_VALUE").MajorDimension("ROWS").Fields("range,majorDimension,values").Context(ctx).Do()
	if err != nil {
		if errors.Is(err, errResponseTooLarge) {
			return out, errors.New("range response exceeds the 2 MiB read limit; read a smaller block")
		}
		return out, safe(err)
	}
	if values.Range == "" && len(values.Values) == 0 {
		return out, nil
	}
	for _, row := range values.Values {
		if int64(len(out.Rows)) == rows {
			break
		}
		line := make([]string, cols)
		for i, cell := range row {
			if int64(i) == cols {
				break
			}
			text, ok := cell.(string)
			if !ok && cell != nil {
				text = fmt.Sprint(cell)
			}
			if cut, truncated := capped(text, sheetsCellMax); truncated {
				text, out.TruncatedCells = cut, out.TruncatedCells+1
			}
			line[i] = text
		}
		out.Rows = append(out.Rows, line)
	}
	out.RowsReturned = len(out.Rows)
	return out, nil
}
