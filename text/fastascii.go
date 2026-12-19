// SPDX-License-Identifier: Unlicense OR MIT

package text

import (
	"github.com/NullPunktsystems/santokki/io/system"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype/tables"
	"golang.org/x/image/math/fixed"
)

const (
	fastASCIIMin   = 0x20
	fastASCIIMax   = 0x7E
	fastASCIICount = fastASCIIMax - fastASCIIMin + 1 // 95 printable ASCII glyphs
	fastASCIISlots = 16
)

type fastASCIITable struct {
	valid       bool
	faceBlocked bool
	// hasPairChecks is true when the font face defines at least one kerning
	// or ligature pair among printable ASCII glyphs.
	hasPairChecks bool
	key           fastTableKey
	face          *font.Face
	ascent        fixed.Int26_6
	descent       fixed.Int26_6
	lineHeight    fixed.Int26_6
	direction     system.TextDirection

	glyphs      [128]glyph
	populated   [128]bool
	eligible    [128]bool
	charBlocked [128]bool
	// pairBlocked[b1-0x20] has bit (b2-0x20) set when adjacent ASCII bytes
	// (b1, b2) trigger kerning, pair positioning, or a ligature in HarfBuzz.
	pairBlocked [fastASCIICount][2]uint64
}

type fastASCIIState struct {
	disabled   bool
	tables     [fastASCIISlots]fastASCIITable
	lastSlot   int
	nextVictim int
	glyphsBuf  []glyph
	runsBuf    [1]runLayout
	visBuf     [1]int
	linesBuf   [1]line
}

func (t *fastASCIITable) blockPair(i, j int) {
	t.hasPairChecks = true
	t.pairBlocked[i][j>>6] |= 1 << (uint(j) & 63)
}

func (t *fastASCIITable) isPairBlocked(prev, cur byte) bool {
	i := int(prev - fastASCIIMin)
	j := int(cur - fastASCIIMin)
	return (t.pairBlocked[i][j>>6] & (1 << (uint(j) & 63))) != 0
}

func otTag(a, b, c, d byte) font.Tag {
	return font.Tag(uint32(a)<<24 | uint32(b)<<16 | uint32(c)<<8 | uint32(d))
}

func isDefaultLatinGSUBFeature(tag font.Tag) bool {
	switch tag {
	case otTag('c', 'c', 'm', 'p'),
		otTag('l', 'o', 'c', 'l'),
		otTag('r', 'l', 'i', 'g'),
		otTag('l', 'i', 'g', 'a'),
		otTag('c', 'l', 'i', 'g'),
		otTag('c', 'a', 'l', 't'),
		otTag('r', 'c', 'l', 't'),
		otTag('a', 'b', 'v', 's'),
		otTag('b', 'l', 'w', 's'),
		otTag('p', 's', 't', 's'),
		otTag('h', 'a', 'l', 'n'),
		otTag('r', 'v', 'r', 'n'):
		return true
	}
	return false
}

func isDefaultLatinGPOSFeature(tag font.Tag) bool {
	switch tag {
	case otTag('k', 'e', 'r', 'n'),
		otTag('d', 'i', 's', 't'),
		otTag('a', 'b', 'v', 'm'),
		otTag('b', 'l', 'w', 'm'),
		otTag('m', 'a', 'r', 'k'),
		otTag('m', 'k', 'm', 'k'),
		otTag('c', 'u', 'r', 's'):
		return true
	}
	return false
}

func isNonZeroValueRecord(v tables.ValueRecord) bool {
	return v.XPlacement != 0 || v.YPlacement != 0 || v.XAdvance != 0 || v.YAdvance != 0 ||
		v.XPlaDevice != nil || v.YPlaDevice != nil || v.XAdvDevice != nil || v.YAdvDevice != nil
}

// collectActiveLookups gathers lookup indices referenced by default-enabled
// Latin/DFLT features in an OpenType GSUB or GPOS layout table.
func collectActiveLookups(la *font.Layout, lookupCount int, matchFeature func(font.Tag) bool) []bool {
	active := make([]bool, lookupCount)
	if lookupCount == 0 {
		return active
	}
	addFeature := func(featIdx uint16) {
		if int(featIdx) >= len(la.Features) {
			return
		}
		feat := la.Features[featIdx]
		if !matchFeature(feat.Tag) {
			return
		}
		for _, li := range feat.LookupListIndices {
			if int(li) < lookupCount {
				active[li] = true
			}
		}
	}
	addRequired := func(featIdx uint16) {
		if featIdx == 0xFFFF || int(featIdx) >= len(la.Features) {
			return
		}
		for _, li := range la.Features[featIdx].LookupListIndices {
			if int(li) < lookupCount {
				active[li] = true
			}
		}
	}
	addLangSys := func(ls *tables.LangSys) {
		if ls == nil {
			return
		}
		addRequired(ls.RequiredFeatureIndex)
		for _, fi := range ls.FeatureIndices {
			addFeature(fi)
		}
	}

	tagDFLT := otTag('D', 'F', 'L', 'T')
	tagLatn := otTag('l', 'a', 't', 'n')
	matchedScript := false
	for i := range la.Scripts {
		sc := &la.Scripts[i]
		if sc.Tag != tagDFLT && sc.Tag != tagLatn {
			continue
		}
		matchedScript = true
		addLangSys(sc.DefaultLangSys)
		for j := range sc.LangSys {
			addLangSys(&sc.LangSys[j])
		}
	}
	if !matchedScript && len(la.Scripts) == 0 {
		for i := range la.Features {
			addFeature(uint16(i))
		}
	}
	return active
}

// analyzeASCIIFace inspects the font face's OpenType/TrueType shaping tables
// once per cached (Font, PxPerEm, Locale) table so tryFastASCIILayout can
// guarantee 1:1 glyph parity with HarfBuzz while bypassing HarfBuzz whenever
// no kerning or substitution applies.
func analyzeASCIIFace(t *fastASCIITable) {
	if t.face == nil || t.face.Font == nil {
		t.faceBlocked = true
		return
	}
	f := t.face.Font
	// Conservatively defer Apple AAT morphing/tracking/kerx and feature variations to HarfBuzz.
	if len(f.Morx) > 0 || !f.Trak.IsEmpty() || len(f.Kerx) > 0 ||
		len(f.GSUB.FeatureVariations) > 0 || len(f.GPOS.FeatureVariations) > 0 {
		t.faceBlocked = true
		return
	}

	var gids [fastASCIICount]font.GID
	var tgids [fastASCIICount]tables.GlyphID
	var hasGID [fastASCIICount]bool
	gidToASCII := make(map[tables.GlyphID][]int, fastASCIICount)
	for i := range fastASCIICount {
		b := byte(fastASCIIMin + i)
		if gid, ok := f.NominalGlyph(rune(b)); ok {
			if gid > 0xFFFF {
				t.charBlocked[b] = true
				continue
			}
			gids[i] = gid
			tgids[i] = tables.GlyphID(gid)
			hasGID[i] = true
			gidToASCII[tgids[i]] = append(gidToASCII[tgids[i]], i)
		}
	}

	// 1. Inspect default-active Latin/DFLT GSUB lookups (ligatures & substitutions).
	if len(f.GSUB.Lookups) > 0 {
		active := collectActiveLookups(&f.GSUB.Layout, len(f.GSUB.Lookups), isDefaultLatinGSUBFeature)
		for li, isActive := range active {
			if !isActive {
				continue
			}
			for _, sub := range f.GSUB.Lookups[li].Subtables {
				cov := sub.Cov()
				if cov == nil {
					t.faceBlocked = true
					return
				}
				if ligSub, ok := sub.(tables.LigatureSubs); ok {
					for i := range fastASCIICount {
						if !hasGID[i] {
							continue
						}
						covIdx, covered := cov.Index(tgids[i])
						if !covered || covIdx >= len(ligSub.LigatureSets) {
							continue
						}
						for _, lig := range ligSub.LigatureSets[covIdx].Ligatures {
							if len(lig.ComponentGlyphIDs) == 0 {
								t.charBlocked[fastASCIIMin+i] = true
								continue
							}
							for _, j := range gidToASCII[lig.ComponentGlyphIDs[0]] {
								t.blockPair(i, j)
							}
						}
					}
					continue
				}
				for i := range fastASCIICount {
					if !hasGID[i] {
						continue
					}
					if _, covered := cov.Index(tgids[i]); covered {
						t.charBlocked[fastASCIIMin+i] = true
					}
				}
			}
		}
	}

	// 2. Inspect TrueType 'kern' subtables.
	for _, sub := range f.Kern {
		if !sub.IsHorizontal() {
			continue
		}
		if sub.IsCrossStream() || sub.IsVariation() {
			t.faceBlocked = true
			return
		}
		k0, ok := sub.Data.(font.Kern0)
		if !ok {
			t.faceBlocked = true
			return
		}
		for i := range fastASCIICount {
			if !hasGID[i] {
				continue
			}
			g1 := gids[i]
			for j := range fastASCIICount {
				if !hasGID[j] {
					continue
				}
				if k0.KernPair(g1, gids[j]) != 0 {
					t.blockPair(i, j)
				}
			}
		}
	}

	// 3. Inspect default-active Latin/DFLT GPOS lookups (pair kerning & marks).
	if len(f.GPOS.Lookups) > 0 {
		active := collectActiveLookups(&f.GPOS.Layout, len(f.GPOS.Lookups), isDefaultLatinGPOSFeature)
		for li, isActive := range active {
			if !isActive {
				continue
			}
			for _, sub := range f.GPOS.Lookups[li].Subtables {
				cov := sub.Cov()
				if cov == nil {
					t.faceBlocked = true
					return
				}
				if pp, ok := sub.(tables.PairPos); ok {
					switch d := pp.Data.(type) {
					case tables.PairPosData1:
						for i := range fastASCIICount {
							if !hasGID[i] {
								continue
							}
							covIdx, covered := cov.Index(tgids[i])
							if !covered || covIdx >= len(d.PairSets) {
								continue
							}
							ps := d.PairSets[covIdx]
							for j := range fastASCIICount {
								if !hasGID[j] {
									continue
								}
								if rec, found := ps.FindGlyph(tgids[j]); found &&
									(isNonZeroValueRecord(rec.ValueRecord1) || isNonZeroValueRecord(rec.ValueRecord2)) {
									t.blockPair(i, j)
								}
							}
						}
						continue
					case tables.PairPosData2:
						if d.ClassDef1 == nil || d.ClassDef2 == nil {
							t.faceBlocked = true
							return
						}
						var c2 [fastASCIICount]uint16
						for j := range fastASCIICount {
							if hasGID[j] {
								c2[j], _ = d.ClassDef2.Class(tgids[j])
							}
						}
						for i := range fastASCIICount {
							if !hasGID[i] {
								continue
							}
							if _, covered := cov.Index(tgids[i]); !covered {
								continue
							}
							c1, _ := d.ClassDef1.Class(tgids[i])
							for j := range fastASCIICount {
								if !hasGID[j] {
									continue
								}
								rec := d.Record(c1, c2[j])
								if isNonZeroValueRecord(rec.ValueRecord1) || isNonZeroValueRecord(rec.ValueRecord2) {
									t.blockPair(i, j)
								}
							}
						}
						continue
					}
				}
				for i := range fastASCIICount {
					if !hasGID[i] {
						continue
					}
					if _, covered := cov.Index(tgids[i]); covered {
						t.charBlocked[fastASCIIMin+i] = true
					}
				}
			}
		}
	}
}

func (l *Shaper) getFastASCIITable(params Parameters) *fastASCIITable {
	key := fastTableKey{
		font:            params.Font,
		ppem:            params.PxPerEm,
		locale:          params.Locale,
		lineHeight:      params.LineHeight,
		lineHeightScale: params.LineHeightScale,
	}
	if t := &l.fastASCII.tables[l.fastASCII.lastSlot]; t.valid && t.key == key {
		return t
	}
	for i := range l.fastASCII.tables {
		t := &l.fastASCII.tables[i]
		if t.valid && t.key == key {
			l.fastASCII.lastSlot = i
			return t
		}
	}
	slot := l.fastASCII.nextVictim
	l.fastASCII.nextVictim = (slot + 1) & (fastASCIISlots - 1)
	t := &l.fastASCII.tables[slot]
	*t = fastASCIITable{
		valid: true,
		key:   key,
	}
	if !l.populateFastASCIISlot(t, params, 'A') {
		t.valid = false
		return nil
	}
	if t.direction.Progression() != system.FromOrigin {
		t.faceBlocked = true
		l.fastASCII.lastSlot = slot
		return t
	}
	analyzeASCIIFace(t)
	l.fastASCII.lastSlot = slot
	return t
}

func (l *Shaper) populateFastASCIISlot(t *fastASCIITable, params Parameters, b byte) bool {
	if t.populated[b] {
		return t.eligible[b]
	}
	t.populated[b] = true
	p := params
	p.MinWidth = 0
	p.MaxWidth = 1 << 20
	p.MaxLines = 1
	p.forceTruncate = false
	p.DisableSpaceTrim = true

	var buf [1]rune
	buf[0] = rune(b)
	doc := l.shaper.LayoutRunes(p, buf[:])
	if len(doc.lines) != 1 || len(doc.lines[0].runs) != 1 || len(doc.lines[0].runs[0].Glyphs) != 1 {
		t.eligible[b] = false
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
		// Fallback face mismatch: defer to HarfBuzz for mixed-face strings.
		t.eligible[b] = false
		return false
	}
	g := run.Glyphs[0]
	g.clusterIndex = 0
	g.glyphCount = 1
	g.runeCount = 1
	t.glyphs[b] = g
	t.eligible[b] = true
	return true
}

// tryFastASCIILayout shapes any printable single-line ASCII UI label (0x20..0x7E)
// directly from the per-(Font, PxPerEm, Locale) cached glyph table in O(len(str))
// time and 0 heap allocations, achieving 1:1 glyph parity with HarfBuzz and
// automatically falling back for non-ASCII, RTL, wrapping/truncation, kerning
// pairs, ligatures, or mixed fallback faces.
func (l *Shaper) tryFastASCIILayout(params Parameters, str string) bool {
	if l.fastASCII.disabled || l.fastDigits.disabled ||
		params.Locale.Direction == system.RTL ||
		params.forceTruncate ||
		params.MaxWidth <= 0 {
		return false
	}
	n := len(str)
	if n == 0 || n > fastMaxBytes {
		return false
	}
	if !params.DisableSpaceTrim && str[n-1] == ' ' {
		return false
	}
	for i := 0; i < n; i++ {
		b := str[i]
		if b < fastASCIIMin || b > fastASCIIMax {
			return false
		}
	}

	tbl := l.getFastASCIITable(params)
	if tbl == nil || tbl.faceBlocked {
		return false
	}

	if cap(l.fastASCII.glyphsBuf) < n {
		l.fastASCII.glyphsBuf = make([]glyph, 0, max(n, fastMaxBytes))
	}
	glyphs := l.fastASCII.glyphsBuf[:0]

	var totalAdv fixed.Int26_6
	hasPairs := tbl.hasPairChecks
	var prev byte
	for i := 0; i < n; i++ {
		b := str[i]
		if tbl.charBlocked[b] {
			return false
		}
		if hasPairs && i > 0 && tbl.isPairBlocked(prev, b) {
			return false
		}
		if !tbl.populated[b] {
			if !l.populateFastASCIISlot(tbl, params, b) {
				return false
			}
		} else if !tbl.eligible[b] {
			return false
		}
		g := tbl.glyphs[b]
		g.clusterIndex = i
		glyphs = append(glyphs, g)
		totalAdv += g.advance
		prev = b
	}
	l.fastASCII.glyphsBuf = glyphs

	if totalAdv.Ceil() > params.MaxWidth {
		return false
	}

	l.fastASCII.runsBuf[0] = runLayout{
		VisualPosition: 0,
		X:              0,
		Glyphs:         glyphs,
		Runes:          Range{Count: n, Offset: 0},
		Advance:        totalAdv,
		PPEM:           params.PxPerEm,
		Direction:      tbl.direction,
		face:           tbl.face,
	}
	l.fastASCII.visBuf[0] = 0
	l.fastASCII.linesBuf[0] = line{
		runs:        l.fastASCII.runsBuf[:1],
		visualOrder: l.fastASCII.visBuf[:1],
		width:       totalAdv,
		ascent:      tbl.ascent,
		descent:     tbl.descent,
		lineHeight:  tbl.lineHeight,
		direction:   tbl.direction,
		runeCount:   n,
	}

	alignW := max(params.MinWidth, totalAdv.Ceil())
	l.txt.append(document{
		lines:      l.fastASCII.linesBuf[:1],
		alignWidth: alignW,
	})
	return true
}
