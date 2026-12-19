// SPDX-License-Identifier: Apache-2.0

// Package codeview implements a zero-allocation virtualized 100,000+-line
// syntax-highlighted code, log, and diff viewer. SetText pre-indexes line byte
// offsets once so steady-state scrolling, tokenization (Go/JSON/STK/Log/Diff),
// search highlighting, line-number gutter, and Liquid Glass scroll-thumb
// rendering run in O(visible_lines) with 0 allocs/frame.
package codeview

import (
	"bytes"
	"image"
	"image/color"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
)

const (
	defaultLineHeightDp  = unit.Dp(20)
	defaultGutterWidthDp = unit.Dp(56)
	defaultThumbWidthDp  = unit.Dp(8)
)

// Lang selects the lightweight zero-alloc line tokenizer.
type Lang uint8

const (
	LangPlain Lang = iota
	LangGo
	LangJSON
	LangSTK
	LangLog
	LangDiff
)

// TokenKind identifies the syntax highlight category of a byte span.
type TokenKind uint8

const (
	TokPlain TokenKind = iota
	TokKeyword
	TokString
	TokComment
	TokNumber
	TokTag
	TokError
	TokWarn
	TokInfo
	TokDiffAdd
	TokDiffDel
	TokDiffHunk
)

// Token describes a single syntax-highlighted byte range [Start, End) in a line.
type Token struct {
	Start int
	End   int
	Kind  TokenKind
}

// ColorForToken returns a Precision Dark or Technical Daylight color for k.
func ColorForToken(k TokenKind, dark bool) color.NRGBA {
	if dark {
		switch k {
		case TokKeyword:
			return color.NRGBA{R: 0xE8, G: 0x6F, B: 0x3A, A: 0xFF} // Signal Orange
		case TokString:
			return color.NRGBA{R: 0x34, G: 0xD3, B: 0x99, A: 0xFF}
		case TokComment:
			return color.NRGBA{R: 0x71, G: 0x71, B: 0x7A, A: 0xFF}
		case TokNumber:
			return color.NRGBA{R: 0x60, G: 0xA5, B: 0xFA, A: 0xFF}
		case TokTag:
			return color.NRGBA{R: 0xC0, G: 0x84, B: 0xFC, A: 0xFF}
		case TokError, TokDiffDel:
			return color.NRGBA{R: 0xF8, G: 0x71, B: 0x71, A: 0xFF}
		case TokWarn:
			return color.NRGBA{R: 0xFB, G: 0xBF, B: 0x24, A: 0xFF}
		case TokInfo, TokDiffHunk:
			return color.NRGBA{R: 0x38, G: 0xBD, B: 0xF8, A: 0xFF}
		case TokDiffAdd:
			return color.NRGBA{R: 0x4A, G: 0xDE, B: 0x80, A: 0xFF}
		default:
			return color.NRGBA{R: 0xE4, G: 0xE4, B: 0xE7, A: 0xFF}
		}
	}
	switch k {
	case TokKeyword:
		return color.NRGBA{R: 0xB8, G: 0x43, B: 0x16, A: 0xFF}
	case TokString:
		return color.NRGBA{R: 0x04, G: 0x78, B: 0x57, A: 0xFF}
	case TokComment:
		return color.NRGBA{R: 0x64, G: 0x74, B: 0x8B, A: 0xFF}
	case TokNumber:
		return color.NRGBA{R: 0x1D, G: 0x4E, B: 0xD8, A: 0xFF}
	case TokTag:
		return color.NRGBA{R: 0x7E, G: 0x22, B: 0xCE, A: 0xFF}
	case TokError, TokDiffDel:
		return color.NRGBA{R: 0xDC, G: 0x26, B: 0x26, A: 0xFF}
	case TokWarn:
		return color.NRGBA{R: 0xB4, G: 0x53, B: 0x09, A: 0xFF}
	case TokInfo, TokDiffHunk:
		return color.NRGBA{R: 0x03, G: 0x69, B: 0xA1, A: 0xFF}
	case TokDiffAdd:
		return color.NRGBA{R: 0x15, G: 0x80, B: 0x3D, A: 0xFF}
	default:
		return color.NRGBA{R: 0x18, G: 0x18, B: 0x1B, A: 0xFF}
	}
}

// CodeView is a virtualized 100k+-line code/log/diff viewer with pre-indexed
// line offsets and reusable token buffers for 0 allocs/frame steady-state.
type CodeView struct {
	Lang        Lang
	LineHeight  unit.Dp
	GutterWidth unit.Dp
	ScrollY     float32
	ActiveLine  int // 0-based active line (-1 if none)
	SearchQuery []byte
	Dark        bool
	GlassThumb  bool

	text         []byte
	lineStarts   []int
	lineEnds     []int
	tokens       []Token
	thumbGlassOp paint.LiquidGlassOp
}

// New returns a CodeView configured for lang with Precision Dark defaults.
func New(lang Lang) *CodeView {
	return &CodeView{
		Lang:        lang,
		LineHeight:  defaultLineHeightDp,
		GutterWidth: defaultGutterWidthDp,
		ActiveLine:  -1,
		Dark:        true,
		GlassThumb:  true,
		tokens:      make([]Token, 0, 64),
	}
}

// SetText indexes all line byte offsets in src in a single O(N) pass.
func (cv *CodeView) SetText(src []byte) {
	if cv == nil {
		return
	}
	cv.text = src
	cv.lineStarts = cv.lineStarts[:0]
	cv.lineEnds = cv.lineEnds[:0]
	if len(src) == 0 {
		return
	}
	start := 0
	for i, b := range src {
		if b == '\n' {
			end := i
			if end > start && src[end-1] == '\r' {
				end--
			}
			cv.lineStarts = append(cv.lineStarts, start)
			cv.lineEnds = append(cv.lineEnds, end)
			start = i + 1
		}
	}
	if start < len(src) {
		cv.lineStarts = append(cv.lineStarts, start)
		cv.lineEnds = append(cv.lineEnds, len(src))
	}
}

// LineCount returns the total number of indexed lines.
func (cv *CodeView) LineCount() int {
	if cv == nil {
		return 0
	}
	return len(cv.lineStarts)
}

// LineBytes returns a zero-copy subslice of line idx (0-based).
func (cv *CodeView) LineBytes(idx int) []byte {
	if cv == nil || idx < 0 || idx >= len(cv.lineStarts) || idx >= len(cv.lineEnds) {
		return nil
	}
	s := cv.lineStarts[idx]
	e := cv.lineEnds[idx]
	if s < 0 || e < s || e > len(cv.text) {
		return nil
	}
	return cv.text[s:e]
}

// SetSearch updates the zero-alloc byte search query.
func (cv *CodeView) SetSearch(q []byte) {
	if cv != nil {
		cv.SearchQuery = q
	}
}

func (cv *CodeView) visibleRange(linePx, viewportH int) (int, int) {
	total := len(cv.lineStarts)
	if total == 0 || linePx <= 0 || viewportH <= 0 {
		return 0, 0
	}
	maxScroll := float32(max(0, total*linePx-viewportH))
	if cv.ScrollY < 0 {
		cv.ScrollY = 0
	} else if cv.ScrollY > maxScroll {
		cv.ScrollY = maxScroll
	}
	first := int(cv.ScrollY) / linePx
	if first < 0 {
		first = 0
	}
	last := first + viewportH/linePx + 2
	if last > total {
		last = total
	}
	return first, last
}

// Layout draws only the O(visible_lines) rows intersecting the viewport,
// running the zero-alloc tokenizer, gutter, search highlights, and Liquid Glass
// scroll thumb at 0 allocs/frame steady-state.
func (cv *CodeView) Layout(
	gtx layout.Context,
	renderLine func(gtx layout.Context, lineNum int, line []byte, tokens []Token, gutterWidthPx int) layout.Dimensions,
) layout.Dimensions {
	if cv == nil {
		return layout.Dimensions{}
	}
	full := gtx.Constraints.Max
	if full.X <= 0 || full.Y <= 0 {
		return layout.Dimensions{Size: full}
	}

	bg := color.NRGBA{R: 15, G: 17, B: 21, A: 255}
	gutterBg := color.NRGBA{R: 20, G: 22, B: 27, A: 255}
	divCol := color.NRGBA{R: 255, G: 255, B: 255, A: 18}
	activeBg := color.NRGBA{R: 255, G: 255, B: 255, A: 14}
	matchBg := color.NRGBA{R: 232, G: 111, B: 58, A: 64}
	if !cv.Dark {
		bg = color.NRGBA{R: 250, G: 250, B: 248, A: 255}
		gutterBg = color.NRGBA{R: 242, G: 242, B: 238, A: 255}
		divCol = color.NRGBA{R: 15, G: 23, B: 42, A: 20}
		activeBg = color.NRGBA{R: 15, G: 23, B: 42, A: 12}
		matchBg = color.NRGBA{R: 184, G: 67, B: 22, A: 48}
	}

	st := clip.Rect(image.Rectangle{Max: full}).Push(gtx.Ops)
	paint.FillShape(gtx.Ops, bg, clip.Rect(image.Rectangle{Max: full}).Op())

	gutterDp := cv.GutterWidth
	if gutterDp <= 0 {
		gutterDp = defaultGutterWidthDp
	}
	gutterPx := min(full.X/2, gtx.Dp(gutterDp))
	if gutterPx > 0 {
		paint.FillShape(gtx.Ops, gutterBg, clip.Rect(image.Rect(0, 0, gutterPx, full.Y)).Op())
		paint.FillShape(gtx.Ops, divCol, clip.Rect(image.Rect(gutterPx, 0, gutterPx+1, full.Y)).Op())
	}

	lineDp := cv.LineHeight
	if lineDp <= 0 {
		lineDp = defaultLineHeightDp
	}
	linePx := max(1, gtx.Dp(lineDp))
	first, last := cv.visibleRange(linePx, full.Y)
	scrollOff := int(cv.ScrollY)
	charW := max(1, gtx.Dp(unit.Dp(7)))

	for idx := first; idx < last; idx++ {
		line := cv.LineBytes(idx)
		y := idx*linePx - scrollOff
		if idx == cv.ActiveLine {
			paint.FillShape(gtx.Ops, activeBg, clip.Rect(image.Rect(gutterPx+1, y, full.X, y+linePx)).Op())
		}
		if len(cv.SearchQuery) > 0 {
			if mIdx := indexASCIIFold(line, cv.SearchQuery); mIdx >= 0 {
				mx0 := gutterPx + 8 + mIdx*charW
				mx1 := min(full.X, mx0+len(cv.SearchQuery)*charW)
				if mx1 > mx0 {
					paint.FillShape(gtx.Ops, matchBg, clip.Rect(image.Rect(mx0, y+1, mx1, y+linePx-1)).Op())
				}
			}
		}
		cv.tokens = TokenizeLine(cv.Lang, line, cv.tokens[:0])
		if renderLine != nil {
			lgtx := gtx
			lgtx.Constraints = layout.Exact(image.Pt(full.X, linePx))
			off := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
			renderLine(lgtx, idx+1, line, cv.tokens, gutterPx)
			off.Pop()
		}
	}

	// Liquid Glass scroll thumb.
	totalH := len(cv.lineStarts) * linePx
	if totalH > full.Y && full.Y > 0 {
		thumbW := gtx.Dp(defaultThumbWidthDp)
		thumbH := max(gtx.Dp(24), (full.Y*full.Y)/totalH)
		maxScroll := totalH - full.Y
		trackH := max(1, full.Y-thumbH)
		thumbY := 0
		if maxScroll > 0 {
			thumbY = int(cv.ScrollY) * trackH / maxScroll
		}
		thumbRect := image.Rectangle{Max: image.Pt(thumbW, thumbH)}
		thumbPos := image.Pt(max(0, full.X-thumbW-gtx.Dp(4)), thumbY)
		tOff := op.Offset(thumbPos).Push(gtx.Ops)
		rad := thumbW / 2
		if cv.GlassThumb {
			cv.thumbGlassOp.Size = thumbRect.Max
			cv.thumbGlassOp.Params = liquidglass.ParamsForStyle(liquidglass.StyleClear, cv.Dark, 0.25, float32(rad))
			gst := clip.UniformRRect(thumbRect, rad).Push(gtx.Ops)
			cv.thumbGlassOp.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			gst.Pop()
		} else {
			paint.FillShape(gtx.Ops, color.NRGBA{R: 255, G: 255, B: 255, A: 72}, clip.Rect(thumbRect).Op())
		}
		tOff.Pop()
	}

	st.Pop()
	return layout.Dimensions{Size: full}
}

func indexASCIIFold(haystack, needle []byte) int {
	nLen := len(needle)
	if nLen == 0 || nLen > len(haystack) {
		return -1
	}
	limit := len(haystack) - nLen
	for i := 0; i <= limit; i++ {
		matched := true
		for j := 0; j < nLen; j++ {
			a := haystack[i+j]
			b := needle[j]
			if a >= 'A' && a <= 'Z' {
				a += 'a' - 'A'
			}
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				matched = false
				break
			}
		}
		if matched {
			return i
		}
	}
	return -1
}

// TokenizeLine tokenizes a single line into dst with 0 heap allocations once
// dst has capacity.
func TokenizeLine(lang Lang, line []byte, dst []Token) []Token {
	dst = dst[:0]
	n := len(line)
	if n == 0 {
		return dst
	}
	if lang == LangDiff {
		switch line[0] {
		case '+':
			return append(dst, Token{Start: 0, End: n, Kind: TokDiffAdd})
		case '-':
			return append(dst, Token{Start: 0, End: n, Kind: TokDiffDel})
		case '@':
			return append(dst, Token{Start: 0, End: n, Kind: TokDiffHunk})
		default:
			return append(dst, Token{Start: 0, End: n, Kind: TokPlain})
		}
	}
	if lang == LangPlain {
		return append(dst, Token{Start: 0, End: n, Kind: TokPlain})
	}

	i := 0
	for i < n {
		b := line[i]
		// Comments (// for Go).
		if lang == LangGo && b == '/' && i+1 < n && line[i+1] == '/' {
			return append(dst, Token{Start: i, End: n, Kind: TokComment})
		}
		// STK section delimiter (---).
		if lang == LangSTK && i == 0 && n >= 3 && line[0] == '-' && line[1] == '-' && line[2] == '-' {
			return append(dst, Token{Start: 0, End: n, Kind: TokKeyword})
		}
		// STK tags <...>
		if lang == LangSTK && b == '<' {
			start := i
			i++
			for i < n && line[i] != '>' {
				i++
			}
			if i < n {
				i++
			}
			dst = append(dst, Token{Start: start, End: i, Kind: TokTag})
			continue
		}
		// Quoted strings ("..." or `...`).
		if b == '"' || (lang == LangGo && b == '`') {
			q := b
			start := i
			i++
			for i < n {
				if line[i] == '\\' && q == '"' && i+1 < n {
					i += 2
					continue
				}
				if line[i] == q {
					i++
					break
				}
				i++
			}
			dst = append(dst, Token{Start: start, End: i, Kind: TokString})
			continue
		}
		// Numbers.
		if b >= '0' && b <= '9' {
			start := i
			i++
			for i < n && ((line[i] >= '0' && line[i] <= '9') || line[i] == '.' || line[i] == 'x' || line[i] == 'X' || (line[i] >= 'a' && line[i] <= 'f') || (line[i] >= 'A' && line[i] <= 'F') || line[i] == '_') {
				i++
			}
			dst = append(dst, Token{Start: start, End: i, Kind: TokNumber})
			continue
		}
		// Identifiers / Keywords / Severity tags.
		if isIdentStart(b) {
			start := i
			i++
			for i < n && isIdentCont(line[i]) {
				i++
			}
			word := line[start:i]
			kind := classifyWord(lang, word)
			dst = append(dst, Token{Start: start, End: i, Kind: kind})
			continue
		}
		// Plain punctuation / whitespace run.
		start := i
		i++
		for i < n && !isIdentStart(line[i]) && !(line[i] >= '0' && line[i] <= '9') && line[i] != '"' && line[i] != '<' && !(lang == LangGo && (line[i] == '`' || (line[i] == '/' && i+1 < n && line[i+1] == '/'))) {
			i++
		}
		dst = append(dst, Token{Start: start, End: i, Kind: TokPlain})
	}
	return dst
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentCont(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}

func classifyWord(lang Lang, w []byte) TokenKind {
	switch lang {
	case LangGo:
		if isGoKeyword(w) {
			return TokKeyword
		}
	case LangJSON:
		if bytes.Equal(w, []byte("true")) || bytes.Equal(w, []byte("false")) || bytes.Equal(w, []byte("null")) {
			return TokKeyword
		}
	case LangLog:
		if bytes.Equal(w, []byte("ERROR")) || bytes.Equal(w, []byte("FATAL")) || bytes.Equal(w, []byte("PANIC")) {
			return TokError
		}
		if bytes.Equal(w, []byte("WARN")) || bytes.Equal(w, []byte("WARNING")) {
			return TokWarn
		}
		if bytes.Equal(w, []byte("INFO")) || bytes.Equal(w, []byte("DEBUG")) {
			return TokInfo
		}
	}
	return TokPlain
}

func isGoKeyword(w []byte) bool {
	switch len(w) {
	case 2:
		return bytes.Equal(w, []byte("if")) || bytes.Equal(w, []byte("go"))
	case 3:
		return bytes.Equal(w, []byte("for")) || bytes.Equal(w, []byte("var")) || bytes.Equal(w, []byte("map")) || bytes.Equal(w, []byte("nil"))
	case 4:
		return bytes.Equal(w, []byte("func")) || bytes.Equal(w, []byte("type")) || bytes.Equal(w, []byte("else")) || bytes.Equal(w, []byte("case")) || bytes.Equal(w, []byte("chan")) || bytes.Equal(w, []byte("true"))
	case 5:
		return bytes.Equal(w, []byte("range")) || bytes.Equal(w, []byte("const")) || bytes.Equal(w, []byte("defer")) || bytes.Equal(w, []byte("false"))
	case 6:
		return bytes.Equal(w, []byte("return")) || bytes.Equal(w, []byte("struct")) || bytes.Equal(w, []byte("switch")) || bytes.Equal(w, []byte("import")) || bytes.Equal(w, []byte("select"))
	case 7:
		return bytes.Equal(w, []byte("package")) || bytes.Equal(w, []byte("default"))
	case 9:
		return bytes.Equal(w, []byte("interface"))
	default:
		return false
	}
}
