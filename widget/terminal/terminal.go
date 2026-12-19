// SPDX-License-Identifier: Apache-2.0

// Package terminal implements a zero-allocation ANSI/VT100 ring-buffer
// terminal and live build-log console with SGR 16/256/24-bit RGB escape
// parsing, fixed-capacity Scrollback, case-insensitive search filtering,
// follow-tail lock, and a Liquid Glass header bar.
package terminal

import (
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
	defaultLineHeightDp   = unit.Dp(18)
	defaultHeaderHeightDp = unit.Dp(32)
)

// Style holds SGR text attributes parsed from ANSI escape sequences.
type Style struct {
	Fg        color.NRGBA
	Bg        color.NRGBA
	HasFg     bool
	HasBg     bool
	Bold      bool
	Dim       bool
	Italic    bool
	Underline bool
}

// Span describes a styled byte range [Start, End) in a stripped plain line.
type Span struct {
	Start int
	End   int
	Style Style
}

var ansi16 = [16]color.NRGBA{
	{R: 0x18, G: 0x18, B: 0x1B, A: 0xFF}, // 0 black
	{R: 0xEF, G: 0x44, B: 0x44, A: 0xFF}, // 1 red
	{R: 0x22, G: 0xC5, B: 0x5E, A: 0xFF}, // 2 green
	{R: 0xEA, G: 0xB3, B: 0x08, A: 0xFF}, // 3 yellow
	{R: 0x3B, G: 0x82, B: 0xF6, A: 0xFF}, // 4 blue
	{R: 0xA8, G: 0x55, B: 0xF7, A: 0xFF}, // 5 magenta
	{R: 0x06, G: 0xB6, B: 0xD4, A: 0xFF}, // 6 cyan
	{R: 0xE4, G: 0xE4, B: 0xE7, A: 0xFF}, // 7 white
	{R: 0x52, G: 0x52, B: 0x5B, A: 0xFF}, // 8 bright black
	{R: 0xF8, G: 0x71, B: 0x71, A: 0xFF}, // 9 bright red
	{R: 0x4A, G: 0xDE, B: 0x80, A: 0xFF}, // 10 bright green
	{R: 0xFA, G: 0xCC, B: 0x15, A: 0xFF}, // 11 bright yellow
	{R: 0x60, G: 0xA5, B: 0xFA, A: 0xFF}, // 12 bright blue
	{R: 0xC0, G: 0x84, B: 0xFC, A: 0xFF}, // 13 bright magenta
	{R: 0x22, G: 0xD3, B: 0xEE, A: 0xFF}, // 14 bright cyan
	{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}, // 15 bright white
}

// Color256 maps an xterm 256-color index [0..255] to sRGB NRGBA.
func Color256(idx int) color.NRGBA {
	if idx < 0 {
		idx = 0
	} else if idx > 255 {
		idx = 255
	}
	if idx < 16 {
		return ansi16[idx]
	}
	if idx < 232 {
		n := idx - 16
		r := (n / 36) % 6
		g := (n / 6) % 6
		b := n % 6
		conv := func(c int) uint8 {
			if c == 0 {
				return 0
			}
			return uint8(55 + c*40)
		}
		return color.NRGBA{R: conv(r), G: conv(g), B: conv(b), A: 0xFF}
	}
	gray := uint8(8 + (idx-232)*10)
	return color.NRGBA{R: gray, G: gray, B: gray, A: 0xFF}
}

// ParseANSI strips ANSI CSI SGR escape sequences from raw into plainDst and
// emits styled spans into spanDst with 0 heap allocations once buffers have capacity.
func ParseANSI(raw []byte, plainDst []byte, spanDst []Span) ([]byte, []Span) {
	plainDst = plainDst[:0]
	spanDst = spanDst[:0]
	var cur Style
	spanStart := 0

	var params [16]int
	i := 0
	n := len(raw)
	for i < n {
		if raw[i] == 0x1b && i+1 < n && raw[i+1] == '[' {
			if len(plainDst) > spanStart {
				spanDst = append(spanDst, Span{Start: spanStart, End: len(plainDst), Style: cur})
			}
			i += 2
			pCount := 0
			val := 0
			hasDigit := false
			for i < n {
				b := raw[i]
				if b >= '0' && b <= '9' {
					val = val*10 + int(b-'0')
					hasDigit = true
					i++
					continue
				}
				if b == ';' {
					if pCount < len(params) {
						params[pCount] = val
						pCount++
					}
					val = 0
					hasDigit = false
					i++
					continue
				}
				if b >= 0x40 && b <= 0x7e {
					if hasDigit || pCount > 0 {
						if pCount < len(params) {
							params[pCount] = val
							pCount++
						}
					}
					if b == 'm' {
						applySGR(&cur, params[:pCount])
					}
					i++
					break
				}
				i++
			}
			spanStart = len(plainDst)
			continue
		}
		plainDst = append(plainDst, raw[i])
		i++
	}
	if len(plainDst) > spanStart {
		spanDst = append(spanDst, Span{Start: spanStart, End: len(plainDst), Style: cur})
	}
	return plainDst, spanDst
}

func applySGR(st *Style, params []int) {
	if len(params) == 0 {
		*st = Style{}
		return
	}
	for i := 0; i < len(params); i++ {
		code := params[i]
		switch {
		case code == 0:
			*st = Style{}
		case code == 1:
			st.Bold = true
		case code == 2:
			st.Dim = true
		case code == 3:
			st.Italic = true
		case code == 4:
			st.Underline = true
		case code == 22:
			st.Bold = false
			st.Dim = false
		case code == 23:
			st.Italic = false
		case code == 24:
			st.Underline = false
		case code >= 30 && code <= 37:
			st.Fg = ansi16[code-30]
			st.HasFg = true
		case code == 39:
			st.HasFg = false
		case code >= 40 && code <= 47:
			st.Bg = ansi16[code-40]
			st.HasBg = true
		case code == 49:
			st.HasBg = false
		case code >= 90 && code <= 97:
			st.Fg = ansi16[8+(code-90)]
			st.HasFg = true
		case code >= 100 && code <= 107:
			st.Bg = ansi16[8+(code-100)]
			st.HasBg = true
		case code == 38 || code == 48:
			isFg := code == 38
			if i+1 < len(params) {
				mode := params[i+1]
				if mode == 5 && i+2 < len(params) {
					c := Color256(params[i+2])
					if isFg {
						st.Fg, st.HasFg = c, true
					} else {
						st.Bg, st.HasBg = c, true
					}
					i += 2
				} else if mode == 2 && i+4 < len(params) {
					c := color.NRGBA{
						R: uint8(clampByte(params[i+2])),
						G: uint8(clampByte(params[i+3])),
						B: uint8(clampByte(params[i+4])),
						A: 0xFF,
					}
					if isFg {
						st.Fg, st.HasFg = c, true
					} else {
						st.Bg, st.HasBg = c, true
					}
					i += 4
				}
			}
		}
	}
}

func clampByte(v int) int {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

// Scrollback is a fixed-capacity ring buffer of raw ANSI lines with reusable
// per-slot byte slices.
type Scrollback struct {
	lines [][]byte
	head  int
	count int
	cur   []byte // partial line accumulator for io.Writer streaming
}

// NewScrollback allocates a Scrollback ring buffer holding up to capLines lines.
func NewScrollback(capLines int) *Scrollback {
	if capLines < 1 {
		capLines = 1
	}
	return &Scrollback{
		lines: make([][]byte, capLines),
		cur:   make([]byte, 0, 256),
	}
}

// Cap returns the ring buffer capacity.
func (s *Scrollback) Cap() int {
	if s == nil {
		return 0
	}
	return len(s.lines)
}

// Len returns the number of stored lines.
func (s *Scrollback) Len() int {
	if s == nil {
		return 0
	}
	return s.count
}

// Clear resets the scrollback while preserving slot slice capacities.
func (s *Scrollback) Clear() {
	if s == nil {
		return
	}
	s.head = 0
	s.count = 0
	s.cur = s.cur[:0]
}

// AppendLine copies line into the next ring slot, reusing slot capacity.
func (s *Scrollback) AppendLine(line []byte) {
	if s == nil {
		return
	}
	capN := len(s.lines)
	if capN <= 0 {
		return
	}
	var slot int
	if s.count < capN {
		slot = (s.head + s.count) % capN
		s.count++
	} else {
		slot = s.head
		s.head = (s.head + 1) % capN
	}
	dst := s.lines[slot][:0]
	dst = append(dst, line...)
	s.lines[slot] = dst
}

// Write implements io.Writer, splitting incoming byte streams on '\n'.
func (s *Scrollback) Write(p []byte) (int, error) {
	if s == nil {
		return len(p), nil
	}
	for _, b := range p {
		if b == '\n' {
			if len(s.cur) > 0 && s.cur[len(s.cur)-1] == '\r' {
				s.cur = s.cur[:len(s.cur)-1]
			}
			s.AppendLine(s.cur)
			s.cur = s.cur[:0]
		} else {
			s.cur = append(s.cur, b)
		}
	}
	return len(p), nil
}

// Line returns the i-th logical line (0 = oldest, Len()-1 = newest).
func (s *Scrollback) Line(i int) []byte {
	if s == nil {
		return nil
	}
	capN := len(s.lines)
	if capN <= 0 || i < 0 || i >= s.count {
		return nil
	}
	idx := (s.head + i) % capN
	return s.lines[idx]
}

// Terminal renders a Scrollback console with a Liquid Glass header bar,
// follow-tail lock, search highlighting, and O(visible_lines) ANSI parsing at
// 0 allocs/frame steady-state.
type Terminal struct {
	Scrollback   *Scrollback
	LineHeight   unit.Dp
	HeaderHeight unit.Dp
	ScrollY      float32
	FollowTail   bool
	SearchQuery  []byte
	Dark         bool
	GlassHeader  bool

	plainBuf      []byte
	spans         []Span
	headerGlassOp paint.LiquidGlassOp
}

// New returns a Terminal backed by a fixed-capacity Scrollback ring buffer.
func New(capLines int) *Terminal {
	return &Terminal{
		Scrollback:   NewScrollback(capLines),
		LineHeight:   defaultLineHeightDp,
		HeaderHeight: defaultHeaderHeightDp,
		FollowTail:   true,
		Dark:         true,
		GlassHeader:  true,
		plainBuf:     make([]byte, 0, 512),
		spans:        make([]Span, 0, 32),
	}
}

// Write appends streaming bytes directly to the terminal's Scrollback.
func (t *Terminal) Write(p []byte) (int, error) {
	if t == nil || t.Scrollback == nil {
		return len(p), nil
	}
	return t.Scrollback.Write(p)
}

// SetSearch sets the case-insensitive search highlight query.
func (t *Terminal) SetSearch(q []byte) {
	if t != nil {
		t.SearchQuery = q
	}
}

func (t *Terminal) visibleRange(linePx, bodyH int) (int, int) {
	total := t.Scrollback.Len()
	if total == 0 || linePx <= 0 || bodyH <= 0 {
		return 0, 0
	}
	maxScroll := float32(max(0, total*linePx-bodyH))
	if t.FollowTail {
		t.ScrollY = maxScroll
	} else {
		if t.ScrollY < 0 {
			t.ScrollY = 0
		} else if t.ScrollY > maxScroll {
			t.ScrollY = maxScroll
		}
	}
	first := int(t.ScrollY) / linePx
	if first < 0 {
		first = 0
	}
	last := first + bodyH/linePx + 2
	if last > total {
		last = total
	}
	return first, last
}

// Layout draws the Liquid Glass header bar and visible ANSI-parsed scrollback
// lines at 0 allocs/frame steady-state.
func (t *Terminal) Layout(
	gtx layout.Context,
	renderHeader func(gtx layout.Context) layout.Dimensions,
	renderLine func(gtx layout.Context, lineIdx int, plain []byte, spans []Span) layout.Dimensions,
) layout.Dimensions {
	if t == nil || t.Scrollback == nil {
		return layout.Dimensions{}
	}
	full := gtx.Constraints.Max
	if full.X <= 0 || full.Y <= 0 {
		return layout.Dimensions{Size: full}
	}

	bg := color.NRGBA{R: 13, G: 15, B: 19, A: 255}
	matchBg := color.NRGBA{R: 232, G: 111, B: 58, A: 64}
	rim := color.NRGBA{R: 255, G: 255, B: 255, A: 24}
	if !t.Dark {
		bg = color.NRGBA{R: 248, G: 248, B: 245, A: 255}
		matchBg = color.NRGBA{R: 184, G: 67, B: 22, A: 48}
		rim = color.NRGBA{R: 15, G: 23, B: 42, A: 24}
	}

	st := clip.Rect(image.Rectangle{Max: full}).Push(gtx.Ops)
	paint.FillShape(gtx.Ops, bg, clip.Rect(image.Rectangle{Max: full}).Op())

	hdrDp := t.HeaderHeight
	if hdrDp <= 0 {
		hdrDp = defaultHeaderHeightDp
	}
	hdrH := min(full.Y, gtx.Dp(hdrDp))
	if hdrH > 0 {
		hdrRect := image.Rectangle{Max: image.Pt(full.X, hdrH)}
		if t.GlassHeader {
			t.headerGlassOp.Size = hdrRect.Max
			t.headerGlassOp.Params = liquidglass.ParamsForStyle(liquidglass.StyleDarkObsidian, t.Dark, 0.25, 0)
			gst := clip.Rect(hdrRect).Push(gtx.Ops)
			t.headerGlassOp.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			gst.Pop()
		}
		paint.FillShape(gtx.Ops, rim, clip.Rect(image.Rect(0, hdrH-1, full.X, hdrH)).Op())
		if renderHeader != nil {
			hgtx := gtx
			hgtx.Constraints = layout.Exact(hdrRect.Max)
			renderHeader(hgtx)
		}
	}

	bodyH := max(0, full.Y-hdrH)
	lineDp := t.LineHeight
	if lineDp <= 0 {
		lineDp = defaultLineHeightDp
	}
	linePx := max(1, gtx.Dp(lineDp))
	first, last := t.visibleRange(linePx, bodyH)
	scrollOff := int(t.ScrollY)
	charW := max(1, gtx.Dp(unit.Dp(7)))
	padX := gtx.Dp(10)

	bodyOff := op.Offset(image.Pt(0, hdrH)).Push(gtx.Ops)
	bodyClip := clip.Rect(image.Rectangle{Max: image.Pt(full.X, bodyH)}).Push(gtx.Ops)
	for idx := first; idx < last; idx++ {
		raw := t.Scrollback.Line(idx)
		t.plainBuf, t.spans = ParseANSI(raw, t.plainBuf, t.spans)
		y := idx*linePx - scrollOff
		if len(t.SearchQuery) > 0 {
			if mIdx := indexASCIIFold(t.plainBuf, t.SearchQuery); mIdx >= 0 {
				mx0 := padX + mIdx*charW
				mx1 := min(full.X, mx0+len(t.SearchQuery)*charW)
				if mx1 > mx0 {
					paint.FillShape(gtx.Ops, matchBg, clip.Rect(image.Rect(mx0, y+1, mx1, y+linePx-1)).Op())
				}
			}
		}
		if renderLine != nil {
			lgtx := gtx
			lgtx.Constraints = layout.Exact(image.Pt(max(0, full.X-2*padX), linePx))
			off := op.Offset(image.Pt(padX, y)).Push(gtx.Ops)
			renderLine(lgtx, idx, t.plainBuf, t.spans)
			off.Pop()
		}
	}
	bodyClip.Pop()
	bodyOff.Pop()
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
