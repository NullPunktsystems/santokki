// SPDX-License-Identifier: Unlicense OR MIT

package text

import (
	"unicode/utf8"

	giofont "github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/io/system"
	"github.com/go-text/typesetting/font"
	"golang.org/x/image/math/fixed"
)

const (
	fastMaxBytes = 128
	fastDegree   = 128 // slot for UTF-8 degree sign '°' (U+00B0)
	fastTableLen = 129
)

// fastTelemetryAllowed marks ASCII bytes eligible for the zero-alloc tabular
// telemetry/numeric shaping fast path (digits, separators, units, coordinates).
var fastTelemetryAllowed = func() [128]bool {
	var t [128]bool
	for c := byte('0'); c <= '9'; c++ {
		t[c] = true
	}
	for _, c := range []byte(" .,-+:/%|()[]msfpHzkMGXYZ") {
		t[c] = true
	}
	return t
}()

type fastTableKey struct {
	font            giofont.Font
	ppem            fixed.Int26_6
	locale          system.Locale
	lineHeight      fixed.Int26_6
	lineHeightScale float32
}

type fastDigitTable struct {
	valid      bool
	key        fastTableKey
	face       *font.Face
	ascent     fixed.Int26_6
	descent    fixed.Int26_6
	lineHeight fixed.Int26_6
	direction  system.TextDirection
	glyphs     [fastTableLen]glyph
	populated  [fastTableLen]bool
	// eligible is false if the font face fails single-glyph invariant checks.
	eligible [fastTableLen]bool
}

type fastDigitState struct {
	disabled   bool
	tables     [8]fastDigitTable
	nextVictim int
	glyphsBuf  []glyph
	runsBuf    [1]runLayout
	visBuf     [1]int
	linesBuf   [1]line
}

// isFastTelemetryString reports whether s consists exclusively of eligible
// tabular numeric/telemetry characters with no leading/trailing spaces or
// control characters.
func isFastTelemetryString(s string) bool {
	n := len(s)
	if n == 0 || n > fastMaxBytes {
		return false
	}
	if s[n-1] == ' ' {
		return false
	}
	for i := 0; i < n; i++ {
		b := s[i]
		if b < utf8.RuneSelf {
			if !fastTelemetryAllowed[b] {
				return false
			}
			continue
		}
		// Allow UTF-8 degree sign '°' (0xC2 0xB0).
		if b == 0xC2 && i+1 < n && s[i+1] == 0xB0 {
			i++
			continue
		}
		return false
	}
	return true
}

func (l *Shaper) getFastDigitTable(params Parameters) *fastDigitTable {
	key := fastTableKey{
		font:            params.Font,
		ppem:            params.PxPerEm,
		locale:          params.Locale,
		lineHeight:      params.LineHeight,
		lineHeightScale: params.LineHeightScale,
	}
	for i := range l.fastDigits.tables {
		t := &l.fastDigits.tables[i]
		if t.valid && t.key == key {
			return t
		}
	}
	// Allocate/evict a slot and seed line metrics using '0'.
	slot := l.fastDigits.nextVictim
	l.fastDigits.nextVictim = (slot + 1) & 7
	t := &l.fastDigits.tables[slot]
	*t = fastDigitTable{
		valid: true,
		key:   key,
	}
	if !l.populateFastSlot(t, params, '0', '0') {
		t.valid = false
		return nil
	}
	for c := byte('1'); c <= '9'; c++ {
		l.populateFastSlot(t, params, int(c), rune(c))
	}
	return t
}

func (l *Shaper) populateFastSlot(t *fastDigitTable, params Parameters, slot int, r rune) bool {
	if t.populated[slot] {
		return t.eligible[slot]
	}
	t.populated[slot] = true
	p := params
	p.MinWidth = 0
	p.MaxWidth = 1 << 20
	p.MaxLines = 1
	p.forceTruncate = false
	p.DisableSpaceTrim = true

	var buf [1]rune
	buf[0] = r
	doc := l.shaper.LayoutRunes(p, buf[:])
	if len(doc.lines) != 1 || len(doc.lines[0].runs) != 1 || len(doc.lines[0].runs[0].Glyphs) != 1 {
		t.eligible[slot] = false
		return false
	}
	ln := doc.lines[0]
	run := ln.runs[0]
	if t.face == nil {
		t.face = run.face
		t.ascent = ln.ascent
		t.descent = ln.descent
		t.lineHeight = ln.lineHeight
		t.direction = ln.direction
	} else if run.face != t.face || ln.direction != t.direction {
		// Fallback face mismatch: defer to full HarfBuzz shaper for mixed-face strings.
		t.eligible[slot] = false
		return false
	}
	g := run.Glyphs[0]
	g.clusterIndex = 0
	g.glyphCount = 1
	g.runeCount = 1
	t.glyphs[slot] = g
	t.eligible[slot] = true
	return true
}

// tryFastTelemetryLayout shapes single-line ASCII numeric/telemetry HUD strings
// directly from the per-(Font, PxPerEm) cached glyph table in O(len(str)) time
// and 0 heap allocations, falling back to full HarfBuzz shaping if wrapping,
// truncation, mixed fallback faces, or non-telemetry characters are encountered.
func (l *Shaper) tryFastTelemetryLayout(params Parameters, str string) bool {
	if l.fastDigits.disabled || params.Locale.Direction == system.RTL {
		return false
	}
	if !isFastTelemetryString(str) {
		return false
	}
	tbl := l.getFastDigitTable(params)
	if tbl == nil {
		return false
	}

	if cap(l.fastDigits.glyphsBuf) < len(str) {
		l.fastDigits.glyphsBuf = make([]glyph, 0, max(len(str), fastMaxBytes))
	}
	glyphs := l.fastDigits.glyphsBuf[:0]

	var totalAdv fixed.Int26_6
	runeIdx := 0
	for i := 0; i < len(str); i++ {
		b := str[i]
		slot := int(b)
		r := rune(b)
		if b == 0xC2 && i+1 < len(str) && str[i+1] == 0xB0 {
			slot = fastDegree
			r = '°'
			i++
		}
		if !tbl.populated[slot] {
			if !l.populateFastSlot(tbl, params, slot, r) {
				return false
			}
		} else if !tbl.eligible[slot] {
			return false
		}
		g := tbl.glyphs[slot]
		g.clusterIndex = runeIdx
		glyphs = append(glyphs, g)
		totalAdv += g.advance
		runeIdx++
	}
	l.fastDigits.glyphsBuf = glyphs

	if params.MaxWidth > 0 && totalAdv.Ceil() > params.MaxWidth {
		// Needs wrapping or truncation: defer to full shaper.
		return false
	}

	l.fastDigits.runsBuf[0] = runLayout{
		VisualPosition: 0,
		X:              0,
		Glyphs:         glyphs,
		Runes:          Range{Count: runeIdx, Offset: 0},
		Advance:        totalAdv,
		PPEM:           params.PxPerEm,
		Direction:      tbl.direction,
		face:           tbl.face,
	}
	l.fastDigits.visBuf[0] = 0
	l.fastDigits.linesBuf[0] = line{
		runs:        l.fastDigits.runsBuf[:1],
		visualOrder: l.fastDigits.visBuf[:1],
		width:       totalAdv,
		ascent:      tbl.ascent,
		descent:     tbl.descent,
		lineHeight:  tbl.lineHeight,
		direction:   tbl.direction,
		runeCount:   runeIdx,
	}

	alignW := max(params.MinWidth, totalAdv.Ceil())
	if params.MaxWidth > 0 && alignW > params.MaxWidth {
		alignW = params.MaxWidth
	}
	l.txt.append(document{
		lines:      l.fastDigits.linesBuf[:1],
		alignWidth: alignW,
	})
	return true
}
