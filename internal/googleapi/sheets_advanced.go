package googleapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/ans-4175/sela/internal/actions"
	"google.golang.org/api/sheets/v4"
)

// sheetBlockForWrite parses a block for a write other than set, finds its tab and checks the grid.
func (c *Clients) sheetBlockForWrite(ctx context.Context, id, r string, maxRows, maxCols int64) (sheetBlockRange, SheetsInfo, error) {
	block, err := parseSheetBlock(r, maxRows)
	if err != nil {
		return block, SheetsInfo{}, err
	}
	if block.Cols > maxCols {
		return block, SheetsInfo{}, fmt.Errorf("this block is limited to %d rows and %d columns", maxRows, maxCols)
	}
	info, tab, err := c.sheetTab(ctx, id, block.Tab)
	if err != nil {
		return block, info, err
	}
	if block.Row0+block.Rows > tab.Rows || block.Col0+block.Cols > tab.Columns {
		return block, info, errors.New("the block lies outside the tab's grid; nothing planned")
	}
	return block, info, nil
}

func mergeHolds(merges [][4]int64, block sheetBlockRange, want bool) bool {
	inside := [4]int64{block.Row0, block.Row0 + block.Rows, block.Col0, block.Col0 + block.Cols}
	exact, any := false, false
	for _, merge := range merges {
		if merge == inside {
			exact = true
		}
		any = true
	}
	return want && exact || !want && !any
}

// ---- formulas: values stay typed text, formulas exist only where listed ----

var cellRef = regexp.MustCompile(`^\$?([A-Z]{1,3})\$?([1-9][0-9]{0,6})$`)

func formulaCells(in *actions.SheetsSetInput, block sheetBlockRange) (map[[2]int64]string, error) {
	out := map[[2]int64]string{}
	for ref, formula := range in.Formulas {
		m := cellRef.FindStringSubmatch(ref)
		if m == nil {
			return nil, errors.New("formulas keys must be A1 cells such as B2")
		}
		row, col := atoi(m[2])-1-block.Row0, columnIndex(m[1])-1-block.Col0
		if row < 0 || row >= int64(len(in.Values)) || col < 0 || col >= int64(len(in.Values[0])) {
			return nil, fmt.Errorf("formula cell %s lies outside the block", ref)
		}
		out[[2]int64{row, col}] = formula
	}
	return out, nil
}

const sheetsEnteredFields = "sheets(properties(sheetId,title),data(startRow,startColumn,rowData(values(userEnteredValue(stringValue,formulaValue,numberValue)))))"

type enteredCell struct {
	Text, Formula string
	Number        *float64
}

// numberCells checks the numbers list against the block and returns the parsed values.
func numberCells(in *actions.SheetsSetInput, block sheetBlockRange) (map[[2]int64]float64, error) {
	out := map[[2]int64]float64{}
	for _, ref := range in.Numbers {
		m := cellRef.FindStringSubmatch(ref)
		if m == nil {
			return nil, errors.New("numbers are A1 cells such as E2")
		}
		row, col := atoi(m[2])-1-block.Row0, columnIndex(m[1])-1-block.Col0
		if row < 0 || row >= int64(len(in.Values)) || col < 0 || col >= int64(len(in.Values[0])) {
			return nil, fmt.Errorf("number cell %s lies outside the block", ref)
		}
		number, err := strconv.ParseFloat(strings.TrimSpace(in.Values[row][col]), 64)
		if err != nil {
			return nil, fmt.Errorf("number cell %s holds %q, which is not a number", ref, in.Values[row][col])
		}
		out[[2]int64{row, col}] = number
	}
	return out, nil
}

// sheetsEntered reads what was typed into the block: text, formula or number, before Sheets computes anything.
func (c *Clients) sheetsEntered(ctx context.Context, id string, block sheetBlockRange) ([][]enteredCell, *sheets.Sheet, error) {
	file, err := c.sheets.Spreadsheets.Get(id).Ranges(block.quoted()).Fields(sheetsEnteredFields).Context(ctx).Do()
	if err != nil {
		return nil, nil, safe(err)
	}
	cells := make([][]enteredCell, block.Rows)
	for i := range cells {
		cells[i] = make([]enteredCell, block.Cols)
	}
	var found *sheets.Sheet
	for _, sheet := range file.Sheets {
		if sheet.Properties != nil && sheet.Properties.Title == block.Tab {
			found = sheet
		}
	}
	if found == nil || len(found.Data) == 0 {
		return cells, found, nil
	}
	for r, row := range found.Data[0].RowData {
		if int64(r) >= block.Rows {
			break
		}
		for cidx, cell := range row.Values {
			if int64(cidx) >= block.Cols {
				break
			}
			if cell.UserEnteredValue != nil {
				if cell.UserEnteredValue.FormulaValue != nil {
					cells[r][cidx].Formula = *cell.UserEnteredValue.FormulaValue
				} else if cell.UserEnteredValue.StringValue != nil {
					cells[r][cidx].Text = *cell.UserEnteredValue.StringValue
				} else if cell.UserEnteredValue.NumberValue != nil {
					cells[r][cidx].Number = cell.UserEnteredValue.NumberValue
				}
			}
		}
	}
	return cells, found, nil
}

func (c *Clients) sheetsSetTyped(ctx context.Context, in *actions.SheetsSetInput, block sheetBlockRange, formulas map[[2]int64]string, numbers map[[2]int64]float64) (json.RawMessage, error) {
	_, sheet, err := c.sheetsEntered(ctx, in.SpreadsheetID, block)
	if err != nil || sheet == nil || sheet.Properties == nil {
		return nil, unverified("block read failed before the write")
	}
	rows := []*sheets.RowData{}
	for i, row := range in.Values {
		cells := []*sheets.CellData{}
		for j, text := range row {
			value := &sheets.ExtendedValue{StringValue: &text}
			if number, ok := numbers[[2]int64{int64(i), int64(j)}]; ok {
				value = &sheets.ExtendedValue{NumberValue: &number}
			}
			if formula, ok := formulas[[2]int64{int64(i), int64(j)}]; ok {
				value = &sheets.ExtendedValue{FormulaValue: &formula}
			}
			cells = append(cells, &sheets.CellData{UserEnteredValue: value})
		}
		rows = append(rows, &sheets.RowData{Values: cells})
	}
	request := &sheets.Request{UpdateCells: &sheets.UpdateCellsRequest{Start: &sheets.GridCoordinate{SheetId: sheet.Properties.SheetId, RowIndex: block.Row0, ColumnIndex: block.Col0}, Rows: rows, Fields: "userEnteredValue"}}
	if _, err = c.sheets.Spreadsheets.BatchUpdate(in.SpreadsheetID, &sheets.BatchUpdateSpreadsheetRequest{Requests: []*sheets.Request{request}}).Context(ctx).Do(); err != nil {
		return nil, writeFailure("cell write with formulas", err)
	}
	after, _, err := c.sheetsEntered(ctx, in.SpreadsheetID, block)
	if err != nil {
		return nil, unverified("block read-back failed")
	}
	for i, row := range in.Values {
		for j, text := range row {
			if int64(i) >= int64(len(after)) || int64(j) >= int64(len(after[i])) {
				return nil, unverified("a cell does not read back as written")
			}
			got := after[i][j]
			if number, ok := numbers[[2]int64{int64(i), int64(j)}]; ok {
				if got.Number == nil || *got.Number != number {
					return nil, unverified("a number does not read back as written")
				}
				continue
			}
			if formula, ok := formulas[[2]int64{int64(i), int64(j)}]; ok {
				if got.Formula != formula {
					return nil, unverified("a formula does not read back as written")
				}
				continue
			}
			if got.Text != text || got.Formula != "" || got.Number != nil {
				return nil, unverified("a cell does not read back as written")
			}
		}
	}
	return json.Marshal(map[string]any{"spreadsheet_id": in.SpreadsheetID, "range": in.Range, "cells_written": len(in.Values) * len(in.Values[0]), "formulas": len(formulas), "numbers": len(numbers), "verified": true})
}

// ---- data validation: a dropdown over a block ----

const sheetsValidationFields = "sheets(properties(sheetId,title),data(startRow,startColumn,rowData(values(dataValidation(condition(type,values(userEnteredValue)),strict,inputMessage,showCustomUi)))))"

type validationSnapshot struct {
	Rules [][]string `json:"rules"`
}

func validationKey(rule *sheets.DataValidationRule) string {
	if rule == nil || rule.Condition == nil {
		return ""
	}
	values := []string{}
	for _, value := range rule.Condition.Values {
		values = append(values, value.UserEnteredValue)
	}
	return rule.Condition.Type + "|" + strings.Join(values, ";") + "|" + fmt.Sprint(rule.Strict) + "|" + rule.InputMessage + "|" + fmt.Sprint(rule.ShowCustomUi)
}

func (c *Clients) sheetsValidation(ctx context.Context, id string, block sheetBlockRange) (validationSnapshot, *sheets.Sheet, error) {
	var snap validationSnapshot
	file, err := c.sheets.Spreadsheets.Get(id).Ranges(block.quoted()).Fields(sheetsValidationFields).Context(ctx).Do()
	if err != nil {
		return snap, nil, safe(err)
	}
	snap.Rules = make([][]string, block.Rows)
	for i := range snap.Rules {
		snap.Rules[i] = make([]string, block.Cols)
	}
	var found *sheets.Sheet
	for _, sheet := range file.Sheets {
		if sheet.Properties != nil && sheet.Properties.Title == block.Tab {
			found = sheet
		}
	}
	if found == nil || len(found.Data) == 0 {
		return snap, found, nil
	}
	for r, row := range found.Data[0].RowData {
		if int64(r) >= block.Rows {
			break
		}
		for cidx, cell := range row.Values {
			if int64(cidx) >= block.Cols {
				break
			}
			snap.Rules[r][cidx] = validationKey(cell.DataValidation)
		}
	}
	return snap, found, nil
}

func (c *Clients) SheetsPreviewValidation(ctx context.Context, in *actions.SheetsValidateInput) (actions.SheetsPlan, map[string]any, error) {
	if err := in.Validate(); err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	block, info, err := c.sheetBlockForWrite(ctx, in.SpreadsheetID, in.Range, actions.SheetsValueMaxRows, actions.SheetsValueMaxColumns)
	if err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	in.Range = block.quoted()
	snapshot, _, err := c.sheetsValidation(ctx, in.SpreadsheetID, block)
	if err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	rules := 0
	for _, row := range snapshot.Rules {
		for _, rule := range row {
			if rule != "" {
				rules++
			}
		}
	}
	before, _ := json.Marshal(snapshot)
	plan := actions.SheetsPlan{SpreadsheetID: in.SpreadsheetID, FileTitle: info.Title, Before: before, Validation: in}
	return plan, map[string]any{"spreadsheet_id": in.SpreadsheetID, "title": info.Title, "range": in.Range, "list": in.List, "list_range": in.ListRange, "strict": in.Strict, "message": in.Message, "cells_with_existing_rule": rules}, nil
}

func validationRule(in *actions.SheetsValidateInput) *sheets.DataValidationRule {
	rule := &sheets.DataValidationRule{Strict: in.Strict, InputMessage: in.Message, ShowCustomUi: true, Condition: &sheets.BooleanCondition{Values: []*sheets.ConditionValue{}}}
	if len(in.List) > 0 {
		rule.Condition.Type = "ONE_OF_LIST"
		for _, item := range in.List {
			rule.Condition.Values = append(rule.Condition.Values, &sheets.ConditionValue{UserEnteredValue: item})
		}
	} else {
		rule.Condition.Type = "ONE_OF_RANGE"
		rule.Condition.Values = append(rule.Condition.Values, &sheets.ConditionValue{UserEnteredValue: in.ListRange})
	}
	return rule
}

func (c *Clients) sheetsValidationExecute(ctx context.Context, plan actions.SheetsPlan) (json.RawMessage, error) {
	in := plan.Validation
	block, err := parseSheetBlock(in.Range, actions.SheetsValueMaxRows)
	if err != nil {
		return nil, errors.New("invalid validation block")
	}
	snapshot, sheet, err := c.sheetsValidation(ctx, in.SpreadsheetID, block)
	if err != nil {
		return nil, err
	}
	if same, _ := sameJSON(snapshot, plan.Before); !same {
		return nil, refuse("the block's validation rules changed since the preview")
	}
	rule := validationRule(in)
	if _, err = c.sheets.Spreadsheets.BatchUpdate(in.SpreadsheetID, &sheets.BatchUpdateSpreadsheetRequest{Requests: []*sheets.Request{{SetDataValidation: &sheets.SetDataValidationRequest{Range: gridRange(sheet.Properties.SheetId, block), Rule: rule}}}}).Context(ctx).Do(); err != nil {
		return nil, writeFailure("data validation", err)
	}
	after, _, err := c.sheetsValidation(ctx, in.SpreadsheetID, block)
	if err != nil {
		return nil, unverified("validation read-back failed")
	}
	for _, row := range after.Rules {
		for _, got := range row {
			if got != validationKey(rule) {
				return nil, unverified("a cell does not read back with the planned validation rule")
			}
		}
	}
	return json.Marshal(map[string]any{"spreadsheet_id": in.SpreadsheetID, "range": in.Range, "rule": rule.Condition.Type, "verified": true})
}

func gridRange(sheetID int64, block sheetBlockRange) *sheets.GridRange {
	return &sheets.GridRange{SheetId: sheetID, StartRowIndex: block.Row0, EndRowIndex: block.Row0 + block.Rows, StartColumnIndex: block.Col0, EndColumnIndex: block.Col0 + block.Cols}
}

// ---- conditional formats ----

type conditionalRule struct {
	Ranges          [][4]int64 `json:"ranges"`
	Type            string     `json:"type"`
	Values          []string   `json:"values"`
	Bold            bool       `json:"bold,omitempty"`
	Italic          bool       `json:"italic,omitempty"`
	Strike          bool       `json:"strike,omitempty"`
	TextColor       string     `json:"text_color,omitempty"`
	BackgroundColor string     `json:"background,omitempty"`
}

type conditionalSnapshot struct {
	Rules []conditionalRule `json:"rules"`
}

const sheetsConditionalFields = "sheets(properties(sheetId,title),conditionalFormats(ranges(startRowIndex,endRowIndex,startColumnIndex,endColumnIndex),booleanRule(condition(type,values(userEnteredValue)),format(textFormat(bold,italic,strikethrough,foregroundColor(red,green,blue)),backgroundColor(red,green,blue)))))"

func conditionalOf(rule *sheets.ConditionalFormatRule) (conditionalRule, bool) {
	out := conditionalRule{Ranges: [][4]int64{}, Values: []string{}}
	if rule == nil || rule.BooleanRule == nil || rule.BooleanRule.Condition == nil {
		return out, false
	}
	out.Type = rule.BooleanRule.Condition.Type
	for _, value := range rule.BooleanRule.Condition.Values {
		out.Values = append(out.Values, value.UserEnteredValue)
	}
	for _, r := range rule.Ranges {
		out.Ranges = append(out.Ranges, [4]int64{r.StartRowIndex, r.EndRowIndex, r.StartColumnIndex, r.EndColumnIndex})
	}
	if format := rule.BooleanRule.Format; format != nil {
		if format.TextFormat != nil {
			out.Bold, out.Italic, out.Strike = format.TextFormat.Bold, format.TextFormat.Italic, format.TextFormat.Strikethrough
			if format.TextFormat.ForegroundColor != nil {
				out.TextColor = hexColor(format.TextFormat.ForegroundColor.Red, format.TextFormat.ForegroundColor.Green, format.TextFormat.ForegroundColor.Blue)
			}
		}
		if format.BackgroundColor != nil {
			out.BackgroundColor = hexColor(format.BackgroundColor.Red, format.BackgroundColor.Green, format.BackgroundColor.Blue)
		}
	}
	return out, true
}

func (c *Clients) sheetConditional(ctx context.Context, id, tab string) ([]conditionalRule, *sheets.Sheet, error) {
	file, err := c.sheets.Spreadsheets.Get(id).Fields(sheetsConditionalFields).Context(ctx).Do()
	if err != nil {
		return nil, nil, safe(err)
	}
	for _, sheet := range file.Sheets {
		if sheet.Properties != nil && sheet.Properties.Title == tab {
			rules := []conditionalRule{}
			for _, rule := range sheet.ConditionalFormats {
				converted, ok := conditionalOf(rule)
				if !ok {
					return nil, sheet, errors.New("the tab has a rule type Sela cannot read back; nothing planned")
				}
				rules = append(rules, converted)
			}
			return rules, sheet, nil
		}
	}
	return nil, nil, fmt.Errorf("tab %q not found", tab)
}

func fmtFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func plannedRule(in *actions.SheetsConditionalInput, block sheetBlockRange) conditionalRule {
	rule := conditionalRule{Ranges: [][4]int64{{block.Row0, block.Row0 + block.Rows, block.Col0, block.Col0 + block.Cols}}, Values: []string{}}
	switch when := in.When; {
	case when.TextEquals != "":
		rule.Type, rule.Values = "TEXT_EQ", []string{when.TextEquals}
	case when.TextContains != "":
		rule.Type, rule.Values = "TEXT_CONTAINS", []string{when.TextContains}
	case when.NumberGreater != nil:
		rule.Type, rule.Values = "NUMBER_GREATER", []string{fmtFloat(*when.NumberGreater)}
	case when.NumberLess != nil:
		rule.Type, rule.Values = "NUMBER_LESS", []string{fmtFloat(*when.NumberLess)}
	default:
		rule.Type, rule.Values = "NUMBER_EQ", []string{fmtFloat(*when.NumberEquals)}
	}
	if in.Cells != nil {
		rule.Bold, rule.Italic, rule.Strike = in.Cells.Bold != nil && *in.Cells.Bold, in.Cells.Italic != nil && *in.Cells.Italic, in.Cells.Strikethrough != nil && *in.Cells.Strikethrough
		rule.TextColor, rule.BackgroundColor = strings.ToUpper(in.Cells.TextColor), strings.ToUpper(in.Cells.BackgroundColor)
	}
	return rule
}

func (c *Clients) SheetsPreviewConditional(ctx context.Context, in *actions.SheetsConditionalInput) (actions.SheetsPlan, map[string]any, error) {
	if err := in.Validate(); err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	block, info, err := c.sheetBlockForWrite(ctx, in.SpreadsheetID, in.Range, actions.SheetsValueMaxRows, actions.SheetsValueMaxColumns)
	if err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	in.Range = block.quoted()
	rules, _, err := c.sheetConditional(ctx, in.SpreadsheetID, block.Tab)
	if err != nil {
		return actions.SheetsPlan{}, nil, err
	}
	if len(rules) > 50 {
		return actions.SheetsPlan{}, nil, errors.New("the tab already has more than 50 conditional rules; nothing planned")
	}
	before, _ := json.Marshal(conditionalSnapshot{Rules: rules})
	plan := actions.SheetsPlan{SpreadsheetID: in.SpreadsheetID, FileTitle: info.Title, Before: before, Conditional: in}
	return plan, map[string]any{"spreadsheet_id": in.SpreadsheetID, "title": info.Title, "range": in.Range, "new_rule": plannedRule(in, block), "existing_rules": len(rules)}, nil
}

func (c *Clients) sheetsConditionalExecute(ctx context.Context, plan actions.SheetsPlan) (json.RawMessage, error) {
	in := plan.Conditional
	block, err := parseSheetBlock(in.Range, actions.SheetsValueMaxRows)
	if err != nil {
		return nil, errors.New("invalid conditional format block")
	}
	rules, sheet, err := c.sheetConditional(ctx, in.SpreadsheetID, block.Tab)
	if err != nil {
		return nil, err
	}
	if same, _ := sameJSON(conditionalSnapshot{Rules: rules}, plan.Before); !same {
		return nil, refuse("the tab's conditional rules changed since the preview")
	}
	wanted := plannedRule(in, block)
	condition := &sheets.BooleanCondition{Type: wanted.Type, Values: []*sheets.ConditionValue{}}
	for _, value := range wanted.Values {
		condition.Values = append(condition.Values, &sheets.ConditionValue{UserEnteredValue: value})
	}
	format := &sheets.CellFormat{}
	if wanted.Bold || wanted.Italic || wanted.Strike || wanted.TextColor != "" {
		format.TextFormat = &sheets.TextFormat{Bold: wanted.Bold, Italic: wanted.Italic, Strikethrough: wanted.Strike}
		if color, err := parseHex(wanted.TextColor); err == nil {
			format.TextFormat.ForegroundColor = color
		}
	}
	if color, err := parseHex(wanted.BackgroundColor); err == nil {
		format.BackgroundColor = color
	}
	rule := &sheets.ConditionalFormatRule{Ranges: []*sheets.GridRange{gridRange(sheet.Properties.SheetId, block)}, BooleanRule: &sheets.BooleanRule{Condition: condition, Format: format}}
	if _, err = c.sheets.Spreadsheets.BatchUpdate(in.SpreadsheetID, &sheets.BatchUpdateSpreadsheetRequest{Requests: []*sheets.Request{{AddConditionalFormatRule: &sheets.AddConditionalFormatRuleRequest{Index: 0, Rule: rule}}}}).Context(ctx).Do(); err != nil {
		return nil, writeFailure("conditional format", err)
	}
	after, _, err := c.sheetConditional(ctx, in.SpreadsheetID, block.Tab)
	if err != nil || len(after) == 0 {
		return nil, unverified("conditional rules read-back failed")
	}
	got, _ := json.Marshal(after[0])
	wantedJSON, _ := json.Marshal(wanted)
	if !compactEqual(got, wantedJSON) {
		return nil, unverified("the new conditional rule does not read back as planned")
	}
	return json.Marshal(map[string]any{"spreadsheet_id": in.SpreadsheetID, "range": in.Range, "rule": wanted, "rules_in_tab": len(after), "verified": true})
}
