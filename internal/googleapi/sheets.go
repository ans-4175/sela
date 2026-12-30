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

// ValidateSheetsRange accepts one explicit A1 block on one named tab and returns its normalized form and size.
func ValidateSheetsRange(r string, limit int64) (string, int64, int64, error) {
	m := sheetBlock.FindStringSubmatch(r)
	if m == nil || limit < 1 || limit > SheetsMaxRows {
		return "", 0, 0, errors.New("range must be one A1 block on one tab, for example Tab!A1:F50, with limit 1-500")
	}
	tab := strings.ReplaceAll(m[2], "'", "''")
	if m[1] != "" {
		tab = m[1]
	}
	if strings.TrimSpace(tab) == "" || len(tab) > 200 {
		return "", 0, 0, errors.New("range must name one tab of at most 200 characters")
	}
	col1, row1 := columnIndex(m[3]), m[4]
	col2, row2 := col1, row1
	if m[5] != "" {
		col2, row2 = columnIndex(m[5]), m[6]
	}
	start, _ := strconv.ParseInt(row1, 10, 64)
	end, _ := strconv.ParseInt(row2, 10, 64)
	if col2 < col1 || end < start || end-start+1 > limit || col2-col1+1 > SheetsMaxColumns {
		return "", 0, 0, errors.New("range block exceeds the row limit or 50 columns, or ends before it starts")
	}
	return "'" + tab + "'!" + m[3] + row1 + ":" + columnLetters(col2) + row2, end - start + 1, col2 - col1 + 1, nil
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
	Rows           [][]string `json:"rows"`
	RowsReturned   int        `json:"rows_returned"`
	TruncatedCells int        `json:"truncated_cells"`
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
