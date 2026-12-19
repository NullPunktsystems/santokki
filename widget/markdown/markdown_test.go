// SPDX-License-Identifier: Unlicense OR MIT

package markdown

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/io/a11y"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

const sampleMarkdown = `# Santokki Release Notes

This release introduces **zero-alloc** *native* ~~legacy~~ ` + "`widget/markdown`" + ` and [Aperture Docs](https://nullpunkt.systems/docs).

> Precision Dark and Technical Daylight themes share unified geometry.

## Highlights ##

- Hover-delay Liquid Glass tooltips
  - Viewport-clamped popovers
1. Zero heap allocations per parse
2) Zero heap allocations per layout

---

` + "```go\nfunc main() {\n\tprintln(\"hello santokki\")\n}\n```" + `
`

func TestParseBlocksAndInlines(t *testing.T) {
	doc := NewDocument()
	doc.Parse(sampleMarkdown)

	wantKinds := []BlockKind{
		BlockHeading,
		BlockParagraph,
		BlockBlockquote,
		BlockHeading,
		BlockUnorderedList,
		BlockUnorderedList,
		BlockOrderedList,
		BlockOrderedList,
		BlockThematicBreak,
		BlockCodeFence,
	}
	if len(doc.Blocks) != len(wantKinds) {
		t.Fatalf("expected %d blocks, got %d", len(wantKinds), len(doc.Blocks))
	}
	for i, want := range wantKinds {
		if doc.Blocks[i].Kind != want {
			t.Fatalf("block %d: expected kind %v, got %v (raw=%q)", i, want, doc.Blocks[i].Kind, doc.Blocks[i].Raw)
		}
	}

	if doc.Blocks[0].Level != 1 || doc.Blocks[0].Raw != "Santokki Release Notes" {
		t.Fatalf("unexpected H1: %+v", doc.Blocks[0])
	}
	if doc.Blocks[3].Level != 2 || doc.Blocks[3].Raw != "Highlights" {
		t.Fatalf("unexpected H2 with trailing hashes: %+v", doc.Blocks[3])
	}
	if doc.Blocks[5].Indent != 2 {
		t.Fatalf("expected nested list indent=2, got %d", doc.Blocks[5].Indent)
	}
	if doc.Blocks[6].Order != 1 || doc.Blocks[7].Order != 2 {
		t.Fatalf("unexpected ordered list numbers: %d, %d", doc.Blocks[6].Order, doc.Blocks[7].Order)
	}
	if doc.Blocks[9].Lang != "go" || countLines(doc.Blocks[9].Raw) != 3 {
		t.Fatalf("unexpected code fence: lang=%q raw=%q", doc.Blocks[9].Lang, doc.Blocks[9].Raw)
	}

	// Verify inline spans on paragraph 1.
	inlines := doc.BlockInlines(doc.Blocks[1])
	var sawStrong, sawEm, sawStrike, sawCode, sawLink bool
	for _, in := range inlines {
		switch in.Kind {
		case InlineStrong:
			if in.Text == "zero-alloc" {
				sawStrong = true
			}
		case InlineEmphasis:
			if in.Text == "native" {
				sawEm = true
			}
		case InlineStrike:
			if in.Text == "legacy" {
				sawStrike = true
			}
		case InlineCode:
			if in.Text == "widget/markdown" {
				sawCode = true
			}
		case InlineLink:
			if in.Text == "Aperture Docs" && in.URL == "https://nullpunkt.systems/docs" {
				sawLink = true
			}
		}
	}
	if !sawStrong || !sawEm || !sawStrike || !sawCode || !sawLink {
		t.Fatalf("missing inline spans: strong=%v em=%v strike=%v code=%v link=%v (inlines=%+v)",
			sawStrong, sawEm, sawStrike, sawCode, sawLink, inlines)
	}
}

func TestParseEdgeCases(t *testing.T) {
	doc := NewDocument()
	doc.Parse("")
	if len(doc.Blocks) != 0 || len(doc.Inlines) != 0 {
		t.Fatalf("expected empty doc, got %d blocks %d inlines", len(doc.Blocks), len(doc.Inlines))
	}

	// Unclosed markers degrade safely to plain text.
	doc.Parse("Unclosed **bold and `code and [broken](url")
	if len(doc.Blocks) != 1 || doc.Blocks[0].Kind != BlockParagraph {
		t.Fatalf("expected single paragraph, got %+v", doc.Blocks)
	}
	inlines := doc.BlockInlines(doc.Blocks[0])
	if len(inlines) != 1 || inlines[0].Kind != InlineText {
		t.Fatalf("expected single InlineText fallback, got %+v", inlines)
	}
}

func TestRendererLayoutAndA11y(t *testing.T) {
	doc := NewDocument()
	doc.Parse(sampleMarkdown)
	r := NewRenderer()

	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(720, 1200)),
	}
	dims := r.Layout(gtx, doc, func(gtx layout.Context, doc *Document, blk Block) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 20)}
	})
	if dims.Size.X != 720 || dims.Size.Y <= 0 {
		t.Fatalf("unexpected layout dims: %v", dims.Size)
	}

	var col a11y.Collector
	col.Reset()
	r.EmitA11y(&col, doc, image.Rect(0, 0, 720, dims.Size.Y))
	snap := col.Snapshot()
	var headings, links, listItems int
	for _, n := range snap.Nodes {
		switch n.Role {
		case a11y.RoleHeading:
			headings++
		case a11y.RoleLink:
			links++
		case a11y.RoleListItem:
			listItems++
		}
	}
	if headings != 2 || links != 1 || listItems != 4 {
		t.Fatalf("unexpected a11y counts: headings=%d links=%d listItems=%d", headings, links, listItems)
	}
}

func TestMarkdownZeroAlloc(t *testing.T) {
	doc := NewDocument()
	doc.Parse(sampleMarkdown)

	parseAllocs := testing.AllocsPerRun(50, func() {
		doc.Parse(sampleMarkdown)
	})
	if parseAllocs != 0 {
		t.Fatalf("expected 0 allocs/op for Document.Parse, got %v", parseAllocs)
	}

	r := NewRenderer()
	var ops op.Ops
	ops.Reserve(64*1024, 128)
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(720, 1200)),
	}
	renderBlk := func(gtx layout.Context, doc *Document, blk Block) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 20)}
	}
	_ = r.Layout(gtx, doc, renderBlk)

	layoutAllocs := testing.AllocsPerRun(50, func() {
		ops.Reset()
		_ = r.Layout(gtx, doc, renderBlk)
	})
	if layoutAllocs != 0 {
		t.Fatalf("expected 0 allocs/op for Renderer.Layout, got %v", layoutAllocs)
	}
}

func BenchmarkMarkdownParse(b *testing.B) {
	doc := NewDocument()
	doc.Parse(sampleMarkdown)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc.Parse(sampleMarkdown)
	}
}

func BenchmarkMarkdownLayout(b *testing.B) {
	doc := NewDocument()
	doc.Parse(sampleMarkdown)
	r := NewRenderer()

	var ops op.Ops
	ops.Reserve(64*1024, 128)
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(720, 1200)),
	}
	renderBlk := func(gtx layout.Context, doc *Document, blk Block) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 20)}
	}
	_ = r.Layout(gtx, doc, renderBlk)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ops.Reset()
		_ = r.Layout(gtx, doc, renderBlk)
	}
}
