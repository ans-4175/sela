package googleapi

import (
	"context"
	"errors"
	"strings"

	"google.golang.org/api/docs/v1"
)

const DocsMaxCharacters = 200000
const DocsMaxBlocks = 5000

type DocBlock struct {
	Kind  string     `json:"kind"`
	Style string     `json:"style,omitempty"`
	List  string     `json:"list,omitempty"`
	Text  string     `json:"text"`
	Links []string   `json:"links,omitempty"`
	Rows  [][]string `json:"rows,omitempty"`
}

type DocView struct {
	ID            string          `json:"id"`
	Title         string          `json:"title"`
	RevisionID    string          `json:"revision_id"`
	Tabs          int             `json:"tabs"`
	Blocks        []DocBlock      `json:"blocks"`
	Paragraphs    int             `json:"paragraphs"`
	Tables        int             `json:"tables"`
	Characters    int             `json:"characters"`
	OmittedBlocks int             `json:"omitted_blocks"`
	Truncated     bool            `json:"truncated"`
	Layout        docsLayoutState `json:"layout"`
}

type docRenderer struct {
	doc   *docs.Document
	out   DocView
	chars int
}

func (r *docRenderer) add(block DocBlock) {
	size := len(block.Text)
	for _, row := range block.Rows {
		for _, cell := range row {
			size += len(cell)
		}
	}
	if r.out.Truncated || len(r.out.Blocks) >= DocsMaxBlocks || r.chars+size > DocsMaxCharacters {
		r.out.Truncated, r.out.OmittedBlocks = true, r.out.OmittedBlocks+1
		return
	}
	r.chars += size
	r.out.Blocks = append(r.out.Blocks, block)
}

// docsParagraphText is the exact text a caller sees and later uses to name a paragraph.
func docsParagraphText(p *docs.Paragraph) (string, []string) {
	var b strings.Builder
	var links []string
	for _, e := range p.Elements {
		switch {
		case e.TextRun != nil:
			b.WriteString(e.TextRun.Content)
			if style := e.TextRun.TextStyle; style != nil && style.Link != nil {
				if url, _ := capped(style.Link.Url, sheetsCellMax); url != "" && (len(links) == 0 || links[len(links)-1] != url) {
					links = append(links, url)
				}
			}
		case e.InlineObjectElement != nil:
			b.WriteString("[image]")
		case e.FootnoteReference != nil:
			b.WriteString("[footnote]")
		case e.Person != nil:
			b.WriteString("[person]")
		case e.HorizontalRule != nil:
			b.WriteString("---")
		}
	}
	// The last run of a paragraph carries its terminating newline; callers see the paragraph text only.
	return strings.TrimSuffix(b.String(), "\n"), links
}

func docsListKind(doc *docs.Document, p *docs.Paragraph) string {
	if p.Bullet == nil {
		return ""
	}
	if list, ok := doc.Lists[p.Bullet.ListId]; ok && list.ListProperties != nil {
		levels := list.ListProperties.NestingLevels
		if int(p.Bullet.NestingLevel) < len(levels) {
			if glyph := levels[p.Bullet.NestingLevel].GlyphType; glyph != "" && glyph != "GLYPH_TYPE_UNSPECIFIED" {
				return "numbered"
			}
		}
	}
	return "bullet"
}

func docsParagraphStyle(p *docs.Paragraph) string {
	if ps := p.ParagraphStyle; ps != nil && ps.NamedStyleType != "" {
		return ps.NamedStyleType
	}
	return "NORMAL_TEXT"
}

func docsCellText(cell *docs.TableCell) string {
	parts := []string{}
	for _, el := range cell.Content {
		if el.Paragraph != nil {
			text, _ := docsParagraphText(el.Paragraph)
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n")
}

func docsTableRows(t *docs.Table) [][]string {
	rows := [][]string{}
	for _, row := range t.TableRows {
		cells := []string{}
		for _, cell := range row.TableCells {
			cells = append(cells, docsCellText(cell))
		}
		rows = append(rows, cells)
	}
	return rows
}

func (c *Clients) docsDocument(ctx context.Context, id string) (*docs.Document, error) {
	if !ValidDriveID(id) {
		return nil, errors.New("exact document ID required")
	}
	document, err := c.docs.Documents.Get(id).Context(ctx).Do()
	if err != nil {
		if errors.Is(err, errResponseTooLarge) {
			return nil, errors.New("document structure exceeds the 2 MiB read limit; use drive read --format text")
		}
		return nil, safe(err)
	}
	if document.DocumentId != id {
		return nil, errors.New("document ID mismatch; nothing returned")
	}
	return document, nil
}

func (c *Clients) DocView(ctx context.Context, id string) (DocView, error) {
	document, err := c.docsDocument(ctx, id)
	out := DocView{ID: id, Blocks: []DocBlock{}}
	if err != nil {
		return out, err
	}
	r := docRenderer{doc: document, out: out}
	r.out.Title, r.out.RevisionID, r.out.Tabs = document.Title, document.RevisionId, len(document.Tabs)
	if r.out.Tabs == 0 {
		r.out.Tabs = 1
	}
	var content []*docs.StructuralElement
	if document.Body != nil {
		content = document.Body.Content
	}
	for _, el := range content {
		switch {
		case el.Paragraph != nil:
			r.out.Paragraphs++
			text, links := docsParagraphText(el.Paragraph)
			r.add(DocBlock{Kind: "paragraph", Style: docsParagraphStyle(el.Paragraph), List: docsListKind(document, el.Paragraph), Text: text, Links: links})
		case el.Table != nil:
			r.out.Tables++
			r.add(DocBlock{Kind: "table", Rows: docsTableRows(el.Table)})
		}
	}
	r.out.Characters = r.chars
	r.out.Layout = docsLayoutOf(document)
	return r.out, nil
}
