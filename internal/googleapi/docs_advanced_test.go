package googleapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/actions"
)

func styledDoc(revision, page, margins, font string, size, spacing string, blocks ...block) string {
	doc := docJSON(revision, blocks...)
	style := `{"pageSize":{` + page + `},` + margins + `}`
	named := `{"styles":[{"namedStyleType":"NORMAL_TEXT","textStyle":{"weightedFontFamily":{"fontFamily":"` + font + `"},"fontSize":{"magnitude":` + size + `,"unit":"PT"}},"paragraphStyle":{"lineSpacing":` + spacing + `}}]}`
	return strings.Replace(doc, `"revisionId":"`+revision+`",`, `"revisionId":"`+revision+`","documentStyle":`+style+`,"namedStyles":`+named+`,`, 1)
}

func dim(pt float64) string { return `{"magnitude":` + ftoa(pt) + `,"unit":"PT"}` }

func TestDocsInsertAppliesParagraphStyle(t *testing.T) {
	before := docJSON("r1", P("Judul"), P("Penutup"))
	after := docJSON("r2", P("Judul"), P("Penutup"), PF("Lampiran", "CENTER", 14, 6, "#1F3864"), P("AFTER"))
	state := &docsState{before: before, after: []string{after}}
	c := docsClient(t, state)
	in := &actions.DocsInsertInput{DocumentID: "doc1", At: actions.DocsAnchor{End: true}, Paragraphs: []actions.DocsParagraph{
		{Text: "Lampiran", Paragraph: &actions.DocsParagraphStyle{Alignment: "CENTER", IndentFirstLine: 14, SpaceBelow: 6, BorderBottom: "#1F3864"}},
		{Text: "AFTER"},
	}}
	plan, review, err := c.DocsPreviewInsert(context.Background(), in)
	if err != nil || plan.RevisionID != "r1" || review["paragraphs_inserted"] != 2 {
		t.Fatal("styled insert preview", err, review)
	}
	result, err := c.DocsPerform(context.Background(), planOf(t, "docs.insert", plan))
	var verified struct{ Verified bool }
	json.Unmarshal(result, &verified)
	if err != nil || !verified.Verified {
		t.Fatal("styled insert execute", err, string(result))
	}
	requests := state.batches[0]["requests"].([]any)
	var styleFields string
	for _, r := range requests {
		if ps, ok := r.(map[string]any)["updateParagraphStyle"].(map[string]any); ok {
			if f, ok := ps["fields"].(string); ok && strings.Contains(f, "borderBottom") {
				styleFields = f
			}
		}
	}
	if styleFields != "alignment,spaceBelow,indentFirstLine,borderBottom" {
		t.Fatal("paragraph style request not as planned", styleFields)
	}
}

func TestDocsFormatCanStartAPage(t *testing.T) {
	before := docJSON("r1", P("Judul"), P("Lampiran"))
	after := strings.Replace(docJSON("r2", P("Judul"), P("Lampiran")), `"paragraphStyle":{"namedStyleType":"NORMAL_TEXT"}}}],"endIndex"`, `"paragraphStyle":{"namedStyleType":"NORMAL_TEXT","pageBreakBefore":true}}}],"endIndex"`, 1)
	state := &docsState{before: before, after: []string{after}}
	c := docsClient(t, state)
	plan, _, err := c.DocsPreviewFormat(context.Background(), &actions.DocsFormatInput{DocumentID: "doc1", Targets: []actions.DocsFormatTarget{{Paragraph: "Lampiran", ParagraphStyle: &actions.DocsParagraphStyle{PageBreakBefore: flagBool(true)}}}})
	if err != nil {
		t.Fatal(err)
	}
	result, err := c.DocsPerform(context.Background(), planOf(t, "docs.format", plan))
	var verified struct{ Verified bool }
	json.Unmarshal(result, &verified)
	if err != nil || !verified.Verified {
		t.Fatal("page break before format", err, string(result))
	}
}

func TestDocsLayoutPreviewAndExecute(t *testing.T) {
	letter := `"width":` + dim(612) + `,"height":` + dim(792)
	defaults := `"marginTop":` + dim(72) + `,"marginBottom":` + dim(72) + `,"marginLeft":` + dim(72) + `,"marginRight":` + dim(72)
	before := styledDoc("r1", letter, defaults, "Arial", "11", "1.15", P("Isi"))
	top, left := 2.5*cmToPT, 2*cmToPT
	a4 := `"width":` + dim(595.276) + `,"height":` + dim(841.89)
	margins := `"marginTop":` + dim(top) + `,"marginBottom":` + dim(72) + `,"marginLeft":` + dim(left) + `,"marginRight":` + dim(72)
	after := styledDoc("r2", a4, margins, "Times New Roman", "12", "150", P("Isi"))
	state := &docsState{before: before, after: []string{after}}
	c := docsClient(t, state)
	in := &actions.DocsLayoutInput{DocumentID: "doc1", Paper: "A4", Margins: &actions.DocsMargins{Top: numf(2.5), Left: numf(2)}, DefaultFont: "Times New Roman", DefaultFontSize: 12, DefaultLineSpacing: 150}
	plan, review, err := c.DocsPreviewLayout(context.Background(), in)
	if err != nil || plan.RevisionID != "r1" || review["paper"] == nil {
		t.Fatal("layout preview", err, review)
	}
	result, err := c.DocsPerform(context.Background(), planOf(t, "docs.layout", plan))
	var verified struct{ Verified bool }
	json.Unmarshal(result, &verified)
	if err != nil || !verified.Verified || len(state.batches) != 1 {
		t.Fatal("layout execute", err, string(result))
	}
	requests := state.batches[0]["requests"].([]any)
	style := requests[0].(map[string]any)["updateDocumentStyle"].(map[string]any)
	named := requests[1].(map[string]any)["updateNamedStyle"].(map[string]any)
	if style["fields"] != "pageSize.width,pageSize.height,marginTop,marginLeft" || named["fields"] != "namedStyleType,textStyle.weightedFontFamily.fontFamily,textStyle.fontSize,paragraphStyle.lineSpacing" {
		t.Fatal("layout requests not as planned", style["fields"], named["fields"])
	}
	stale := &docsState{before: before}
	c = docsClient(t, stale)
	plan, _, _ = c.DocsPreviewLayout(context.Background(), in)
	stale.before = styledDoc("r9", letter, defaults, "Arial", "11", "1.15", P("Isi"))
	if _, err = c.DocsPerform(context.Background(), planOf(t, "docs.layout", plan)); err == nil || len(stale.batches) != 0 {
		t.Fatal("stale layout reached the write", err)
	}
}

func TestDocsCreateVerifiesTheNewDocument(t *testing.T) {
	c, err := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/drive/v3/files":
			raw, _ := io.ReadAll(r.Body)
			var file map[string]any
			json.Unmarshal(raw, &file)
			if file["mimeType"] != "application/vnd.google-apps.document" || file["name"] != "Surat" {
				t.Fatal("create request shape", string(raw))
			}
			return reply(200, `{"id":"doc1","name":"Surat","mimeType":"application/vnd.google-apps.document","webViewLink":"https://docs.google.com/document/d/doc1/edit"}`), nil
		case r.Method == "GET" && r.URL.Path == "/v1/documents/doc1":
			return reply(200, strings.Replace(docJSON("r1", P("")), `"title":"Notulen"`, `"title":"Surat"`, 1)), nil
		}
		return reply(404, `{}`), nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	plan, review, err := c.DocsPreviewCreate(context.Background(), &actions.DocsCreateInput{Title: "Surat"})
	if err != nil || plan.DocumentID != "" || review["new_document"] != "Surat" {
		t.Fatal("create preview", err, review)
	}
	result, err := c.DocsPerform(context.Background(), planOf(t, "docs.create", plan))
	var created struct {
		Verified bool
		URL      string `json:"url"`
	}
	json.Unmarshal(result, &created)
	if err != nil || !created.Verified || created.URL == "" {
		t.Fatal("create execute", err, string(result))
	}
}

func numf(f float64) *float64 { return &f }

func TestDocsLineSpacingStaysAPercentage(t *testing.T) {
	style, fields := docsParagraphStyleRequest(&actions.DocsParagraphStyle{LineSpacing: 150})
	if fields != "lineSpacing" || style.LineSpacing != 150 {
		t.Fatal("line spacing must be sent as a percentage", style.LineSpacing)
	}
	if _, fields := docsParagraphStyleRequest(&actions.DocsParagraphStyle{LineSpacing: 100}); fields == "" {
		t.Fatal("100 percent is a real value")
	}
}
