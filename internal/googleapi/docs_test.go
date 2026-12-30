package googleapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func structuralDocumentJSON() string {
	run := func(text string) map[string]any { return map[string]any{"textRun": map[string]any{"content": text}} }
	paragraph := func(elements []any, extra ...map[string]any) map[string]any {
		p := map[string]any{"elements": elements}
		for _, e := range extra {
			for k, v := range e {
				p[k] = v
			}
		}
		return map[string]any{"paragraph": p}
	}
	cells := func(texts ...[]string) []any {
		out := []any{}
		for _, paragraphs := range texts {
			content := []any{}
			for _, text := range paragraphs {
				content = append(content, paragraph([]any{run(text)}))
			}
			out = append(out, map[string]any{"content": content})
		}
		return out
	}
	cell := func(paragraphs ...string) []string { return paragraphs }
	doc := map[string]any{
		"documentId": "doc1", "title": "Notulen", "revisionId": "r1",
		"lists": map[string]any{
			"list1": map[string]any{"listProperties": map[string]any{"nestingLevels": []any{map[string]any{"glyphType": "GLYPH_TYPE_UNSPECIFIED"}}}},
			"list2": map[string]any{"listProperties": map[string]any{"nestingLevels": []any{map[string]any{"glyphType": "DECIMAL_TEXT"}}}},
		},
		"tabs": []any{map[string]any{"tabProperties": map[string]any{"tabId": "t1"}}},
		"body": map[string]any{"content": []any{
			paragraph([]any{run("Judul")}, map[string]any{"paragraphStyle": map[string]any{"namedStyleType": "HEADING_2"}}),
			paragraph([]any{run("poin satu")}, map[string]any{"bullet": map[string]any{"listId": "list1"}}),
			paragraph([]any{run("pertama")}, map[string]any{"bullet": map[string]any{"listId": "list2", "nestingLevel": 0}}),
			paragraph([]any{run("lihat "), map[string]any{"textRun": map[string]any{"content": "di sini", "textStyle": map[string]any{"link": map[string]any{"url": "https://example.test/a"}}}}, map[string]any{"inlineObjectElement": map[string]any{"inlineObjectId": "i1"}}}),
			map[string]any{"table": map[string]any{"rows": 2, "columns": 2, "tableRows": []any{
				map[string]any{"tableCells": cells(cell("a1", "a1 baris kedua"), cell("b1"))},
				map[string]any{"tableCells": cells(cell("a2"), cell("b2"))},
			}}},
			paragraph([]any{map[string]any{"horizontalRule": map[string]any{}}}, map[string]any{"paragraphStyle": map[string]any{"namedStyleType": "NORMAL_TEXT"}}),
		}},
	}
	b, _ := json.Marshal(doc)
	return string(b)
}

func TestDocViewRendersStructureWithoutFollowingLinks(t *testing.T) {
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.Path != "/v1/documents/doc1" {
			t.Fatal("document read", r.Method, r.URL.String())
		}
		return reply(200, structuralDocumentJSON()), nil
	})})
	view, err := c.DocView(context.Background(), "doc1")
	if err != nil || calls != 1 || view.Title != "Notulen" || view.RevisionID != "r1" || view.Tabs != 1 || view.Paragraphs != 5 || view.Tables != 1 || view.Truncated || len(view.Blocks) != 6 {
		t.Fatal("document contract", view, err, calls)
	}
	want := []DocBlock{
		{Kind: "paragraph", Style: "HEADING_2", Text: "Judul"},
		{Kind: "paragraph", Style: "NORMAL_TEXT", List: "bullet", Text: "poin satu"},
		{Kind: "paragraph", Style: "NORMAL_TEXT", List: "numbered", Text: "pertama"},
		{Kind: "paragraph", Style: "NORMAL_TEXT", Text: "lihat di sini[image]", Links: []string{"https://example.test/a"}},
		{Kind: "table", Rows: [][]string{{"a1\na1 baris kedua", "b1"}, {"a2", "b2"}}},
		{Kind: "paragraph", Style: "NORMAL_TEXT", Text: "---"},
	}
	for i, block := range want {
		if got := view.Blocks[i]; got.Kind != block.Kind || got.Style != block.Style || got.List != block.List || got.Text != block.Text || strings.Join(got.Links, ",") != strings.Join(block.Links, ",") || strings.Join(flatten(got.Rows), ",") != strings.Join(flatten(block.Rows), ",") {
			t.Fatal("block mismatch", i, got, block)
		}
	}
	if view.Characters != len("Judul")+len("poin satu")+len("pertama")+len("lihat di sini[image]")+len("a1\na1 baris kedua")+len("b1")+len("a2")+len("b2")+len("---") {
		t.Fatal("character count", view.Characters)
	}
}

func flatten(rows [][]string) []string {
	out := []string{}
	for _, row := range rows {
		out = append(out, row...)
	}
	return out
}

func TestDocViewTruncatesAndRefuses(t *testing.T) {
	huge := `{"documentId":"huge","title":"t","revisionId":"r1","body":{"content":[{"paragraph":{"elements":[{"textRun":{"content":"` + strings.Repeat("a", DocsMaxCharacters+1) + `"}}]}},{"paragraph":{"elements":[{"textRun":{"content":"small"}}]}}]}}`
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		switch r.URL.Path {
		case "/v1/documents/huge":
			return reply(200, huge), nil
		case "/v1/documents/big":
			return reply(200, strings.Repeat("x", maxContextResponse+1)), nil
		case "/v1/documents/doc1":
			return reply(200, `{"documentId":"other"}`), nil
		}
		return reply(404, `{}`), nil
	})})
	view, err := c.DocView(context.Background(), "huge")
	if err != nil || !view.Truncated || view.OmittedBlocks != 2 || len(view.Blocks) != 0 || view.Paragraphs != 2 || view.Characters != 0 {
		t.Fatal("truncation not reported", view, err)
	}
	if view, err = c.DocView(context.Background(), "big"); err == nil || !strings.Contains(err.Error(), "2 MiB read limit") {
		t.Fatal("oversized document not explained", err)
	}
	if _, err = c.DocView(context.Background(), "doc1"); err == nil || !strings.Contains(err.Error(), "ID mismatch") || calls != 3 {
		t.Fatal("mismatched document accepted", err, calls)
	}
	if _, err = c.DocView(context.Background(), "../doc"); err == nil || !strings.Contains(err.Error(), "exact document ID") || calls != 3 {
		t.Fatal("invalid ID reached the request", err, calls)
	}
}
