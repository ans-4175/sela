package googleapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/plans"
)

// The builder below produces Docs JSON with UTF-16 indices, mirroring what Google returns.

type run struct {
	text   string
	bold   bool
	italic bool
	size   int64
	color  string
}

type para struct {
	text       string
	runs       []run
	style      string
	bullet     string
	listID     string
	align      string
	indent     float64
	spaceBelow float64
	border     string
	pageBreak  bool
}

type tableSpec struct {
	rows [][]string
}

type block struct {
	p *para
	t *tableSpec
}

func P(text string) block         { return block{p: &para{text: text, style: "NORMAL_TEXT"}} }
func PS(text, style string) block { return block{p: &para{text: text, style: style}} }
func PB(text, listID string) block {
	return block{p: &para{text: text, style: "NORMAL_TEXT", bullet: "bullet", listID: listID}}
}
func PR(runs []run) block      { return block{p: &para{runs: runs, style: "NORMAL_TEXT"}} }
func T(rows ...[]string) block { return block{t: &tableSpec{rows: rows}} }
func PF(text, align string, indent, spaceBelow float64, border string) block {
	return block{p: &para{text: text, style: "NORMAL_TEXT", align: align, indent: indent, spaceBelow: spaceBelow, border: border}}
}
func PP() block { return block{p: &para{text: "", style: "NORMAL_TEXT", pageBreak: true}} }

func paraText(p *para) string {
	if p.runs == nil {
		return p.text
	}
	s := ""
	for _, r := range p.runs {
		s += r.text
	}
	return s
}

func runJSON(r run, start int64, last bool) string {
	end := start + u16(r.text)
	if last {
		end++
	}
	style := map[string]any{}
	if r.bold {
		style["bold"] = true
	}
	if r.italic {
		style["italic"] = true
	}
	if r.size != 0 {
		style["fontSize"] = map[string]any{"magnitude": float64(r.size), "unit": "PT"}
	}
	if r.color != "" {
		c := docsColor(r.color).RgbColor
		style["foregroundColor"] = map[string]any{"color": map[string]any{"rgbColor": map[string]any{"red": c.Red, "green": c.Green, "blue": c.Blue}}}
	}
	content := r.text
	if last {
		content += "\n"
	}
	b, _ := json.Marshal(content)
	s, _ := json.Marshal(style)
	return `{"startIndex":` + itoa(start) + `,"endIndex":` + itoa(end) + `,"textRun":{"content":` + string(b) + `,"textStyle":` + string(s) + `}}`
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func paraJSON(p *para, start int64) (string, int64) {
	elements, cursor := []string{}, start
	if p.pageBreak {
		elements = append(elements, `{"startIndex":`+itoa(cursor)+`,"endIndex":`+itoa(cursor+1)+`,"pageBreak":{}}`)
		cursor++
	}
	if p.runs == nil {
		elements = append(elements, runJSON(run{text: p.text}, cursor, true))
		cursor += u16(p.text) + 1
	} else {
		for i, r := range p.runs {
			elements = append(elements, runJSON(r, cursor, i == len(p.runs)-1))
			cursor += u16(r.text)
			if i == len(p.runs)-1 {
				cursor++
			}
		}
	}
	extra, styleExtra := "", ""
	if p.bullet != "" {
		extra = `,"bullet":{"listId":"` + p.listID + `","nestingLevel":0}`
	}
	if p.align != "" || p.indent != 0 || p.spaceBelow != 0 || p.border != "" {
		paragraphStyle := ""
		if p.align != "" {
			paragraphStyle += `,"alignment":"` + p.align + `"`
		}
		if p.indent != 0 {
			paragraphStyle += `,"indentFirstLine":{"magnitude":` + ftoa(p.indent) + `,"unit":"PT"}`
		}
		if p.spaceBelow != 0 {
			paragraphStyle += `,"spaceBelow":{"magnitude":` + ftoa(p.spaceBelow) + `,"unit":"PT"}`
		}
		if p.border != "" {
			c := docsColor(p.border).RgbColor
			paragraphStyle += `,"borderBottom":{"color":{"color":{"rgbColor":{"red":` + ftoa(c.Red) + `,"green":` + ftoa(c.Green) + `,"blue":` + ftoa(c.Blue) + `}}},"width":{"magnitude":1,"unit":"PT"},"dashStyle":"SOLID","padding":{"magnitude":1,"unit":"PT"}}`
		}
		styleExtra = paragraphStyle
	}
	return `{"startIndex":` + itoa(start) + `,"endIndex":` + itoa(cursor) + `,"paragraph":{"elements":[` + strings.Join(elements, ",") + `],"paragraphStyle":{"namedStyleType":"` + p.style + `"` + styleExtra + `}` + extra + `}}`, cursor
}

func tableJSON(t *tableSpec, start int64) (string, int64) {
	rows := []string{}
	cursor := start
	for _, cells := range t.rows {
		cellJSON := []string{}
		for _, text := range cells {
			p, end := paraJSON(&para{text: text, style: "NORMAL_TEXT"}, cursor)
			cellJSON = append(cellJSON, `{"startIndex":`+itoa(cursor)+`,"endIndex":`+itoa(end)+`,"content":[`+p+`]}`)
			cursor = end
		}
		rows = append(rows, `{"startIndex":`+itoa(cursor-int64(len(cells)))+`,"endIndex":`+itoa(cursor)+`,"tableCells":[`+strings.Join(cellJSON, ",")+`]}`)
	}
	return `{"startIndex":` + itoa(start) + `,"endIndex":` + itoa(cursor) + `,"table":{"rows":` + itoa(int64(len(t.rows))) + `,"columns":` + itoa(int64(len(t.rows[0]))) + `,"tableRows":[` + strings.Join(rows, ",") + `]}}`, cursor
}

func docJSON(revision string, blocks ...block) string {
	content := []string{}
	cursor := int64(1)
	for _, b := range blocks {
		if b.p != nil {
			j, end := paraJSON(b.p, cursor)
			content, cursor = append(content, j), end
		} else {
			j, end := tableJSON(b.t, cursor)
			content, cursor = append(content, j), end
		}
	}
	return `{"documentId":"doc1","title":"Notulen","revisionId":"` + revision + `","body":{"content":[` + strings.Join(content, ",") + `],"endIndex":` + itoa(cursor) + `},"lists":{"list1":{"listProperties":{"nestingLevels":[{"glyphType":"GLYPH_TYPE_UNSPECIFIED"}]}},"list2":{"listProperties":{"nestingLevels":[{"glyphType":"DECIMAL_TEXT"}]}}}}`
}

type docsState struct {
	before      string
	after       []string
	batches     []map[string]any
	calls       int
	occurrences int64
}

func docsClient(t *testing.T, state *docsState) *Clients {
	t.Helper()
	c, err := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		state.calls++
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/documents/doc1":
			return reply(200, state.before), nil
		case r.Method == "POST" && r.URL.Path == "/v1/documents/doc1:batchUpdate":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			json.Unmarshal(raw, &body)
			state.batches = append(state.batches, body)
			if len(state.after) > 0 {
				state.before = state.after[0]
				state.after = state.after[1:]
			}
			return reply(200, `{"documentId":"doc1","replies":[{"replaceAllText":{"occurrencesChanged":`+itoa(state.occurrences)+`}}]}`), nil
		}
		return reply(404, `{}`), nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func planOf(t *testing.T, action string, payload any) plans.Plan {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return plans.Plan{Scope: plans.Scope{Action: action, Payload: raw}}
}

func TestDocViewDropsTheTerminatingNewlineOfEmptyParagraphs(t *testing.T) {
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(*http.Request) (*http.Response, error) {
		return reply(200, `{"documentId":"doc1","title":"Sela uji","revisionId":"r1","body":{"content":[{"startIndex":1,"endIndex":2,"paragraph":{"elements":[{"startIndex":1,"endIndex":2,"textRun":{"content":"\n"}}],"paragraphStyle":{"namedStyleType":"NORMAL_TEXT"}}}],"endIndex":2}}`), nil
	})})
	view, err := c.DocView(context.Background(), "doc1")
	if err != nil || len(view.Blocks) != 1 || view.Blocks[0].Text != "" || view.Characters != 0 {
		t.Fatal("empty paragraph text not normalized", view.Blocks, err)
	}
	plan, review, err := c.DocsPreviewInsert(context.Background(), &actions.DocsInsertInput{DocumentID: "doc1", At: actions.DocsAnchor{End: true}, Paragraphs: []actions.DocsParagraph{{Text: "x"}}})
	if err != nil || plan.RevisionID != "r1" || review["anchor"] != "end" {
		t.Fatal("empty document must anchor at its only paragraph", err, review)
	}
}

func sampleDoc() string {
	return docJSON("r1", PS("Judul", "HEADING_1"), P("Pembuka"), PB("poin", "list1"), T([]string{"a1", "b1"}, []string{"a2", "b2"}), P("Penutup"))
}

func TestDocsPreviewAndExecuteInsert(t *testing.T) {
	bold := flagBool(true)
	for _, tc := range []struct {
		name       string
		after      string
		at         actions.DocsAnchor
		paragraphs []actions.DocsParagraph
	}{
		{
			name: "end with styles",
			after: docJSON("r2", PS("Judul", "HEADING_1"), P("Pembuka"), PB("poin", "list1"), T([]string{"a1", "b1"}, []string{"a2", "b2"}), P("Penutup"),
				PS("Bagian", "HEADING_2"), PB("satu", "list1"), PR([]run{{text: "teks", bold: true, size: 12}})),
			at: actions.DocsAnchor{End: true},
			paragraphs: []actions.DocsParagraph{
				{Style: "HEADING_2", Text: "Bagian"},
				{Style: "BULLET", Text: "satu"},
				{Text: "teks", Format: &actions.DocsTextStyle{Bold: bold, FontSize: 12}},
			},
		},
		{
			name:  "after a list item drops the inherited bullet",
			after: docJSON("r2", PS("Judul", "HEADING_1"), P("Pembuka"), PB("poin", "list1"), P("lanjutan"), T([]string{"a1", "b1"}, []string{"a2", "b2"}), P("Penutup")),
			at:    actions.DocsAnchor{AfterText: "poin"},
			paragraphs: []actions.DocsParagraph{
				{Text: "lanjutan"},
			},
		},
	} {
		state := &docsState{before: sampleDoc(), after: []string{tc.after}}
		c := docsClient(t, state)
		plan, review, err := c.DocsPreviewInsert(context.Background(), &actions.DocsInsertInput{DocumentID: "doc1", At: tc.at, Paragraphs: tc.paragraphs})
		if err != nil || plan.RevisionID != "r1" || review["paragraphs_inserted"] != len(tc.paragraphs) {
			t.Fatal("insert preview", tc.name, err, review)
		}
		result, err := c.DocsPerform(context.Background(), planOf(t, "docs.insert", plan))
		var verified struct{ Verified bool }
		json.Unmarshal(result, &verified)
		if err != nil || !verified.Verified || len(state.batches) != 1 {
			t.Fatal("insert execute", tc.name, err, string(result))
		}
		requests := state.batches[0]["requests"].([]any)
		control := state.batches[0]["writeControl"].(map[string]any)
		if control["requiredRevisionId"] != "r1" {
			t.Fatal("write not bound to the previewed revision")
		}
		first := requests[0].(map[string]any)["insertText"].(map[string]any)
		index := first["location"].(map[string]any)["index"]
		if tc.at.End && index != float64(39) || !tc.at.End && index != float64(19) {
			t.Fatal("insert must happen before the anchor paragraph's newline", tc.name, first)
		}
		kinds := map[string]int{}
		for _, r := range requests {
			for k := range r.(map[string]any) {
				kinds[k]++
			}
		}
		if tc.at.End && (kinds["createParagraphBullets"] != 1 || kinds["updateTextStyle"] != 1 || kinds["deleteParagraphBullets"] != 0) || !tc.at.End && kinds["deleteParagraphBullets"] != 1 {
			t.Fatal("insert requests do not match the plan", tc.name, kinds)
		}
		for _, r := range requests {
			if bullets, ok := r.(map[string]any)["createParagraphBullets"].(map[string]any); ok && bullets["bulletPreset"] != "BULLET_DISC_CIRCLE_SQUARE" {
				t.Fatal("bullet preset must be one the API accepts", bullets["bulletPreset"])
			}
		}
	}
}

func flagBool(b bool) *bool { return &b }

func TestDocsInsertRefusesBeforeWriting(t *testing.T) {
	for _, tc := range []struct {
		name, before string
		at           actions.DocsAnchor
	}{
		{"revision changed", docJSON("r9", PS("Judul", "HEADING_1"), P("Pembuka"), PB("poin", "list1"), T([]string{"a1", "b1"}, []string{"a2", "b2"}), P("Penutup berubah")), actions.DocsAnchor{End: true}},
		{"anchor moved", docJSON("r1", PS("Judul", "HEADING_1"), P("Baru"), P("Pembuka"), PB("poin", "list1"), T([]string{"a1", "b1"}, []string{"a2", "b2"}), P("Penutup")), actions.DocsAnchor{AfterText: "poin"}},
	} {
		state := &docsState{before: sampleDoc()}
		c := docsClient(t, state)
		plan, _, err := c.DocsPreviewInsert(context.Background(), &actions.DocsInsertInput{DocumentID: "doc1", At: tc.at, Paragraphs: []actions.DocsParagraph{{Text: "x"}}})
		if err != nil {
			t.Fatal(tc.name, err)
		}
		state.before = tc.before
		_, err = c.DocsPerform(context.Background(), planOf(t, "docs.insert", plan))
		var refusal *plans.NothingWritten
		if err == nil || !errors.As(err, &refusal) || len(state.batches) != 0 {
			t.Fatal("stale insert reached the write", tc.name, err)
		}
	}
	state := &docsState{before: sampleDoc()}
	c := docsClient(t, state)
	for _, at := range []actions.DocsAnchor{{AfterText: "tidak ada"}, {End: false}} {
		if _, _, err := c.DocsPreviewInsert(context.Background(), &actions.DocsInsertInput{DocumentID: "doc1", At: at, Paragraphs: []actions.DocsParagraph{{Text: "x"}}}); err == nil {
			t.Fatal("bad anchor accepted", at)
		}
	}
	dup := &docsState{before: docJSON("r1", P("sama"), P("sama"))}
	if _, _, err := docsClient(t, dup).DocsPreviewInsert(context.Background(), &actions.DocsInsertInput{DocumentID: "doc1", At: actions.DocsAnchor{AfterText: "sama"}, Paragraphs: []actions.DocsParagraph{{Text: "x"}}}); err == nil || !strings.Contains(err.Error(), "matches 2") {
		t.Fatal("ambiguous anchor accepted", err)
	}
	noRevision := &docsState{before: strings.Replace(sampleDoc(), `"revisionId":"r1"`, `"revisionId":""`, 1)}
	if _, _, err := docsClient(t, noRevision).DocsPreviewInsert(context.Background(), &actions.DocsInsertInput{DocumentID: "doc1", At: actions.DocsAnchor{End: true}, Paragraphs: []actions.DocsParagraph{{Text: "x"}}}); err == nil || !strings.Contains(err.Error(), "no revision ID") {
		t.Fatal("document without revision accepted", err)
	}
}

func TestDocsPreviewAndExecuteReplaceAll(t *testing.T) {
	before := docJSON("r1", P("Satu frasa lama di sini"), P("tanpa"), T([]string{"frasa lama", "b"}, []string{"c", "d"}), P("frasa lama"))
	after := docJSON("r2", P("Satu frasa baru di sini"), P("tanpa"), T([]string{"frasa baru", "b"}, []string{"c", "d"}), P("frasa baru"))
	for _, tc := range []struct {
		name   string
		after  string
		report int64
		want   string
	}{
		{"verified", after, 3, ""},
		{"count differs", after, 2, "unverified"},
		{"read-back differs", docJSON("r2", P("Satu frasa lama di sini"), P("tanpa"), T([]string{"frasa baru", "b"}, []string{"c", "d"}), P("frasa baru")), 3, "unverified"},
	} {
		state := &docsState{before: before, after: []string{tc.after}, occurrences: tc.report}
		c := docsClient(t, state)
		in := &actions.DocsReplaceAllInput{DocumentID: "doc1", Find: "frasa lama", Replace: "frasa baru", MatchCase: true}
		plan, review, err := c.DocsPreviewReplaceAll(context.Background(), in)
		if err != nil || plan.RevisionID != "r1" || review["occurrences"] != 3 || review["in_body"] != 3 {
			t.Fatal("replace-all preview", tc.name, err, review)
		}
		_, err = c.DocsPerform(context.Background(), planOf(t, "docs.replace-all", plan))
		var unverified *plans.WrittenUnverified
		if tc.want == "" && err != nil || tc.want == "unverified" && !errors.As(err, &unverified) {
			t.Fatal("replace-all execute", tc.name, err)
		}
		if state.batches[0]["requests"].([]any)[0].(map[string]any)["replaceAllText"] == nil {
			t.Fatal("replace-all request missing")
		}
	}
	state := &docsState{before: strings.Replace(before, `"revisionId":"r1"`, `"revisionId":"r7"`, 1)}
	c := docsClient(t, state)
	if _, _, err := c.DocsPreviewReplaceAll(context.Background(), &actions.DocsReplaceAllInput{DocumentID: "doc1", Find: "tidak ada", Replace: "x"}); err == nil {
		t.Fatal("absent find accepted")
	}
}

func TestDocsPreviewAndExecuteFormat(t *testing.T) {
	runs := []run{{text: "satu "}, {text: "frasa", color: "#000000"}, {text: " di sini"}}
	before := docJSON("r1", PR(runs), P("Judul"), T([]string{"a", "b"}, []string{"c", "d"}), P("Akhir"))
	styled := []run{{text: "satu "}, {text: "frasa", italic: true, bold: true}, {text: " di sini"}}
	after := docJSON("r2", PR(styled), PS("Judul", "TITLE"), T([]string{"a", "b"}, []string{"c", "d"}), P("Akhir"))
	state := &docsState{before: before, after: []string{after}}
	c := docsClient(t, state)
	in := &actions.DocsFormatInput{DocumentID: "doc1", Targets: []actions.DocsFormatTarget{
		{Paragraph: "satu frasa di sini", Substring: "frasa", Text: &actions.DocsTextStyle{Bold: flagBool(true), Italic: flagBool(true)}},
		{Paragraph: "Judul", ParagraphStyle: &actions.DocsParagraphStyle{NamedStyle: "TITLE"}},
	}}
	plan, review, err := c.DocsPreviewFormat(context.Background(), in)
	if err != nil || plan.RevisionID != "r1" || review == nil {
		t.Fatal("format preview", err)
	}
	result, err := c.DocsPerform(context.Background(), planOf(t, "docs.format", plan))
	var verified struct{ Verified bool }
	json.Unmarshal(result, &verified)
	if err != nil || !verified.Verified {
		t.Fatal("format execute", err, string(result))
	}
	requests := state.batches[0]["requests"].([]any)
	text := requests[0].(map[string]any)["updateTextStyle"].(map[string]any)
	r := text["range"].(map[string]any)
	if r["startIndex"] != float64(1+u16("satu ")) || r["endIndex"] != float64(1+u16("satu frasa")) || text["fields"] != "bold,italic" {
		t.Fatal("substring range not computed in UTF-16 units", text)
	}
	if requests[len(requests)-1].(map[string]any)["updateParagraphStyle"].(map[string]any)["paragraphStyle"].(map[string]any)["namedStyleType"] != "TITLE" {
		t.Fatal("named style request missing")
	}
	// A stale target refuses before writing; a broken read-back is reported unverified.
	state = &docsState{before: before}
	c = docsClient(t, state)
	plan, _, _ = c.DocsPreviewFormat(context.Background(), in)
	state.before = docJSON("r1", PR([]run{{text: "berubah"}}), P("Judul"), T([]string{"a", "b"}, []string{"c", "d"}), P("Akhir"))
	if _, err = c.DocsPerform(context.Background(), planOf(t, "docs.format", plan)); err == nil || len(state.batches) != 0 {
		t.Fatal("stale format reached the write", err)
	}
	if _, _, err := c.DocsPreviewFormat(context.Background(), &actions.DocsFormatInput{DocumentID: "doc1", Targets: []actions.DocsFormatTarget{{Paragraph: "Judul", Substring: "Jud", ParagraphStyle: &actions.DocsParagraphStyle{NamedStyle: "TITLE"}}}}); err == nil {
		t.Fatal("substring with paragraph style accepted")
	}
}

func TestDocsPreviewAndExecuteAddTableRows(t *testing.T) {
	before := docJSON("r1", P("Judul"), T([]string{"Nama", "Nilai"}, []string{"a", "1"}), P("Akhir"))
	middle := docJSON("r2", P("Judul"), T([]string{"Nama", "Nilai"}, []string{"a", "1"}, []string{"", ""}, []string{"", ""}), P("Akhir"))
	after := docJSON("r3", P("Judul"), T([]string{"Nama", "Nilai"}, []string{"a", "1"}, []string{"b", "2"}, []string{"c", ""}), P("Akhir"))
	state := &docsState{before: before, after: []string{middle, after}}
	c := docsClient(t, state)
	in := &actions.DocsAddTableRowsInput{DocumentID: "doc1", Table: "Nama", Values: [][]string{{"b", "2"}, {"c"}}}
	plan, review, err := c.DocsPreviewAddTableRows(context.Background(), in)
	if err != nil || plan.RevisionID != "r1" || review["rows_added"] != 2 || len(in.Values[1]) != 2 {
		t.Fatal("table preview", err, review)
	}
	result, err := c.DocsPerform(context.Background(), planOf(t, "docs.add-table-rows", plan))
	var verified struct{ Verified bool }
	json.Unmarshal(result, &verified)
	if err != nil || !verified.Verified || len(state.batches) != 2 {
		t.Fatal("table execute", err, string(result), len(state.batches))
	}
	rows := state.batches[0]["requests"].([]any)
	for k, r := range rows {
		loc := r.(map[string]any)["insertTableRow"].(map[string]any)["tableCellLocation"].(map[string]any)
		if loc["rowIndex"] != float64(1+k) || loc["columnIndex"] != float64(1) {
			t.Fatal("row insert location", loc)
		}
	}
	fills := state.batches[1]["requests"].([]any)
	indices := []float64{}
	for _, f := range fills {
		indices = append(indices, f.(map[string]any)["insertText"].(map[string]any)["location"].(map[string]any)["index"].(float64))
	}
	if len(fills) != 3 || indices[0] != 22 || indices[1] != 24 || indices[2] != 26 {
		t.Fatal("fill indices must shift by earlier inserted text", indices)
	}
	state = &docsState{before: before}
	c = docsClient(t, state)
	plan, _, _ = c.DocsPreviewAddTableRows(context.Background(), &actions.DocsAddTableRowsInput{DocumentID: "doc1", Table: "Nama", Values: [][]string{{"x", "y"}}})
	state.before = docJSON("r1", P("Judul"), T([]string{"Nama", "Nilai"}, []string{"a", "1"}, []string{"x", "y"}), P("Akhir"))
	if _, err = c.DocsPerform(context.Background(), planOf(t, "docs.add-table-rows", plan)); err == nil || len(state.batches) != 0 {
		t.Fatal("changed table reached the write", err)
	}
	if _, _, err := c.DocsPreviewAddTableRows(context.Background(), &actions.DocsAddTableRowsInput{DocumentID: "doc1", Table: "Nama", Values: [][]string{{"x", "y", "z"}}}); err == nil {
		t.Fatal("more cells than columns accepted")
	}
}

func ftoa(f float64) string {
	b, _ := json.Marshal(f)
	return string(b)
}
