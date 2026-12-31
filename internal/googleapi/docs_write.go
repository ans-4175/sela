package googleapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/plans"
	"google.golang.org/api/docs/v1"
)

// Docs indices count UTF-16 code units.
func u16(s string) int64 { return int64(len(utf16.Encode([]rune(s)))) }

// Presets the Docs UI uses by default; older preset names are rejected by the API.
const (
	bulletsPreset  = "BULLET_DISC_CIRCLE_SQUARE"
	numberedPreset = "NUMBERED_DECIMAL_ALPHA_ROMAN"
)

type bodyParagraph struct {
	element *docs.StructuralElement
	text    string
}

func bodyParagraphs(doc *docs.Document) []bodyParagraph {
	out := []bodyParagraph{}
	if doc.Body != nil {
		for _, el := range doc.Body.Content {
			if el.Paragraph != nil {
				text, _ := docsParagraphText(el.Paragraph)
				out = append(out, bodyParagraph{element: el, text: text})
			}
		}
	}
	return out
}

func bodyTables(doc *docs.Document) []*docs.StructuralElement {
	out := []*docs.StructuralElement{}
	if doc.Body != nil {
		for _, el := range doc.Body.Content {
			if el.Table != nil {
				out = append(out, el)
			}
		}
	}
	return out
}

// replaceableTexts covers every place replaceAllText can reach: body and tables, then headers, footers and footnotes.
func replaceableTexts(doc *docs.Document) (body, other []string) {
	var add func(content []*docs.StructuralElement, to *[]string)
	add = func(content []*docs.StructuralElement, to *[]string) {
		for _, el := range content {
			if el.Paragraph != nil {
				text, _ := docsParagraphText(el.Paragraph)
				*to = append(*to, text)
			}
			if el.Table != nil {
				for _, row := range el.Table.TableRows {
					for _, cell := range row.TableCells {
						add(cell.Content, to)
					}
				}
			}
		}
	}
	if doc.Body != nil {
		add(doc.Body.Content, &body)
	}
	for _, header := range doc.Headers {
		add(header.Content, &other)
	}
	for _, footer := range doc.Footers {
		add(footer.Content, &other)
	}
	for _, footnote := range doc.Footnotes {
		add(footnote.Content, &other)
	}
	return body, other
}

func fold(text string, matchCase bool) string {
	if matchCase {
		return text
	}
	return strings.ToLower(text)
}

func countFind(texts []string, find string, matchCase bool) int {
	n := 0
	for _, text := range texts {
		n += strings.Count(fold(text, matchCase), fold(find, matchCase))
	}
	return n
}

func replaceFind(texts []string, in *actions.DocsReplaceAllInput) []string {
	out := make([]string, len(texts))
	for i, text := range texts {
		if in.MatchCase {
			out[i] = strings.ReplaceAll(text, in.Find, in.Replace)
		} else {
			out[i] = regexp.MustCompile("(?i)"+regexp.QuoteMeta(in.Find)).ReplaceAllLiteralString(text, in.Replace)
		}
	}
	return out
}

func (c *Clients) revisioned(ctx context.Context, id string) (*docs.Document, error) {
	doc, err := c.docsDocument(ctx, id)
	if err != nil {
		return nil, err
	}
	if doc.RevisionId == "" {
		return nil, errors.New("this document reports no revision ID, so a preconditioned write is not possible")
	}
	return doc, nil
}

type docsAnchorSnapshot struct {
	StartIndex int64  `json:"start_index"`
	EndIndex   int64  `json:"end_index"`
	Text       string `json:"text"`
	Style      string `json:"style"`
	List       string `json:"list"`
}

type docsInsertBefore struct {
	RevisionID string             `json:"revision_id"`
	Anchor     docsAnchorSnapshot `json:"anchor"`
	Following  string             `json:"following_text"`
}

func anchorOf(doc *docs.Document, at actions.DocsAnchor) (bodyParagraph, string, error) {
	paragraphs := bodyParagraphs(doc)
	if len(paragraphs) == 0 {
		return bodyParagraph{}, "", errors.New("the document has no body paragraph to anchor on")
	}
	if at.End {
		return paragraphs[len(paragraphs)-1], "end", nil
	}
	matches := []bodyParagraph{}
	for _, p := range paragraphs {
		if p.text == at.AfterText {
			matches = append(matches, p)
		}
	}
	if len(matches) != 1 {
		return bodyParagraph{}, "", fmt.Errorf("after_text matches %d body paragraphs; it must match exactly one", len(matches))
	}
	return matches[0], "after_text", nil
}

func (c *Clients) DocsPreviewInsert(ctx context.Context, in *actions.DocsInsertInput) (actions.DocsPlan, map[string]any, error) {
	if err := in.Validate(); err != nil {
		return actions.DocsPlan{}, nil, err
	}
	doc, err := c.revisioned(ctx, in.DocumentID)
	if err != nil {
		return actions.DocsPlan{}, nil, err
	}
	anchor, where, err := anchorOf(doc, in.At)
	if err != nil {
		return actions.DocsPlan{}, nil, err
	}
	following := ""
	for i, p := range bodyParagraphs(doc) {
		if p.element == anchor.element && i+1 < len(bodyParagraphs(doc)) {
			following = bodyParagraphs(doc)[i+1].text
		}
	}
	before := docsInsertBefore{RevisionID: doc.RevisionId, Anchor: docsAnchorSnapshot{StartIndex: anchor.element.StartIndex, EndIndex: anchor.element.EndIndex, Text: anchor.text, Style: docsParagraphStyle(anchor.element.Paragraph), List: docsListKind(doc, anchor.element.Paragraph)}, Following: following}
	raw, _ := json.Marshal(before)
	plan := actions.DocsPlan{DocumentID: in.DocumentID, Title: doc.Title, RevisionID: doc.RevisionId, Before: raw, Insert: in}
	anchorText, _ := capped(anchor.text, 200)
	return plan, map[string]any{"document_id": in.DocumentID, "title": doc.Title, "anchor": where, "anchor_text": anchorText, "anchor_style": before.Anchor.Style, "anchor_list": before.Anchor.List, "paragraphs_inserted": len(in.Paragraphs), "paragraphs": in.Paragraphs}, nil
}

type insertedSpan struct {
	start, textStart, end int64
	para                  actions.DocsParagraph
}

func docsTextStyle(style *actions.DocsTextStyle) (*docs.TextStyle, string) {
	out := &docs.TextStyle{}
	var fields []string
	for flag, name := range map[*bool]string{style.Bold: "bold", style.Italic: "italic", style.Underline: "underline", style.Strikethrough: "strikethrough"} {
		if flag != nil {
			fields = append(fields, name)
		}
	}
	out.Bold, out.Italic, out.Underline, out.Strikethrough = style.Bold != nil && *style.Bold, style.Italic != nil && *style.Italic, style.Underline != nil && *style.Underline, style.Strikethrough != nil && *style.Strikethrough
	if style.FontSize != 0 {
		out.FontSize, fields = &docs.Dimension{Magnitude: float64(style.FontSize), Unit: "PT"}, append(fields, "fontSize")
	}
	if style.TextColor != "" {
		out.ForegroundColor, fields = &docs.OptionalColor{Color: docsColor(style.TextColor)}, append(fields, "foregroundColor.color.rgbColor")
	}
	if style.BackgroundColor != "" {
		out.BackgroundColor, fields = &docs.OptionalColor{Color: docsColor(style.BackgroundColor)}, append(fields, "backgroundColor.color.rgbColor")
	}
	if style.SmallCaps != nil {
		out.SmallCaps, fields = *style.SmallCaps, append(fields, "smallCaps")
	}
	if style.FontFamily != "" {
		out.WeightedFontFamily, fields = &docs.WeightedFontFamily{FontFamily: style.FontFamily}, append(fields, "weightedFontFamily.fontFamily")
	}
	sortStrings(fields)
	return out, strings.Join(fields, ",")
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func rgbHex(c *docs.RgbColor) string {
	return fmt.Sprintf("#%02X%02X%02X", int(c.Red*255+0.5), int(c.Green*255+0.5), int(c.Blue*255+0.5))
}

func docsColor(hex string) *docs.Color {
	var r, g, b int
	fmt.Sscanf(strings.ToUpper(hex), "#%02X%02X%02X", &r, &g, &b)
	return &docs.Color{RgbColor: &docs.RgbColor{Red: float64(r) / 255, Green: float64(g) / 255, Blue: float64(b) / 255}}
}

func colorClose(c *docs.Color, hex string) bool {
	want := docsColor(hex).RgbColor
	return c != nil && c.RgbColor != nil && abs64(c.RgbColor.Red-want.Red) < 0.004 && abs64(c.RgbColor.Green-want.Green) < 0.004 && abs64(c.RgbColor.Blue-want.Blue) < 0.004
}

func abs64(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func insertRequests(doc *docs.Document, anchor bodyParagraph, in *actions.DocsInsertInput) ([]*docs.Request, []insertedSpan) {
	anchorIsList := docsListKind(doc, anchor.element.Paragraph) != ""
	texts := make([]string, len(in.Paragraphs))
	for i := range in.Paragraphs {
		texts[i] = in.Paragraphs[i].Text
	}
	// A paragraph's terminating newline carries its style, so new paragraphs are inserted before the anchor's.
	requests := []*docs.Request{{InsertText: &docs.InsertTextRequest{Location: &docs.Location{Index: anchor.element.EndIndex - 1}, Text: "\n" + strings.Join(texts, "\n")}}}
	spans := []insertedSpan{}
	var offset int64
	for i := range in.Paragraphs {
		para := in.Paragraphs[i]
		start := anchor.element.EndIndex + offset
		end := start + u16(para.Text) + 1
		offset += u16(para.Text) + 1
		spans = append(spans, insertedSpan{start: start, textStart: start, end: end, para: para})
		r := &docs.Range{StartIndex: start, EndIndex: end}
		switch para.Style {
		case "BULLET", "NUMBERED":
			preset := bulletsPreset
			if para.Style == "NUMBERED" {
				preset = numberedPreset
			}
			requests = append(requests, &docs.Request{UpdateParagraphStyle: &docs.UpdateParagraphStyleRequest{Range: r, ParagraphStyle: &docs.ParagraphStyle{NamedStyleType: "NORMAL_TEXT"}, Fields: "namedStyleType"}}, &docs.Request{CreateParagraphBullets: &docs.CreateParagraphBulletsRequest{Range: r, BulletPreset: preset}})
		default:
			if anchorIsList {
				requests = append(requests, &docs.Request{DeleteParagraphBullets: &docs.DeleteParagraphBulletsRequest{Range: r}})
			}
			requests = append(requests, &docs.Request{UpdateParagraphStyle: &docs.UpdateParagraphStyleRequest{Range: r, ParagraphStyle: &docs.ParagraphStyle{NamedStyleType: para.Style}, Fields: "namedStyleType"}})
		}
		if para.Format != nil {
			style, fields := docsTextStyle(para.Format)
			requests = append(requests, &docs.Request{UpdateTextStyle: &docs.UpdateTextStyleRequest{Range: &docs.Range{StartIndex: start, EndIndex: start + u16(para.Text)}, TextStyle: style, Fields: fields}})
		}

		if para.Paragraph != nil {
			style, fields := docsParagraphStyleRequest(para.Paragraph)
			requests = append(requests, &docs.Request{UpdateParagraphStyle: &docs.UpdateParagraphStyleRequest{Range: r, ParagraphStyle: style, Fields: fields}})
		}
	}
	return requests, spans
}

func paragraphAt(doc *docs.Document, start int64) (bodyParagraph, bool) {
	for _, p := range bodyParagraphs(doc) {
		if p.element.StartIndex == start {
			return p, true
		}
	}
	return bodyParagraph{}, false
}

func textStyleHolds(run *docs.TextStyle, want *actions.DocsTextStyle) bool {
	if run == nil {
		return false
	}
	if want.SmallCaps != nil && run.SmallCaps != *want.SmallCaps {
		return false
	}
	for flag, value := range map[*bool]*bool{want.Bold: &run.Bold, want.Italic: &run.Italic, want.Underline: &run.Underline, want.Strikethrough: &run.Strikethrough} {
		if flag != nil && *flag != *value {
			return false
		}
	}
	if want.FontSize != 0 && (run.FontSize == nil || run.FontSize.Magnitude != float64(want.FontSize)) {
		return false
	}
	if want.TextColor != "" && (run.ForegroundColor == nil || !colorClose(run.ForegroundColor.Color, want.TextColor)) {
		return false
	}
	if want.BackgroundColor != "" && (run.BackgroundColor == nil || !colorClose(run.BackgroundColor.Color, want.BackgroundColor)) {
		return false
	}
	return want.FontFamily == "" || run.WeightedFontFamily != nil && run.WeightedFontFamily.FontFamily == want.FontFamily
}

func rangeHoldsStyle(p *docs.Paragraph, from, to int64, want *actions.DocsTextStyle) bool {
	seen := false
	for _, el := range p.Elements {
		if el.TextRun == nil || el.EndIndex <= from || el.StartIndex >= to {
			continue
		}
		seen = true
		if !textStyleHolds(el.TextRun.TextStyle, want) {
			return false
		}
	}
	return seen
}

func paragraphHolds(doc *docs.Document, p *docs.Paragraph, para actions.DocsParagraph) bool {
	if para.Style == "BULLET" || para.Style == "NUMBERED" {
		return docsListKind(doc, p) == strings.ToLower(para.Style)
	}
	return p.Bullet == nil && docsParagraphStyle(p) == para.Style
}

func (c *Clients) DocsPerform(ctx context.Context, p plans.Plan) (json.RawMessage, error) {
	var plan actions.DocsPlan
	if json.Unmarshal(p.Scope.Payload, &plan) != nil || plan.Validate(p.Scope.Action) != nil {
		return nil, errors.New("invalid Docs snapshot")
	}
	switch p.Scope.Action {
	case "docs.insert":
		return c.docsInsert(ctx, plan)
	case "docs.replace-all":
		return c.docsReplaceAll(ctx, plan)
	case "docs.format":
		return c.docsFormat(ctx, plan)
	case "docs.add-table-rows":
		return c.docsAddTableRows(ctx, plan)
	case "docs.layout":
		return c.docsLayout(ctx, plan)
	case "docs.create":
		return c.docsCreate(ctx, plan.Create)
	}
	return nil, errors.New("unsupported Docs action")
}

func (c *Clients) update(ctx context.Context, documentID, revision string, requests []*docs.Request) error {
	_, err := c.docs.Documents.BatchUpdate(documentID, &docs.BatchUpdateDocumentRequest{Requests: requests, WriteControl: &docs.WriteControl{RequiredRevisionId: revision}}).Context(ctx).Do()
	return err
}

func (c *Clients) docsInsert(ctx context.Context, plan actions.DocsPlan) (json.RawMessage, error) {
	in := plan.Insert
	var before docsInsertBefore
	if json.Unmarshal(plan.Before, &before) != nil {
		return nil, errors.New("invalid insert snapshot")
	}
	doc, err := c.docsDocument(ctx, in.DocumentID)
	if err != nil {
		return nil, err
	}
	if doc.RevisionId != plan.RevisionID {
		return nil, refuse("the document changed since the preview")
	}
	anchor, _, err := anchorOf(doc, in.At)
	if err != nil || anchor.element.StartIndex != before.Anchor.StartIndex || anchor.element.EndIndex != before.Anchor.EndIndex || anchor.text != before.Anchor.Text {
		return nil, refuse("the anchor paragraph moved or changed since the preview")
	}
	requests, spans := insertRequests(doc, anchor, in)
	if err = c.update(ctx, in.DocumentID, plan.RevisionID, requests); err != nil {
		return nil, writeFailure("insert", err)
	}
	after, err := c.docsDocument(ctx, in.DocumentID)
	if err != nil {
		return nil, unverified("document read-back failed")
	}
	for _, span := range spans {
		p, ok := paragraphAt(after, span.start)
		if !ok || p.text != span.para.Text || !paragraphHolds(after, p.element.Paragraph, span.para) || !paragraphHoldsStyle(p.element.Paragraph, span.para.Paragraph) {
			return nil, unverified("an inserted paragraph does not read back with its text and style")
		}
		if span.para.Format != nil && !rangeHoldsStyle(p.element.Paragraph, span.textStart, span.textStart+u16(span.para.Text), span.para.Format) {
			return nil, unverified("an inserted paragraph does not read back with its text style")
		}
	}
	return json.Marshal(map[string]any{"document_id": in.DocumentID, "paragraphs_inserted": len(in.Paragraphs), "revision_id": after.RevisionId, "verified": true})
}

type docsReplaceBefore struct {
	RevisionID  string   `json:"revision_id"`
	Occurrences int      `json:"occurrences"`
	InBody      int      `json:"in_body"`
	Samples     []string `json:"samples"`
}

func (c *Clients) DocsPreviewReplaceAll(ctx context.Context, in *actions.DocsReplaceAllInput) (actions.DocsPlan, map[string]any, error) {
	if err := in.Validate(); err != nil {
		return actions.DocsPlan{}, nil, err
	}
	doc, err := c.revisioned(ctx, in.DocumentID)
	if err != nil {
		return actions.DocsPlan{}, nil, err
	}
	body, other := replaceableTexts(doc)
	inBody, total := countFind(body, in.Find, in.MatchCase), countFind(append(body, other...), in.Find, in.MatchCase)
	if total == 0 || total > actions.DocsReplaceMaxFound {
		return actions.DocsPlan{}, nil, fmt.Errorf("find occurs %d times in the document; replace-all needs 1-100 occurrences", total)
	}
	samples := []string{}
	for _, text := range append(body, other...) {
		if countFind([]string{text}, in.Find, in.MatchCase) > 0 && len(samples) < 5 {
			sample, _ := capped(text, 200)
			samples = append(samples, sample)
		}
	}
	before := docsReplaceBefore{RevisionID: doc.RevisionId, Occurrences: total, InBody: inBody, Samples: samples}
	raw, _ := json.Marshal(before)
	plan := actions.DocsPlan{DocumentID: in.DocumentID, Title: doc.Title, RevisionID: doc.RevisionId, Before: raw, ReplaceAll: in}
	return plan, map[string]any{"document_id": in.DocumentID, "title": doc.Title, "find": in.Find, "replace": in.Replace, "match_case": in.MatchCase, "occurrences": total, "in_body": inBody, "in_headers_footers_footnotes": total - inBody, "samples": samples}, nil
}

func (c *Clients) docsReplaceAll(ctx context.Context, plan actions.DocsPlan) (json.RawMessage, error) {
	in := plan.ReplaceAll
	var before docsReplaceBefore
	if json.Unmarshal(plan.Before, &before) != nil {
		return nil, errors.New("invalid replace-all snapshot")
	}
	doc, err := c.docsDocument(ctx, in.DocumentID)
	if err != nil {
		return nil, err
	}
	if doc.RevisionId != plan.RevisionID {
		return nil, refuse("the document changed since the preview")
	}
	body, other := replaceableTexts(doc)
	if countFind(append(body, other...), in.Find, in.MatchCase) != before.Occurrences {
		return nil, refuse("the number of occurrences changed since the preview")
	}
	response, err := c.docs.Documents.BatchUpdate(in.DocumentID, &docs.BatchUpdateDocumentRequest{Requests: []*docs.Request{{ReplaceAllText: &docs.ReplaceAllTextRequest{ContainsText: &docs.SubstringMatchCriteria{Text: in.Find, MatchCase: in.MatchCase}, ReplaceText: in.Replace}}}, WriteControl: &docs.WriteControl{RequiredRevisionId: plan.RevisionID}}).Context(ctx).Do()
	if err != nil {
		return nil, writeFailure("replace-all", err)
	}
	changed := int64(-1)
	if len(response.Replies) == 1 && response.Replies[0].ReplaceAllText != nil {
		changed = response.Replies[0].ReplaceAllText.OccurrencesChanged
	}
	after, err := c.docsDocument(ctx, in.DocumentID)
	if err != nil {
		return nil, unverified(fmt.Sprintf("Google reported %d replacements; document read-back failed", changed))
	}
	body, other = replaceableTexts(after)
	expected := countFind(replaceFind(replaceableTextsBefore(doc), in), in.Find, in.MatchCase)
	if changed != int64(before.Occurrences) || countFind(append(body, other...), in.Find, in.MatchCase) != expected {
		return nil, unverified(fmt.Sprintf("Google reported %d replacements for %d planned occurrences; read-back differs", changed, before.Occurrences))
	}
	return json.Marshal(map[string]any{"document_id": in.DocumentID, "occurrences_replaced": before.Occurrences, "revision_id": after.RevisionId, "verified": true})
}

func replaceableTextsBefore(doc *docs.Document) []string {
	body, other := replaceableTexts(doc)
	return append(body, other...)
}

type docsTargetBefore struct {
	StartIndex      int64   `json:"start_index"`
	Text            string  `json:"text"`
	Offset          int64   `json:"substring_offset"`
	Length          int64   `json:"substring_length"`
	Style           string  `json:"style"`
	List            string  `json:"list"`
	Alignment       string  `json:"alignment"`
	LineSpacing     float64 `json:"line_spacing"`
	SpaceAbove      float64 `json:"space_above"`
	SpaceBelow      float64 `json:"space_below"`
	IndentStart     float64 `json:"indent_start"`
	IndentFirstLine float64 `json:"indent_first_line"`
	BorderBottom    string  `json:"border_bottom"`
	PageBreakBefore bool    `json:"page_break_before"`
	Runs            string  `json:"runs"`
}

type docsFormatBefore struct {
	RevisionID string             `json:"revision_id"`
	Targets    []docsTargetBefore `json:"targets"`
}

func runSignature(p *docs.Paragraph, from, to int64) string {
	parts := []string{}
	for _, el := range p.Elements {
		if el.TextRun != nil && el.EndIndex > from && el.StartIndex < to {
			s := el.TextRun.TextStyle
			sig := "b0,i0,u0,s0,sc0,fs0,tc-,bc-,ff-"
			if s != nil {
				text, background, family := "-", "-", "-"
				if s.ForegroundColor != nil && s.ForegroundColor.Color != nil && s.ForegroundColor.Color.RgbColor != nil {
					text = rgbHex(s.ForegroundColor.Color.RgbColor)
				}
				if s.BackgroundColor != nil && s.BackgroundColor.Color != nil && s.BackgroundColor.Color.RgbColor != nil {
					background = rgbHex(s.BackgroundColor.Color.RgbColor)
				}
				if s.WeightedFontFamily != nil {
					family = s.WeightedFontFamily.FontFamily
				}
				size := int64(0)
				if s.FontSize != nil {
					size = int64(s.FontSize.Magnitude)
				}
				sig = fmt.Sprintf("b%d,i%d,u%d,s%d,sc%d,fs%d,tc%s,bc%s,ff%s", boolBit(s.Bold), boolBit(s.Italic), boolBit(s.Underline), boolBit(s.Strikethrough), boolBit(s.SmallCaps), size, text, background, family)
			}
			parts = append(parts, sig)
		}
	}
	return strings.Join(parts, ";")
}

func boolBit(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (c *Clients) DocsPreviewFormat(ctx context.Context, in *actions.DocsFormatInput) (actions.DocsPlan, map[string]any, error) {
	if err := in.Validate(); err != nil {
		return actions.DocsPlan{}, nil, err
	}
	doc, err := c.revisioned(ctx, in.DocumentID)
	if err != nil {
		return actions.DocsPlan{}, nil, err
	}
	targets, err := resolveFormatTargets(doc, in)
	if err != nil {
		return actions.DocsPlan{}, nil, err
	}
	raw, _ := json.Marshal(docsFormatBefore{RevisionID: doc.RevisionId, Targets: targets})
	plan := actions.DocsPlan{DocumentID: in.DocumentID, Title: doc.Title, RevisionID: doc.RevisionId, Before: raw, Format: in}
	return plan, map[string]any{"document_id": in.DocumentID, "title": doc.Title, "targets": in.Targets, "resolved": targets}, nil
}

func resolveFormatTargets(doc *docs.Document, in *actions.DocsFormatInput) ([]docsTargetBefore, error) {
	paragraphs := bodyParagraphs(doc)
	out := []docsTargetBefore{}
	for _, target := range in.Targets {
		matches := []bodyParagraph{}
		for _, p := range paragraphs {
			if p.text == target.Paragraph {
				matches = append(matches, p)
			}
		}
		if len(matches) != 1 {
			return nil, fmt.Errorf("a target paragraph matches %d body paragraphs; it must match exactly one", len(matches))
		}
		p := matches[0].element
		t := docsTargetBefore{StartIndex: p.StartIndex, Text: matches[0].text, Style: docsParagraphStyle(p.Paragraph), List: docsListKind(doc, p.Paragraph)}
		if ps := p.Paragraph.ParagraphStyle; ps != nil {
			t.Alignment = ps.Alignment
			t.LineSpacing = ps.LineSpacing
			if ps.SpaceAbove != nil {
				t.SpaceAbove = ps.SpaceAbove.Magnitude
			}
			if ps.SpaceBelow != nil {
				t.SpaceBelow = ps.SpaceBelow.Magnitude
			}
			if ps.IndentStart != nil {
				t.IndentStart = ps.IndentStart.Magnitude
			}
			if ps.IndentFirstLine != nil {
				t.IndentFirstLine = ps.IndentFirstLine.Magnitude
			}
			if ps.BorderBottom != nil && ps.BorderBottom.Color != nil && ps.BorderBottom.Color.Color != nil {
				t.BorderBottom = rgbHex(ps.BorderBottom.Color.Color.RgbColor)
			}
			t.PageBreakBefore = ps.PageBreakBefore
		}
		from, to := p.StartIndex, p.EndIndex-1
		if target.Substring != "" {
			textOnly := true
			for _, el := range p.Paragraph.Elements {
				if el.TextRun == nil && el.EndIndex > el.StartIndex {
					textOnly = false
				}
			}
			index := strings.Index(matches[0].text, target.Substring)
			if !textOnly {
				return nil, errors.New("a substring target needs a paragraph made of text only; remove images or other objects from the paragraph or format it whole")
			}
			t.Offset, t.Length = u16(matches[0].text[:index]), u16(target.Substring)
			from, to = p.StartIndex+t.Offset, p.StartIndex+t.Offset+t.Length
		}
		t.Runs = runSignature(p.Paragraph, from, to)
		out = append(out, t)
	}
	return out, nil
}

func (c *Clients) docsFormat(ctx context.Context, plan actions.DocsPlan) (json.RawMessage, error) {
	in := plan.Format
	var before docsFormatBefore
	if json.Unmarshal(plan.Before, &before) != nil {
		return nil, errors.New("invalid format snapshot")
	}
	doc, err := c.docsDocument(ctx, in.DocumentID)
	if err != nil {
		return nil, err
	}
	if doc.RevisionId != plan.RevisionID {
		return nil, refuse("the document changed since the preview")
	}
	targets, err := resolveFormatTargets(doc, in)
	if err != nil {
		return nil, refuse(err.Error())
	}
	current, _ := json.Marshal(docsFormatBefore{RevisionID: doc.RevisionId, Targets: targets})
	if !compactEqual(current, plan.Before) {
		return nil, refuse("a target paragraph or its formatting changed since the preview")
	}
	requests := []*docs.Request{}
	for i, target := range in.Targets {
		t := targets[i]
		r := &docs.Range{StartIndex: t.StartIndex, EndIndex: t.StartIndex + u16(t.Text) + 1}
		if ps := target.ParagraphStyle; ps != nil {
			switch ps.NamedStyle {
			case "BULLET", "NUMBERED":
				preset := bulletsPreset
				if ps.NamedStyle == "NUMBERED" {
					preset = numberedPreset
				}
				requests = append(requests, &docs.Request{UpdateParagraphStyle: &docs.UpdateParagraphStyleRequest{Range: r, ParagraphStyle: &docs.ParagraphStyle{NamedStyleType: "NORMAL_TEXT"}, Fields: "namedStyleType"}}, &docs.Request{CreateParagraphBullets: &docs.CreateParagraphBulletsRequest{Range: r, BulletPreset: preset}})
			default:
				if t.List != "" {
					requests = append(requests, &docs.Request{DeleteParagraphBullets: &docs.DeleteParagraphBulletsRequest{Range: r}})
				}
				if ps.NamedStyle != "" {
					requests = append(requests, &docs.Request{UpdateParagraphStyle: &docs.UpdateParagraphStyleRequest{Range: r, ParagraphStyle: &docs.ParagraphStyle{NamedStyleType: ps.NamedStyle}, Fields: "namedStyleType"}})
				}
			}
			if style, fields := docsParagraphStyleRequest(ps); fields != "" {
				requests = append(requests, &docs.Request{UpdateParagraphStyle: &docs.UpdateParagraphStyleRequest{Range: r, ParagraphStyle: style, Fields: fields}})
			}
		}
		if target.Text != nil {
			style, fields := docsTextStyle(target.Text)
			from, to := t.StartIndex, t.StartIndex+u16(t.Text)
			if target.Substring != "" {
				from, to = t.StartIndex+t.Offset, t.StartIndex+t.Offset+t.Length
			}
			requests = append(requests, &docs.Request{UpdateTextStyle: &docs.UpdateTextStyleRequest{Range: &docs.Range{StartIndex: from, EndIndex: to}, TextStyle: style, Fields: fields}})
		}
	}
	if err = c.update(ctx, in.DocumentID, plan.RevisionID, requests); err != nil {
		return nil, writeFailure("format", err)
	}
	after, err := c.docsDocument(ctx, in.DocumentID)
	if err != nil {
		return nil, unverified("document read-back failed")
	}
	for i, target := range in.Targets {
		t := targets[i]
		p, ok := paragraphAt(after, t.StartIndex)
		if !ok || p.text != t.Text {
			return nil, unverified("a target paragraph does not read back at its position")
		}
		if ps := target.ParagraphStyle; ps != nil {
			list := docsListKind(after, p.element.Paragraph)
			switch ps.NamedStyle {
			case "BULLET", "NUMBERED":
				if list != strings.ToLower(ps.NamedStyle) {
					return nil, unverified("a paragraph does not read back as a list")
				}
			default:
				if ps.NamedStyle != "" && (list != "" || docsParagraphStyle(p.element.Paragraph) != ps.NamedStyle) {
					return nil, unverified("a paragraph does not read back with its planned style")
				}
			}
			if !paragraphHoldsStyle(p.element.Paragraph, ps) {
				return nil, unverified("a paragraph does not read back with its planned paragraph style")
			}
		}
		if target.Text != nil {
			from, to := t.StartIndex, t.StartIndex+u16(t.Text)
			if target.Substring != "" {
				from, to = t.StartIndex+t.Offset, t.StartIndex+t.Offset+t.Length
			}
			if !rangeHoldsStyle(p.element.Paragraph, from, to, target.Text) {
				return nil, unverified("a text range does not read back with its planned style")
			}
		}
	}
	return json.Marshal(map[string]any{"document_id": in.DocumentID, "targets_formatted": len(in.Targets), "revision_id": after.RevisionId, "verified": true})
}

type docsTableBefore struct {
	RevisionID string `json:"revision_id"`
	TableIndex int    `json:"table_index"`
	StartIndex int64  `json:"start_index"`
	FirstCell  string `json:"first_cell"`
	Rows       int    `json:"rows"`
	Columns    int    `json:"columns"`
}

func (c *Clients) DocsPreviewAddTableRows(ctx context.Context, in *actions.DocsAddTableRowsInput) (actions.DocsPlan, map[string]any, error) {
	if err := in.Validate(); err != nil {
		return actions.DocsPlan{}, nil, err
	}
	doc, err := c.revisioned(ctx, in.DocumentID)
	if err != nil {
		return actions.DocsPlan{}, nil, err
	}
	before, err := resolveTable(doc, in.Table)
	if err != nil {
		return actions.DocsPlan{}, nil, err
	}
	for i, row := range in.Values {
		if len(row) > before.Columns {
			return actions.DocsPlan{}, nil, fmt.Errorf("row %d has %d cells but the table has %d columns", i+1, len(row), before.Columns)
		}
		for len(in.Values[i]) < before.Columns {
			in.Values[i] = append(in.Values[i], "")
		}
	}
	before.RevisionID = doc.RevisionId
	raw, _ := json.Marshal(before)
	plan := actions.DocsPlan{DocumentID: in.DocumentID, Title: doc.Title, RevisionID: doc.RevisionId, Before: raw, AddTableRows: in}
	return plan, map[string]any{"document_id": in.DocumentID, "title": doc.Title, "table_first_cell": in.Table, "table_rows": before.Rows, "columns": before.Columns, "rows_added": len(in.Values), "values": in.Values}, nil
}

func resolveTable(doc *docs.Document, firstCell string) (docsTableBefore, error) {
	var out docsTableBefore
	found := -1
	for i, el := range bodyTables(doc) {
		if rows := docsTableRows(el.Table); len(rows) > 0 && len(rows[0]) > 0 && rows[0][0] == firstCell {
			if found >= 0 {
				return out, errors.New("the first cell text matches more than one table; use a unique first cell")
			}
			found = i
			out = docsTableBefore{TableIndex: i, StartIndex: el.StartIndex, FirstCell: firstCell, Rows: len(el.Table.TableRows), Columns: len(el.Table.TableRows[0].TableCells)}
		}
	}
	if found < 0 {
		return out, errors.New("no table starts with that first cell text")
	}
	return out, nil
}

func (c *Clients) docsAddTableRows(ctx context.Context, plan actions.DocsPlan) (json.RawMessage, error) {
	in := plan.AddTableRows
	var before docsTableBefore
	if json.Unmarshal(plan.Before, &before) != nil {
		return nil, errors.New("invalid table snapshot")
	}
	doc, err := c.docsDocument(ctx, in.DocumentID)
	if err != nil {
		return nil, err
	}
	if doc.RevisionId != plan.RevisionID {
		return nil, refuse("the document changed since the preview")
	}
	current, err := resolveTable(doc, in.Table)
	if err != nil || current.TableIndex != before.TableIndex || current.StartIndex != before.StartIndex || current.Rows != before.Rows || current.Columns != before.Columns {
		return nil, refuse("the table changed since the preview")
	}
	requests := []*docs.Request{}
	for k := 0; k < len(in.Values); k++ {
		requests = append(requests, &docs.Request{InsertTableRow: &docs.InsertTableRowRequest{InsertBelow: true, TableCellLocation: &docs.TableCellLocation{RowIndex: int64(before.Rows - 1 + k), ColumnIndex: int64(before.Columns - 1), TableStartLocation: &docs.Location{Index: before.StartIndex}}}})
	}
	if err = c.update(ctx, in.DocumentID, plan.RevisionID, requests); err != nil {
		return nil, writeFailure("table row insert", err)
	}
	middle, err := c.docsDocument(ctx, in.DocumentID)
	if err != nil || middle.RevisionId == "" || len(bodyTables(middle)) <= before.TableIndex {
		return nil, unverified("rows were inserted but the document could not be read back to fill them")
	}
	rows := bodyTables(middle)[before.TableIndex].Table.TableRows
	if len(rows) != before.Rows+len(in.Values) {
		return nil, unverified("rows were inserted but the table does not read back with the planned row count")
	}
	fill, shifted := []*docs.Request{}, int64(0)
	for k, values := range in.Values {
		for j, value := range values {
			if value == "" {
				continue
			}
			cell := rows[before.Rows+k].TableCells[j]
			fill = append(fill, &docs.Request{InsertText: &docs.InsertTextRequest{Location: &docs.Location{Index: cell.StartIndex + shifted}, Text: value}})
			shifted += u16(value)
		}
	}
	if len(fill) > 0 {
		if err = c.update(ctx, in.DocumentID, middle.RevisionId, fill); err != nil {
			return nil, unverified("rows were inserted but filling their cells failed; inspect the table")
		}
	}
	after, err := c.docsDocument(ctx, in.DocumentID)
	if err != nil {
		return nil, unverified("rows were inserted; document read-back failed")
	}
	rows = bodyTables(after)[before.TableIndex].Table.TableRows
	for k, values := range in.Values {
		if !sameValues([][]string{values}, [][]string{docsTableRows(bodyTables(after)[before.TableIndex].Table)[before.Rows+k]}) {
			return nil, unverified("an added row does not read back as planned")
		}
	}
	return json.Marshal(map[string]any{"document_id": in.DocumentID, "rows_added": len(in.Values), "table_rows": len(rows), "revision_id": after.RevisionId, "verified": true})
}
