package googleapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ans-4175/sela/internal/actions"
	"google.golang.org/api/docs/v1"
	drive "google.golang.org/api/drive/v3"
	"google.golang.org/api/option"
)

func pts(n float64) *docs.Dimension { return &docs.Dimension{Magnitude: n, Unit: "PT"} }

// docsParagraphStyle converts the allow-listed paragraph style and names the set fields.
func docsParagraphStyleRequest(ps *actions.DocsParagraphStyle) (*docs.ParagraphStyle, string) {
	style := &docs.ParagraphStyle{}
	fields := []string{}
	if ps == nil {
		return style, ""
	}
	if ps.Alignment != "" {
		style.Alignment, fields = ps.Alignment, append(fields, "alignment")
	}
	if ps.LineSpacing != 0 {
		// Docs measures line spacing as a percentage of normal, where 100 is normal.
		style.LineSpacing, fields = float64(ps.LineSpacing), append(fields, "lineSpacing")
	}
	if ps.SpaceAbove != 0 {
		style.SpaceAbove, fields = pts(ps.SpaceAbove), append(fields, "spaceAbove")
	}
	if ps.SpaceBelow != 0 {
		style.SpaceBelow, fields = pts(ps.SpaceBelow), append(fields, "spaceBelow")
	}
	if ps.IndentStart != 0 {
		style.IndentStart, fields = pts(ps.IndentStart), append(fields, "indentStart")
	}
	if ps.IndentFirstLine != 0 {
		style.IndentFirstLine, fields = pts(ps.IndentFirstLine), append(fields, "indentFirstLine")
	}
	if ps.BorderBottom != "" {
		style.BorderBottom, fields = &docs.ParagraphBorder{Color: &docs.OptionalColor{Color: docsColor(ps.BorderBottom)}, Width: pts(1), DashStyle: "SOLID", Padding: pts(1)}, append(fields, "borderBottom")
	}
	if ps.PageBreakBefore != nil {
		style.PageBreakBefore, fields = *ps.PageBreakBefore, append(fields, "pageBreakBefore")
	}
	return style, strings.Join(fields, ",")
}

func dimensionPT(d *docs.Dimension) (float64, bool) {
	if d == nil {
		return 0, false
	}
	if d.Unit == "UNIT_INCH" {
		return d.Magnitude * 72, true
	}
	return d.Magnitude, true
}

func closeEnough(a, b float64) bool { return abs64(a-b) < 0.5 }

// paragraphHoldsStyle reports whether a paragraph carries every aspect the caller asked for.
func paragraphHoldsStyle(p *docs.Paragraph, ps *actions.DocsParagraphStyle) bool {
	if ps == nil {
		return true
	}
	current := p.ParagraphStyle
	if current == nil {
		return false
	}
	if ps.Alignment != "" && current.Alignment != ps.Alignment || ps.LineSpacing != 0 && abs64(current.LineSpacing-float64(ps.LineSpacing)) > 0.001 {
		return false
	}
	if ps.SpaceAbove != 0 && (current.SpaceAbove == nil || current.SpaceAbove.Magnitude != ps.SpaceAbove) || ps.SpaceBelow != 0 && (current.SpaceBelow == nil || current.SpaceBelow.Magnitude != ps.SpaceBelow) {
		return false
	}
	if ps.IndentStart != 0 && (current.IndentStart == nil || current.IndentStart.Magnitude != ps.IndentStart) || ps.IndentFirstLine != 0 && (current.IndentFirstLine == nil || current.IndentFirstLine.Magnitude != ps.IndentFirstLine) {
		return false
	}
	if ps.BorderBottom != "" && (current.BorderBottom == nil || current.BorderBottom.Color == nil || !colorClose(current.BorderBottom.Color.Color, ps.BorderBottom)) {
		return false
	}
	return ps.PageBreakBefore == nil || current.PageBreakBefore == *ps.PageBreakBefore
}

// ---- layout: paper, margins and the document's default font ----

type docsLayoutState struct {
	PageWidth          float64 `json:"page_width_pt"`
	PageHeight         float64 `json:"page_height_pt"`
	MarginTop          float64 `json:"margin_top_pt"`
	MarginBottom       float64 `json:"margin_bottom_pt"`
	MarginLeft         float64 `json:"margin_left_pt"`
	MarginRight        float64 `json:"margin_right_pt"`
	DefaultFont        string  `json:"default_font"`
	DefaultFontSize    float64 `json:"default_font_size"`
	DefaultLineSpacing float64 `json:"default_line_spacing"`
}

func docsLayoutOf(doc *docs.Document) docsLayoutState {
	var out docsLayoutState
	if style := doc.DocumentStyle; style != nil {
		if style.PageSize != nil {
			out.PageWidth, _ = dimensionPT(style.PageSize.Width)
			out.PageHeight, _ = dimensionPT(style.PageSize.Height)
		}
		out.MarginTop, _ = dimensionPT(style.MarginTop)
		out.MarginBottom, _ = dimensionPT(style.MarginBottom)
		out.MarginLeft, _ = dimensionPT(style.MarginLeft)
		out.MarginRight, _ = dimensionPT(style.MarginRight)
	}
	if doc.NamedStyles != nil {
		for _, named := range doc.NamedStyles.Styles {
			if named.NamedStyleType != "NORMAL_TEXT" {
				continue
			}
			if named.TextStyle != nil {
				if named.TextStyle.WeightedFontFamily != nil {
					out.DefaultFont = named.TextStyle.WeightedFontFamily.FontFamily
				}
				out.DefaultFontSize, _ = dimensionPT(named.TextStyle.FontSize)
			}
			if named.ParagraphStyle != nil {
				out.DefaultLineSpacing = named.ParagraphStyle.LineSpacing
			}
		}
	}
	return out
}

func paperSize(paper string, landscape bool) (float64, float64, error) {
	var width, height float64
	switch paper {
	case "A4":
		width, height = 595.276, 841.89
	case "LETTER":
		width, height = 612, 792
	case "LEGAL":
		width, height = 612, 1008
	case "":
		return 0, 0, errors.New("layout needs a paper size")
	default:
		return 0, 0, errors.New("unknown paper size")
	}
	if landscape {
		width, height = height, width
	}
	return width, height, nil
}

const cmToPT = 28.3464567

type docsLayoutBefore struct {
	RevisionID string          `json:"revision_id"`
	Layout     docsLayoutState `json:"layout"`
}

func (c *Clients) DocsPreviewLayout(ctx context.Context, in *actions.DocsLayoutInput) (actions.DocsPlan, map[string]any, error) {
	if err := in.Validate(); err != nil {
		return actions.DocsPlan{}, nil, err
	}
	doc, err := c.revisioned(ctx, in.DocumentID)
	if err != nil {
		return actions.DocsPlan{}, nil, err
	}
	raw, _ := json.Marshal(docsLayoutBefore{RevisionID: doc.RevisionId, Layout: docsLayoutOf(doc)})
	plan := actions.DocsPlan{DocumentID: in.DocumentID, Title: doc.Title, RevisionID: doc.RevisionId, Before: raw, Layout: in}
	review := map[string]any{"document_id": in.DocumentID, "title": doc.Title, "before": docsLayoutOf(doc)}
	if in.Paper != "" {
		width, height, _ := paperSize(in.Paper, in.Landscape)
		review["paper"] = map[string]any{"name": in.Paper, "landscape": in.Landscape, "width_pt": width, "height_pt": height}
	}
	if in.Margins != nil {
		review["margins_cm"] = in.Margins
	}
	if in.DefaultFont != "" {
		review["default_font"] = in.DefaultFont
	}
	if in.DefaultFontSize != 0 {
		review["default_font_size"] = in.DefaultFontSize
	}
	if in.DefaultLineSpacing != 0 {
		review["default_line_spacing_percent"] = in.DefaultLineSpacing
	}
	return plan, review, nil
}

func (c *Clients) docsLayout(ctx context.Context, plan actions.DocsPlan) (json.RawMessage, error) {
	in := plan.Layout
	var before docsLayoutBefore
	if json.Unmarshal(plan.Before, &before) != nil {
		return nil, errors.New("invalid layout snapshot")
	}
	doc, err := c.docsDocument(ctx, in.DocumentID)
	if err != nil {
		return nil, err
	}
	if doc.RevisionId != plan.RevisionID {
		return nil, refuse("the document changed since the preview")
	}
	if current, _ := json.Marshal(docsLayoutBefore{RevisionID: doc.RevisionId, Layout: docsLayoutOf(doc)}); !compactEqual(current, plan.Before) {
		return nil, refuse("the document layout changed since the preview")
	}
	requests := []*docs.Request{}
	if in.Paper != "" || in.Margins != nil {
		style, fields := &docs.DocumentStyle{}, []string{}
		if in.Paper != "" {
			width, height, err := paperSize(in.Paper, in.Landscape)
			if err != nil {
				return nil, err
			}
			style.PageSize = &docs.Size{Width: pts(width), Height: pts(height)}
			fields = append(fields, "pageSize.width", "pageSize.height")
		}
		if in.Margins != nil {
			if in.Margins.Top != nil {
				style.MarginTop, fields = pts(*in.Margins.Top*cmToPT), append(fields, "marginTop")
			}
			if in.Margins.Bottom != nil {
				style.MarginBottom, fields = pts(*in.Margins.Bottom*cmToPT), append(fields, "marginBottom")
			}
			if in.Margins.Left != nil {
				style.MarginLeft, fields = pts(*in.Margins.Left*cmToPT), append(fields, "marginLeft")
			}
			if in.Margins.Right != nil {
				style.MarginRight, fields = pts(*in.Margins.Right*cmToPT), append(fields, "marginRight")
			}
		}
		requests = append(requests, &docs.Request{UpdateDocumentStyle: &docs.UpdateDocumentStyleRequest{DocumentStyle: style, Fields: strings.Join(fields, ",")}})
	}
	if in.DefaultFont != "" || in.DefaultFontSize != 0 || in.DefaultLineSpacing != 0 {
		named, fields := &docs.NamedStyle{NamedStyleType: "NORMAL_TEXT", TextStyle: &docs.TextStyle{}, ParagraphStyle: &docs.ParagraphStyle{}}, []string{"namedStyleType"}
		if in.DefaultFont != "" {
			named.TextStyle.WeightedFontFamily, fields = &docs.WeightedFontFamily{FontFamily: in.DefaultFont}, append(fields, "textStyle.weightedFontFamily.fontFamily")
		}
		if in.DefaultFontSize != 0 {
			named.TextStyle.FontSize, fields = pts(float64(in.DefaultFontSize)), append(fields, "textStyle.fontSize")
		}
		if in.DefaultLineSpacing != 0 {
			named.ParagraphStyle.LineSpacing, fields = float64(in.DefaultLineSpacing), append(fields, "paragraphStyle.lineSpacing")
		}
		requests = append(requests, &docs.Request{UpdateNamedStyle: &docs.UpdateNamedStyleRequest{NamedStyle: named, Fields: strings.Join(fields, ",")}})
	}
	if err = c.update(ctx, in.DocumentID, plan.RevisionID, requests); err != nil {
		return nil, writeFailure("layout", err)
	}
	after, err := c.docsDocument(ctx, in.DocumentID)
	if err != nil {
		return nil, unverified("document read-back failed")
	}
	state := docsLayoutOf(after)
	if in.Paper != "" {
		width, height, _ := paperSize(in.Paper, in.Landscape)
		if !closeEnough(state.PageWidth, width) || !closeEnough(state.PageHeight, height) {
			return nil, unverified("the page size does not read back as planned")
		}
	}
	if in.Margins != nil {
		for margin, got := range map[*float64]float64{in.Margins.Top: state.MarginTop, in.Margins.Bottom: state.MarginBottom, in.Margins.Left: state.MarginLeft, in.Margins.Right: state.MarginRight} {
			if margin != nil && !closeEnough(got, *margin*cmToPT) {
				return nil, unverified("a margin does not read back as planned")
			}
		}
	}
	if in.DefaultFont != "" && state.DefaultFont != in.DefaultFont || in.DefaultFontSize != 0 && state.DefaultFontSize != float64(in.DefaultFontSize) || in.DefaultLineSpacing != 0 && abs64(state.DefaultLineSpacing-float64(in.DefaultLineSpacing)) > 0.001 {
		return nil, unverified("the default font does not read back as planned")
	}
	return json.Marshal(map[string]any{"document_id": in.DocumentID, "layout": state, "revision_id": after.RevisionId, "verified": true})
}

// ---- create: a new empty document through Drive ----

func (c *Clients) DocsPreviewCreate(ctx context.Context, in *actions.DocsCreateInput) (actions.DocsPlan, map[string]any, error) {
	if err := in.Validate(); err != nil {
		return actions.DocsPlan{}, nil, err
	}
	return actions.DocsPlan{Create: in}, map[string]any{"new_document": in.Title}, nil
}

func (c *Clients) docsCreate(ctx context.Context, in *actions.DocsCreateInput) (json.RawMessage, error) {
	if c.writeDriveHTTP == nil {
		return nil, errors.New("Drive write access is unavailable in this session")
	}
	service, err := drive.NewService(ctx, option.WithHTTPClient(c.writeDriveHTTP))
	if err != nil {
		return nil, unverified("Drive client unavailable")
	}
	file, err := service.Files.Create(&drive.File{Name: in.Title, MimeType: "application/vnd.google-apps.document"}).Fields("id,name,mimeType,webViewLink").Context(ctx).Do()
	if err != nil || file.Id == "" {
		if err != nil {
			return nil, writeFailure("document creation", err)
		}
		return nil, unverified("document creation returned no ID")
	}
	created, err := c.docsDocument(ctx, file.Id)
	if err != nil || created.Title != in.Title {
		return json.RawMessage(fmt.Sprintf(`{"document_id":%q,"url":%q,"verified":false}`, file.Id, file.WebViewLink)), unverified("the new document does not read back with its title")
	}
	return json.Marshal(map[string]any{"document_id": file.Id, "url": file.WebViewLink, "title": in.Title, "revision_id": created.RevisionId, "verified": true})
}
