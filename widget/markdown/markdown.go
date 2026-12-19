// SPDX-License-Identifier: Unlicense OR MIT

// Package markdown implements a zero-allocation native Markdown parser and
// block/inline renderer for Santokki. All parsed text and URL spans are
// zero-copy slices of the input string stored in reusable flat arenas.
package markdown

import (
	"image"
	"image/color"

	"github.com/NullPunktsystems/santokki/io/a11y"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
)

// BlockKind classifies a top-level Markdown block.
type BlockKind uint8

const (
	BlockParagraph BlockKind = iota
	BlockHeading
	BlockCodeFence
	BlockBlockquote
	BlockUnorderedList
	BlockOrderedList
	BlockThematicBreak
)

// InlineKind classifies an inline Markdown span within a block.
type InlineKind uint8

const (
	InlineText InlineKind = iota
	InlineCode
	InlineStrong
	InlineEmphasis
	InlineStrike
	InlineLink
)

// Inline is a zero-copy inline span sliced directly from Document.Source.
type Inline struct {
	Kind InlineKind
	Text string
	URL  string
}

// Block describes a parsed Markdown block and its inline span slice range
// [InlineStart:InlineEnd] within Document.Inlines.
type Block struct {
	Kind        BlockKind
	Level       uint8  // Heading level 1..6.
	Indent      uint8  // Leading spaces for list items.
	Order       int    // Ordinal number for BlockOrderedList.
	Lang        string // Info string for BlockCodeFence.
	Raw         string // Zero-copy raw content (e.g. fenced code body).
	InlineStart int
	InlineEnd   int
}

// Document holds reusable flat arenas for parsed Markdown blocks and inlines.
// Calling Parse repeatedly on a warmed Document performs 0 heap allocations.
type Document struct {
	Source  string
	Blocks  []Block
	Inlines []Inline
}

// NewDocument allocates a Document with default arena capacities.
func NewDocument() *Document {
	return &Document{
		Blocks:  make([]Block, 0, 32),
		Inlines: make([]Inline, 0, 128),
	}
}

// Reset clears parsed blocks and inlines while retaining backing capacity.
func (d *Document) Reset() {
	clear(d.Blocks)
	clear(d.Inlines)
	d.Blocks = d.Blocks[:0]
	d.Inlines = d.Inlines[:0]
	d.Source = ""
}

// BlockInlines returns the inline spans belonging to blk.
func (d *Document) BlockInlines(blk Block) []Inline {
	if blk.InlineStart < 0 || blk.InlineEnd < blk.InlineStart || blk.InlineEnd > len(d.Inlines) {
		return nil
	}
	return d.Inlines[blk.InlineStart:blk.InlineEnd]
}

// Parse parses src into d.Blocks and d.Inlines using zero-copy string slicing.
// Steady-state re-parsing performs 0 heap allocations.
func (d *Document) Parse(src string) {
	d.Reset()
	d.Source = src
	n := len(src)
	pos := 0

	for pos < n {
		lineStart := pos
		lineEnd := scanLineEnd(src, pos)
		nextPos := advancePastNewline(src, lineEnd)

		trimmedStart, trimmedEnd := trimSpacesRange(src, lineStart, lineEnd)
		if trimmedStart == trimmedEnd {
			pos = nextPos
			continue
		}

		// Fenced code block (``` or ~~~).
		if fenceChar, fenceLen, ok := matchFenceOpen(src, trimmedStart, trimmedEnd); ok {
			langStart, langEnd := trimSpacesRange(src, trimmedStart+fenceLen, trimmedEnd)
			lang := src[langStart:langEnd]
			bodyStart := nextPos
			bodyEnd := bodyStart
			cur := nextPos
			for cur < n {
				ls := cur
				le := scanLineEnd(src, cur)
				np := advancePastNewline(src, le)
				ts, te := trimSpacesRange(src, ls, le)
				if matchFenceClose(src, ts, te, fenceChar, fenceLen) {
					cur = np
					break
				}
				bodyEnd = le
				cur = np
			}
			if bodyEnd < bodyStart {
				bodyEnd = bodyStart
			}
			d.Blocks = append(d.Blocks, Block{
				Kind: BlockCodeFence,
				Lang: lang,
				Raw:  src[bodyStart:bodyEnd],
			})
			pos = cur
			continue
		}

		// Thematic break (---, ***, ___).
		if isThematicBreak(src, trimmedStart, trimmedEnd) {
			d.Blocks = append(d.Blocks, Block{
				Kind: BlockThematicBreak,
				Raw:  src[trimmedStart:trimmedEnd],
			})
			pos = nextPos
			continue
		}

		// ATX heading (# .. ######).
		if level, textStart, ok := matchHeading(src, trimmedStart, trimmedEnd); ok {
			textEnd := stripTrailingHashes(src, textStart, trimmedEnd)
			inStart := len(d.Inlines)
			d.parseInlines(src[textStart:textEnd])
			d.Blocks = append(d.Blocks, Block{
				Kind:        BlockHeading,
				Level:       level,
				Raw:         src[textStart:textEnd],
				InlineStart: inStart,
				InlineEnd:   len(d.Inlines),
			})
			pos = nextPos
			continue
		}

		// Blockquote (> ...).
		if src[trimmedStart] == '>' {
			qStart := trimmedStart + 1
			if qStart < trimmedEnd && src[qStart] == ' ' {
				qStart++
			}
			inStart := len(d.Inlines)
			d.parseInlines(src[qStart:trimmedEnd])
			d.Blocks = append(d.Blocks, Block{
				Kind:        BlockBlockquote,
				Raw:         src[qStart:trimmedEnd],
				InlineStart: inStart,
				InlineEnd:   len(d.Inlines),
			})
			pos = nextPos
			continue
		}

		// Unordered list item (- , * , + ).
		if textStart, ok := matchUnorderedList(src, trimmedStart, trimmedEnd); ok {
			indent := trimmedStart - lineStart
			if indent > 255 {
				indent = 255
			}
			inStart := len(d.Inlines)
			d.parseInlines(src[textStart:trimmedEnd])
			d.Blocks = append(d.Blocks, Block{
				Kind:        BlockUnorderedList,
				Indent:      uint8(indent),
				Raw:         src[textStart:trimmedEnd],
				InlineStart: inStart,
				InlineEnd:   len(d.Inlines),
			})
			pos = nextPos
			continue
		}

		// Ordered list item (1. , 2) ).
		if order, textStart, ok := matchOrderedList(src, trimmedStart, trimmedEnd); ok {
			indent := trimmedStart - lineStart
			if indent > 255 {
				indent = 255
			}
			inStart := len(d.Inlines)
			d.parseInlines(src[textStart:trimmedEnd])
			d.Blocks = append(d.Blocks, Block{
				Kind:        BlockOrderedList,
				Indent:      uint8(indent),
				Order:       order,
				Raw:         src[textStart:trimmedEnd],
				InlineStart: inStart,
				InlineEnd:   len(d.Inlines),
			})
			pos = nextPos
			continue
		}

		// Paragraph: consume contiguous plain lines until blank or block starter.
		paraStart := trimmedStart
		paraEnd := trimmedEnd
		cur := nextPos
		for cur < n {
			ls := cur
			le := scanLineEnd(src, cur)
			ts, te := trimSpacesRange(src, ls, le)
			if ts == te || startsBlock(src, ts, te) {
				break
			}
			paraEnd = te
			cur = advancePastNewline(src, le)
		}
		inStart := len(d.Inlines)
		d.parseInlines(src[paraStart:paraEnd])
		d.Blocks = append(d.Blocks, Block{
			Kind:        BlockParagraph,
			Raw:         src[paraStart:paraEnd],
			InlineStart: inStart,
			InlineEnd:   len(d.Inlines),
		})
		pos = cur
	}
}

func scanLineEnd(s string, pos int) int {
	n := len(s)
	for pos < n && s[pos] != '\n' && s[pos] != '\r' {
		pos++
	}
	return pos
}

func advancePastNewline(s string, pos int) int {
	n := len(s)
	if pos < n && s[pos] == '\r' {
		pos++
	}
	if pos < n && s[pos] == '\n' {
		pos++
	}
	return pos
}

func trimSpacesRange(s string, start, end int) (int, int) {
	for start < end && (s[start] == ' ' || s[start] == '\t') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t') {
		end--
	}
	return start, end
}

func matchFenceOpen(s string, start, end int) (byte, int, bool) {
	if end-start < 3 {
		return 0, 0, false
	}
	ch := s[start]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	count := 0
	for i := start; i < end && s[i] == ch; i++ {
		count++
	}
	if count < 3 {
		return 0, 0, false
	}
	return ch, count, true
}

func matchFenceClose(s string, start, end int, ch byte, minLen int) bool {
	if end-start < minLen {
		return false
	}
	for i := start; i < end; i++ {
		if s[i] != ch {
			return false
		}
	}
	return true
}

func isThematicBreak(s string, start, end int) bool {
	if end-start < 3 {
		return false
	}
	ch := s[start]
	if ch != '-' && ch != '*' && ch != '_' {
		return false
	}
	count := 0
	for i := start; i < end; i++ {
		c := s[i]
		if c == ch {
			count++
		} else if c != ' ' && c != '\t' {
			return false
		}
	}
	return count >= 3
}

func matchHeading(s string, start, end int) (uint8, int, bool) {
	if start >= end || s[start] != '#' {
		return 0, 0, false
	}
	level := 0
	i := start
	for i < end && s[i] == '#' && level < 6 {
		level++
		i++
	}
	if i >= end || (s[i] != ' ' && s[i] != '\t') {
		return 0, 0, false
	}
	for i < end && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return uint8(level), i, true
}

func stripTrailingHashes(s string, start, end int) int {
	e := end
	for e > start && s[e-1] == '#' {
		e--
	}
	if e < end && e > start && (s[e-1] == ' ' || s[e-1] == '\t') {
		for e > start && (s[e-1] == ' ' || s[e-1] == '\t') {
			e--
		}
		return e
	}
	return end
}

func matchUnorderedList(s string, start, end int) (int, bool) {
	if end-start < 2 {
		return 0, false
	}
	c := s[start]
	if (c == '-' || c == '*' || c == '+') && (s[start+1] == ' ' || s[start+1] == '\t') {
		i := start + 2
		for i < end && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		return i, true
	}
	return 0, false
}

func matchOrderedList(s string, start, end int) (int, int, bool) {
	i := start
	val := 0
	digits := 0
	for i < end && s[i] >= '0' && s[i] <= '9' && digits < 9 {
		val = val*10 + int(s[i]-'0')
		i++
		digits++
	}
	if digits == 0 || i+1 >= end {
		return 0, 0, false
	}
	if (s[i] != '.' && s[i] != ')') || (s[i+1] != ' ' && s[i+1] != '\t') {
		return 0, 0, false
	}
	i += 2
	for i < end && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return val, i, true
}

func startsBlock(s string, start, end int) bool {
	if _, _, ok := matchFenceOpen(s, start, end); ok {
		return true
	}
	if isThematicBreak(s, start, end) {
		return true
	}
	if _, _, ok := matchHeading(s, start, end); ok {
		return true
	}
	if s[start] == '>' {
		return true
	}
	if _, ok := matchUnorderedList(s, start, end); ok {
		return true
	}
	if _, _, ok := matchOrderedList(s, start, end); ok {
		return true
	}
	return false
}

// parseInlines scans inline code, strong, emphasis, strikethrough, and links
// directly into d.Inlines with zero heap allocations.
func (d *Document) parseInlines(s string) {
	n := len(s)
	textStart := 0
	i := 0

	flushText := func(end int) {
		if end > textStart {
			d.Inlines = append(d.Inlines, Inline{
				Kind: InlineText,
				Text: s[textStart:end],
			})
		}
	}

	for i < n {
		switch s[i] {
		case '`':
			if closeIdx := indexByteFrom(s, '`', i+1); closeIdx > i+1 {
				flushText(i)
				d.Inlines = append(d.Inlines, Inline{
					Kind: InlineCode,
					Text: s[i+1 : closeIdx],
				})
				i = closeIdx + 1
				textStart = i
				continue
			}
		case '*', '_':
			ch := s[i]
			if i+1 < n && s[i+1] == ch {
				if closeIdx := indexDoubleFrom(s, ch, i+2); closeIdx > i+2 {
					flushText(i)
					d.Inlines = append(d.Inlines, Inline{
						Kind: InlineStrong,
						Text: s[i+2 : closeIdx],
					})
					i = closeIdx + 2
					textStart = i
					continue
				}
			} else if closeIdx := indexByteFrom(s, ch, i+1); closeIdx > i+1 {
				flushText(i)
				d.Inlines = append(d.Inlines, Inline{
					Kind: InlineEmphasis,
					Text: s[i+1 : closeIdx],
				})
				i = closeIdx + 1
				textStart = i
				continue
			}
		case '~':
			if i+1 < n && s[i+1] == '~' {
				if closeIdx := indexDoubleFrom(s, '~', i+2); closeIdx > i+2 {
					flushText(i)
					d.Inlines = append(d.Inlines, Inline{
						Kind: InlineStrike,
						Text: s[i+2 : closeIdx],
					})
					i = closeIdx + 2
					textStart = i
					continue
				}
			}
		case '[':
			if rb := indexByteFrom(s, ']', i+1); rb > i+1 && rb+1 < n && s[rb+1] == '(' {
				if rp := indexByteFrom(s, ')', rb+2); rp > rb+2 {
					flushText(i)
					d.Inlines = append(d.Inlines, Inline{
						Kind: InlineLink,
						Text: s[i+1 : rb],
						URL:  s[rb+2 : rp],
					})
					i = rp + 1
					textStart = i
					continue
				}
			}
		}
		i++
	}
	flushText(n)
}

func indexByteFrom(s string, ch byte, from int) int {
	for i := from; i < len(s); i++ {
		if s[i] == ch {
			return i
		}
	}
	return -1
}

func indexDoubleFrom(s string, ch byte, from int) int {
	limit := len(s) - 1
	for i := from; i < limit; i++ {
		if s[i] == ch && s[i+1] == ch {
			return i
		}
	}
	return -1
}

const (
	defaultBlockGapDp       = unit.Dp(10)
	defaultBodyLineHeightDp = unit.Dp(20)
	defaultCodeLineHeightDp = unit.Dp(18)
	defaultCodePaddingDp    = unit.Dp(10)
	defaultListIndentDp     = unit.Dp(18)
	defaultQuoteBarWidthDp  = unit.Dp(3)
	defaultCornerRadiusDp   = unit.Dp(6)
	defaultA11yBaseID       = a11y.NodeID(0x54000)
)

// Renderer draws native Santokki block chrome (code fence cards, blockquote
// accent rails, thematic rules, list bullets) and lays out parsed Documents
// with 0 steady-state heap allocations.
type Renderer struct {
	Dark           bool
	BlockGap       unit.Dp
	BodyLineHeight unit.Dp
	CodeLineHeight unit.Dp
	CodePadding    unit.Dp
	ListIndent     unit.Dp
	QuoteBarWidth  unit.Dp
	CornerRadius   unit.Dp
	A11yBaseID     a11y.NodeID
}

// NewRenderer returns a Renderer configured with Precision Dark defaults.
func NewRenderer() *Renderer {
	return &Renderer{
		Dark:           true,
		BlockGap:       defaultBlockGapDp,
		BodyLineHeight: defaultBodyLineHeightDp,
		CodeLineHeight: defaultCodeLineHeightDp,
		CodePadding:    defaultCodePaddingDp,
		ListIndent:     defaultListIndentDp,
		QuoteBarWidth:  defaultQuoteBarWidthDp,
		CornerRadius:   defaultCornerRadiusDp,
		A11yBaseID:     defaultA11yBaseID,
	}
}

// EmitA11y emits semantic nodes for doc's blocks and links into col with
// 0 steady-state allocations.
func (r *Renderer) EmitA11y(col *a11y.Collector, doc *Document, bounds image.Rectangle) {
	if col == nil || doc == nil {
		return
	}
	base := r.A11yBaseID
	if base == 0 {
		base = defaultA11yBaseID
	}
	nextID := base
	for i := range doc.Blocks {
		blk := doc.Blocks[i]
		role := a11y.RoleLabel
		switch blk.Kind {
		case BlockHeading:
			role = a11y.RoleHeading
		case BlockUnorderedList, BlockOrderedList:
			role = a11y.RoleListItem
		case BlockThematicBreak:
			continue
		}
		col.Leaf(a11y.Node{
			ID:     nextID,
			Role:   role,
			Label:  blk.Raw,
			Bounds: bounds,
		})
		nextID++
		inlines := doc.BlockInlines(blk)
		for j := range inlines {
			if inlines[j].Kind == InlineLink {
				col.Leaf(a11y.Node{
					ID:     nextID,
					Role:   a11y.RoleLink,
					Label:  inlines[j].Text,
					Value:  inlines[j].URL,
					Bounds: bounds,
				})
				nextID++
			}
		}
	}
}

// Layout renders doc's blocks vertically inside gtx, painting native chrome
// (code cards, quote accent bars, thematic rules, bullets) and invoking
// renderBlock for text content when non-nil. Steady-state calls perform 0 allocs/op.
func (r *Renderer) Layout(
	gtx layout.Context,
	doc *Document,
	renderBlock func(gtx layout.Context, doc *Document, blk Block) layout.Dimensions,
) layout.Dimensions {
	if doc == nil || len(doc.Blocks) == 0 {
		return layout.Dimensions{}
	}
	maxW := gtx.Constraints.Max.X
	if maxW <= 0 {
		return layout.Dimensions{}
	}

	gapPx := gtx.Dp(orDp(r.BlockGap, defaultBlockGapDp))
	bodyH := gtx.Dp(orDp(r.BodyLineHeight, defaultBodyLineHeightDp))
	codeLineH := gtx.Dp(orDp(r.CodeLineHeight, defaultCodeLineHeightDp))
	codePad := gtx.Dp(orDp(r.CodePadding, defaultCodePaddingDp))
	listIndent := gtx.Dp(orDp(r.ListIndent, defaultListIndentDp))
	quoteBarW := gtx.Dp(orDp(r.QuoteBarWidth, defaultQuoteBarWidthDp))
	radPx := gtx.Dp(orDp(r.CornerRadius, defaultCornerRadiusDp))

	ruleCol := color.NRGBA{R: 255, G: 255, B: 255, A: 28}
	codeBg := color.NRGBA{R: 28, G: 31, B: 36, A: 255}
	codeBorder := color.NRGBA{R: 255, G: 255, B: 255, A: 24}
	quoteBar := color.NRGBA{R: 232, G: 111, B: 58, A: 220}
	quoteBg := color.NRGBA{R: 232, G: 111, B: 58, A: 18}
	bulletCol := color.NRGBA{R: 180, G: 186, B: 196, A: 255}
	if !r.Dark {
		ruleCol = color.NRGBA{R: 15, G: 23, B: 42, A: 28}
		codeBg = color.NRGBA{R: 242, G: 244, B: 247, A: 255}
		codeBorder = color.NRGBA{R: 15, G: 23, B: 42, A: 24}
		quoteBar = color.NRGBA{R: 184, G: 67, B: 22, A: 220}
		quoteBg = color.NRGBA{R: 184, G: 67, B: 22, A: 16}
		bulletCol = color.NRGBA{R: 71, G: 85, B: 105, A: 255}
	}

	y := 0
	for i := range doc.Blocks {
		blk := doc.Blocks[i]
		if i > 0 {
			y += gapPx
		}

		switch blk.Kind {
		case BlockThematicBreak:
			lineY := y + bodyH/4
			paint.FillShape(gtx.Ops, ruleCol, clip.Rect(image.Rect(0, lineY, maxW, lineY+1)).Op())
			y += max(1, bodyH/2)

		case BlockCodeFence:
			lines := countLines(blk.Raw)
			estH := lines*codeLineH + codePad*2
			innerW := max(0, maxW-codePad*2)
			boxH := estH
			if renderBlock != nil {
				// Paint card background & border first using measured or estimated height.
				cardRect := image.Rect(0, y, maxW, y+boxH)
				paint.FillShape(gtx.Ops, codeBg, clip.UniformRRect(cardRect, radPx).Op(gtx.Ops))
				paint.FillShape(gtx.Ops, codeBorder, clip.Stroke{
					Path:  clip.UniformRRect(cardRect, radPx).Path(gtx.Ops),
					Width: 1,
				}.Op())
				off := op.Offset(image.Pt(codePad, y+codePad)).Push(gtx.Ops)
				cgtx := gtx
				cgtx.Constraints = layout.Constraints{Max: image.Pt(innerW, max(0, gtx.Constraints.Max.Y-y-codePad))}
				dims := renderBlock(cgtx, doc, blk)
				off.Pop()
				if dims.Size.Y+codePad*2 > boxH {
					boxH = dims.Size.Y + codePad*2
				}
			} else {
				cardRect := image.Rect(0, y, maxW, y+boxH)
				paint.FillShape(gtx.Ops, codeBg, clip.UniformRRect(cardRect, radPx).Op(gtx.Ops))
				paint.FillShape(gtx.Ops, codeBorder, clip.Stroke{
					Path:  clip.UniformRRect(cardRect, radPx).Path(gtx.Ops),
					Width: 1,
				}.Op())
			}
			y += boxH

		case BlockBlockquote:
			padX := quoteBarW + gtx.Dp(10)
			innerW := max(0, maxW-padX-gtx.Dp(8))
			blkH := bodyH + gtx.Dp(8)
			if renderBlock != nil {
				off := op.Offset(image.Pt(padX, y+gtx.Dp(4))).Push(gtx.Ops)
				cgtx := gtx
				cgtx.Constraints = layout.Constraints{Max: image.Pt(innerW, max(0, gtx.Constraints.Max.Y-y))}
				dims := renderBlock(cgtx, doc, blk)
				off.Pop()
				if dims.Size.Y+gtx.Dp(8) > blkH {
					blkH = dims.Size.Y + gtx.Dp(8)
				}
			}
			paint.FillShape(gtx.Ops, quoteBg, clip.Rect(image.Rect(0, y, maxW, y+blkH)).Op())
			paint.FillShape(gtx.Ops, quoteBar, clip.Rect(image.Rect(0, y, quoteBarW, y+blkH)).Op())
			y += blkH

		case BlockUnorderedList, BlockOrderedList:
			nest := int(blk.Indent/2) * listIndent
			xOff := nest + listIndent
			if blk.Kind == BlockUnorderedList {
				dotR := max(2, gtx.Dp(2))
				cx := nest + listIndent/2
				cy := y + bodyH/2
				paint.FillShape(gtx.Ops, bulletCol, clip.UniformRRect(image.Rect(cx-dotR, cy-dotR, cx+dotR, cy+dotR), dotR).Op(gtx.Ops))
			}
			blkH := bodyH
			if renderBlock != nil {
				innerW := max(0, maxW-xOff)
				off := op.Offset(image.Pt(xOff, y)).Push(gtx.Ops)
				cgtx := gtx
				cgtx.Constraints = layout.Constraints{Max: image.Pt(innerW, max(0, gtx.Constraints.Max.Y-y))}
				dims := renderBlock(cgtx, doc, blk)
				off.Pop()
				if dims.Size.Y > 0 {
					blkH = dims.Size.Y
				}
			}
			y += blkH

		case BlockHeading:
			blkH := headingHeightPx(bodyH, blk.Level)
			if renderBlock != nil {
				off := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
				cgtx := gtx
				cgtx.Constraints = layout.Constraints{Max: image.Pt(maxW, max(0, gtx.Constraints.Max.Y-y))}
				dims := renderBlock(cgtx, doc, blk)
				off.Pop()
				if dims.Size.Y > 0 {
					blkH = dims.Size.Y
				}
			}
			y += blkH

		default: // BlockParagraph
			blkH := bodyH
			if renderBlock != nil {
				off := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
				cgtx := gtx
				cgtx.Constraints = layout.Constraints{Max: image.Pt(maxW, max(0, gtx.Constraints.Max.Y-y))}
				dims := renderBlock(cgtx, doc, blk)
				off.Pop()
				if dims.Size.Y > 0 {
					blkH = dims.Size.Y
				}
			}
			y += blkH
		}
	}

	return layout.Dimensions{Size: image.Pt(maxW, y)}
}

func orDp(v, def unit.Dp) unit.Dp {
	if v > 0 {
		return v
	}
	return def
}

func countLines(s string) int {
	if len(s) == 0 {
		return 1
	}
	lines := 1
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines++
		}
	}
	return lines
}

func headingHeightPx(bodyH int, level uint8) int {
	switch level {
	case 1:
		return bodyH * 17 / 10
	case 2:
		return bodyH * 14 / 10
	case 3:
		return bodyH * 12 / 10
	default:
		return bodyH * 11 / 10
	}
}
