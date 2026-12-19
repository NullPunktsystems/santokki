// SPDX-License-Identifier: Unlicense OR MIT

// Package commandpalette provides a zero-allocation steady-state Ctrl+K fuzzy
// command palette with keyboard navigation, io/focus modal trapping, io/a11y
// semantic tree emission, and native Liquid Glass backdrop support.
package commandpalette

import (
	"image"
	"image/color"
	"unicode"
	"unicode/utf8"

	"github.com/NullPunktsystems/santokki/io/a11y"
	"github.com/NullPunktsystems/santokki/io/focus"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
)

const (
	defaultMaxVisible = 8
	defaultTrapScope  = 9001
	defaultA11yBaseID = a11y.NodeID(0x50000)
	defaultCornerDp   = unit.Dp(12)
	defaultMaxWidthDp = unit.Dp(560)
)

// Command describes a single invocable action in the command palette.
type Command struct {
	ID       string
	Title    string
	Subtitle string
	Category string
	Shortcut string
	Keywords string
	Disabled bool
	Tag      any
}

// Match holds a scored match pointing into the caller's command slice.
type Match struct {
	Index int
	Score int
}

// Palette holds the stateful Ctrl+K command palette with reusable match buffers
// so steady-state filtering, keyboard navigation, and rendering perform 0 allocs/op.
type Palette struct {
	Open          bool
	Query         string
	Selected      int
	MaxVisible    int
	Dark          bool
	GlassStyle    liquidglass.StylePreset
	GlassBackdrop bool
	CornerRadius  unit.Dp
	MaxWidth      unit.Dp
	TrapScope     int
	A11yBaseID    a11y.NodeID

	matches []Match
	glassOp paint.LiquidGlassOp
	tag     struct{}
}

// New returns a Palette initialized with Sensible defaults (Dark Obsidian
// Liquid Glass backdrop, 8 visible rows, modal focus trap).
func New() *Palette {
	return &Palette{
		MaxVisible:    defaultMaxVisible,
		Dark:          true,
		GlassStyle:    liquidglass.StyleDarkObsidian,
		GlassBackdrop: true,
		CornerRadius:  defaultCornerDp,
		MaxWidth:      defaultMaxWidthDp,
		TrapScope:     defaultTrapScope,
		A11yBaseID:    defaultA11yBaseID,
	}
}

// OpenPalette opens the palette and resets selection to the top match.
func (p *Palette) OpenPalette() {
	p.Open = true
	p.Selected = 0
}

// Close closes the palette.
func (p *Palette) Close() {
	p.Open = false
}

// Toggle opens the palette if closed, or closes it if open.
func (p *Palette) Toggle() {
	if p.Open {
		p.Close()
	} else {
		p.OpenPalette()
	}
}

// SetQuery updates the search query and resets selection to the top match.
func (p *Palette) SetQuery(q string) {
	if p.Query != q {
		p.Query = q
		p.Selected = 0
	}
}

// Matches returns the most recently computed filtered match slice.
func (p *Palette) Matches() []Match {
	return p.matches
}

// Filter scores and ranks cmds against p.Query into p's reusable buffer.
// After initial capacity growth, steady-state calls perform 0 heap allocations.
func (p *Palette) Filter(cmds []Command) []Match {
	p.matches = p.matches[:0]
	q := p.Query
	if q == "" {
		for i := range cmds {
			score := 1000 - i
			if cmds[i].Disabled {
				score -= 10000
			}
			p.matches = append(p.matches, Match{Index: i, Score: score})
		}
		p.clampSelection(cmds)
		return p.matches
	}

	for i := range cmds {
		score, ok := scoreCommand(q, &cmds[i])
		if !ok {
			continue
		}
		if cmds[i].Disabled {
			score -= 500
		}
		p.matches = append(p.matches, Match{Index: i, Score: score})
	}
	sortMatches(p.matches)
	p.clampSelection(cmds)
	return p.matches
}

func scoreCommand(query string, cmd *Command) (int, bool) {
	if cmd == nil {
		return 0, false
	}
	best := 0
	matched := false
	if s, ok := FuzzyScore(query, cmd.Title); ok {
		best = s + 40
		matched = true
	}
	if cmd.Category != "" {
		if s, ok := FuzzyScore(query, cmd.Category); ok {
			s += 15
			if !matched || s > best {
				best = s
				matched = true
			}
		}
	}
	if cmd.Subtitle != "" {
		if s, ok := FuzzyScore(query, cmd.Subtitle); ok {
			if !matched || s > best {
				best = s
				matched = true
			}
		}
	}
	if cmd.Keywords != "" {
		if s, ok := FuzzyScore(query, cmd.Keywords); ok {
			s -= 5
			if !matched || s > best {
				best = s
				matched = true
			}
		}
	}
	return best, matched
}

// FuzzyScore computes a case-insensitive subsequence fuzzy match score for
// query against target with zero heap allocations.
//
// Bonuses reward exact prefix matches, word-boundary starts, CamelCase
// transitions, and consecutive character runs.
func FuzzyScore(query, target string) (int, bool) {
	if query == "" {
		return 1, true
	}
	if target == "" {
		return 0, false
	}
	if isASCII(query) && isASCII(target) {
		return fuzzyScoreASCII(query, target)
	}
	return fuzzyScoreUTF8(query, target)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func toLowerASCII(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func isWordSepASCII(b byte) bool {
	switch b {
	case ' ', '/', '-', '_', '.', ':', '\\':
		return true
	default:
		return false
	}
}

func fuzzyScoreASCII(query, target string) (int, bool) {
	if len(query) > len(target) {
		return 0, false
	}
	qi := 0
	score := 0
	streak := 0
	firstMatch := -1

	for ti := 0; ti < len(target) && qi < len(query); ti++ {
		tb := target[ti]
		qb := query[qi]
		if toLowerASCII(tb) != toLowerASCII(qb) {
			streak = 0
			continue
		}
		if firstMatch < 0 {
			firstMatch = ti
		}
		score += 10
		if tb == qb {
			score += 2
		}
		if ti == 0 {
			score += 24
		} else {
			prev := target[ti-1]
			if isWordSepASCII(prev) {
				score += 18
			} else if prev >= 'a' && prev <= 'z' && tb >= 'A' && tb <= 'Z' {
				score += 16
			}
		}
		if streak > 0 {
			score += 12 + streak*4
		}
		streak++
		qi++
	}
	if qi < len(query) {
		return 0, false
	}
	if firstMatch == 0 && len(query) == len(target) {
		score += 50
	}
	score -= len(target) - len(query)
	return score, true
}

func fuzzyScoreUTF8(query, target string) (int, bool) {
	qi := 0
	score := 0
	streak := 0
	firstMatch := -1
	var prevR rune
	tIdx := 0

	qr, qSize := utf8.DecodeRuneInString(query[qi:])
	qrLower := unicode.ToLower(qr)

	for ti := 0; ti < len(target) && qi < len(query); {
		tr, tSize := utf8.DecodeRuneInString(target[ti:])
		trLower := unicode.ToLower(tr)
		if trLower == qrLower {
			if firstMatch < 0 {
				firstMatch = tIdx
			}
			score += 10
			if tr == qr {
				score += 2
			}
			if tIdx == 0 {
				score += 24
			} else if prevR == ' ' || prevR == '/' || prevR == '-' || prevR == '_' || prevR == '.' || prevR == ':' {
				score += 18
			} else if unicode.IsLower(prevR) && unicode.IsUpper(tr) {
				score += 16
			}
			if streak > 0 {
				score += 12 + streak*4
			}
			streak++
			qi += qSize
			if qi < len(query) {
				qr, qSize = utf8.DecodeRuneInString(query[qi:])
				qrLower = unicode.ToLower(qr)
			}
		} else {
			streak = 0
		}
		prevR = tr
		ti += tSize
		tIdx++
	}
	if qi < len(query) {
		return 0, false
	}
	if firstMatch == 0 && len(query) == len(target) {
		score += 50
	}
	score -= len(target) - len(query)
	return score, true
}

// sortMatches sorts matches by descending Score, breaking ties by ascending
// original Index. Pure in-place introsort/quicksort guarantees 0 allocations.
func sortMatches(m []Match) {
	if len(m) < 2 {
		return
	}
	quicksortMatches(m, 0, len(m)-1)
}

func matchBetter(a, b Match) bool {
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	return a.Index < b.Index
}

func quicksortMatches(m []Match, lo, hi int) {
	for lo < hi {
		if hi-lo < 16 {
			// Insertion sort for small partitions.
			for i := lo + 1; i <= hi; i++ {
				cur := m[i]
				j := i - 1
				for j >= lo && matchBetter(cur, m[j]) {
					m[j+1] = m[j]
					j--
				}
				m[j+1] = cur
			}
			return
		}
		mid := lo + (hi-lo)/2
		pivot := m[mid]
		i, j := lo, hi
		for i <= j {
			for matchBetter(m[i], pivot) {
				i++
			}
			for matchBetter(pivot, m[j]) {
				j--
			}
			if i <= j {
				m[i], m[j] = m[j], m[i]
				i++
				j--
			}
		}
		// Recurse on smaller partition to bound stack depth O(log N).
		if j-lo < hi-i {
			if lo < j {
				quicksortMatches(m, lo, j)
			}
			lo = i
		} else {
			if i < hi {
				quicksortMatches(m, i, hi)
			}
			hi = j
		}
	}
}

func (p *Palette) clampSelection(cmds []Command) {
	n := len(p.matches)
	if n == 0 {
		p.Selected = 0
		return
	}
	if p.Selected < 0 {
		p.Selected = 0
	} else if p.Selected >= n {
		p.Selected = n - 1
	}
	if cmds[p.matches[p.Selected].Index].Disabled {
		for i := 0; i < n; i++ {
			if !cmds[p.matches[i].Index].Disabled {
				p.Selected = i
				return
			}
		}
	}
}

func (p *Palette) moveSelection(delta int, cmds []Command) {
	n := len(p.matches)
	if n == 0 {
		return
	}
	idx := p.Selected
	for step := 0; step < n; step++ {
		idx = (idx + delta) % n
		if idx < 0 {
			idx += n
		}
		if !cmds[p.matches[idx].Index].Disabled {
			p.Selected = idx
			return
		}
	}
}

// HandleKey processes a single keyboard event for Ctrl+K toggle and
// Up/Down/Home/End/Enter/Esc navigation. Returns the executed Command and true
// when Enter/Return invokes an enabled item.
func (p *Palette) HandleKey(ke key.Event, cmds []Command) (Command, bool) {
	if ke.State != key.Press {
		return Command{}, false
	}
	if (ke.Name == "K" || ke.Name == "k") && (ke.Modifiers.Contain(key.ModCtrl) || ke.Modifiers.Contain(key.ModCommand)) {
		p.Toggle()
		if p.Open {
			p.Filter(cmds)
		}
		return Command{}, false
	}
	if !p.Open {
		return Command{}, false
	}
	switch ke.Name {
	case key.NameEscape:
		p.Close()
	case key.NameUpArrow:
		p.moveSelection(-1, cmds)
	case key.NameDownArrow:
		p.moveSelection(1, cmds)
	case key.NameHome:
		p.Selected = 0
		p.clampSelection(cmds)
	case key.NameEnd:
		if len(p.matches) > 0 {
			p.Selected = len(p.matches) - 1
			for i := p.Selected; i >= 0; i-- {
				if !cmds[p.matches[i].Index].Disabled {
					p.Selected = i
					break
				}
			}
		}
	case key.NameReturn, key.NameEnter:
		if len(p.matches) > 0 && p.Selected >= 0 && p.Selected < len(p.matches) {
			cmd := cmds[p.matches[p.Selected].Index]
			if !cmd.Disabled {
				p.Close()
				return cmd, true
			}
		}
	}
	return Command{}, false
}

// Update polls keyboard events from gtx and updates the filtered matches.
// Returns the invoked Command and true when the user confirms a selection.
func (p *Palette) Update(gtx layout.Context, cmds []Command) (Command, bool) {
	p.Filter(cmds)
	var executed Command
	var ok bool
	for {
		ev, more := gtx.Event(
			key.Filter{Name: "K", Required: key.ModCtrl},
			key.Filter{Name: "K", Required: key.ModCommand},
			key.Filter{Name: key.NameEscape},
			key.Filter{Name: key.NameUpArrow},
			key.Filter{Name: key.NameDownArrow},
			key.Filter{Name: key.NameHome},
			key.Filter{Name: key.NameEnd},
			key.Filter{Name: key.NameReturn},
			key.Filter{Name: key.NameEnter},
		)
		if !more {
			break
		}
		if ke, isKey := ev.(key.Event); isKey {
			if cmd, ran := p.HandleKey(ke, cmds); ran {
				executed = cmd
				ok = true
			}
		}
	}
	return executed, ok
}

// RegisterFocus wires the palette into Santokki's focus.Manager with a modal
// focus trap whenever the palette is open.
func (p *Palette) RegisterFocus(fm *focus.Manager, bounds image.Rectangle) {
	if fm == nil || !p.Open {
		return
	}
	scope := p.TrapScope
	if scope <= 0 {
		scope = defaultTrapScope
	}
	fm.PushTrap(scope)
	fm.Register(&p.tag, bounds, 0, false)
	fm.Focus(&p.tag, true)
	fm.PopTrap()
}

// EmitA11y emits the palette's modal dialog, search box, and visible command
// list items into col with 0 steady-state allocations.
func (p *Palette) EmitA11y(col *a11y.Collector, bounds image.Rectangle, cmds []Command) {
	if col == nil || !p.Open {
		return
	}
	base := p.A11yBaseID
	if base == 0 {
		base = defaultA11yBaseID
	}
	col.Begin(a11y.Node{
		ID:     base,
		Role:   a11y.RoleDialog,
		State:  a11y.StateModal | a11y.StateExpanded,
		Label:  "Command Palette",
		Bounds: bounds,
	})
	col.Leaf(a11y.Node{
		ID:     base + 1,
		Role:   a11y.RoleTextField,
		State:  a11y.StateFocused,
		Label:  "Filter commands",
		Value:  p.Query,
		Bounds: image.Rect(bounds.Min.X, bounds.Min.Y, bounds.Max.X, bounds.Min.Y+40),
	})
	col.Begin(a11y.Node{
		ID:     base + 2,
		Role:   a11y.RoleList,
		Label:  "Matching commands",
		Bounds: bounds,
	})
	limit := p.visibleCount()
	for i := 0; i < limit; i++ {
		cmd := cmds[p.matches[i].Index]
		st := a11y.State(0)
		if i == p.Selected {
			st |= a11y.StateSelected | a11y.StateFocused
		}
		if cmd.Disabled {
			st |= a11y.StateDisabled
		}
		col.Leaf(a11y.Node{
			ID:          base + 10 + a11y.NodeID(i),
			Role:        a11y.RoleListItem,
			State:       st,
			Label:       cmd.Title,
			Value:       cmd.Shortcut,
			Description: cmd.Subtitle,
			Bounds:      bounds,
		})
	}
	col.End()
	col.End()
}

func (p *Palette) visibleCount() int {
	maxVis := p.MaxVisible
	if maxVis <= 0 {
		maxVis = defaultMaxVisible
	}
	if len(p.matches) < maxVis {
		return len(p.matches)
	}
	return maxVis
}

// Layout renders the centered modal command palette with a Liquid Glass
// backdrop (when GlassBackdrop is true), crisp 1px specular hairline border,
// optional header widget, and up to MaxVisible matching command rows.
func (p *Palette) Layout(
	gtx layout.Context,
	cmds []Command,
	renderHeader func(layout.Context) layout.Dimensions,
	renderRow func(layout.Context, Command, bool) layout.Dimensions,
) layout.Dimensions {
	if !p.Open {
		return layout.Dimensions{}
	}
	p.Filter(cmds)

	full := gtx.Constraints.Max
	// Dimmed backdrop scrim.
	scrim := color.NRGBA{R: 0, G: 0, B: 0, A: 112}
	if !p.Dark {
		scrim = color.NRGBA{R: 15, G: 23, B: 42, A: 64}
	}
	paint.FillShape(gtx.Ops, scrim, clip.Rect(image.Rectangle{Max: full}).Op())

	maxW := p.MaxWidth
	if maxW <= 0 {
		maxW = defaultMaxWidthDp
	}
	cardW := gtx.Dp(maxW)
	if margin := gtx.Dp(32); full.X-margin < cardW {
		cardW = max(0, full.X-margin)
	}
	pad := gtx.Dp(12)
	innerW := max(0, cardW-2*pad)

	// Measure and record inner content.
	rec := op.Record(gtx.Ops)
	y := 0
	if renderHeader != nil {
		hgtx := gtx
		hgtx.Constraints = layout.Constraints{
			Min: image.Pt(innerW, 0),
			Max: image.Pt(innerW, max(0, full.Y-2*pad)),
		}
		hDims := renderHeader(hgtx)
		y += hDims.Size.Y + gtx.Dp(8)
	}
	limit := p.visibleCount()
	if renderRow != nil {
		for i := 0; i < limit; i++ {
			cmd := cmds[p.matches[i].Index]
			rgtx := gtx
			rgtx.Constraints = layout.Constraints{
				Min: image.Pt(innerW, 0),
				Max: image.Pt(innerW, max(0, full.Y-2*pad-y)),
			}
			off := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
			rDims := renderRow(rgtx, cmd, i == p.Selected)
			off.Pop()
			y += rDims.Size.Y
		}
	}
	contentCall := rec.Stop()

	cardH := min(full.Y, y+2*pad)
	cardSize := image.Pt(cardW, cardH)
	cardPos := image.Pt(max(0, (full.X-cardW)/2), max(0, full.Y/6))

	rad := p.CornerRadius
	if rad <= 0 {
		rad = defaultCornerDp
	}
	radPx := gtx.Dp(rad)
	cardRect := image.Rectangle{Max: cardSize}

	cardOff := op.Offset(cardPos).Push(gtx.Ops)
	if p.GlassBackdrop {
		p.glassOp.Size = cardSize
		p.glassOp.Params = liquidglass.ParamsForStyle(p.GlassStyle, p.Dark, 0.25, float32(radPx))
		st := clip.UniformRRect(cardRect, radPx).Push(gtx.Ops)
		p.glassOp.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		st.Pop()
	} else {
		bg := color.NRGBA{R: 22, G: 24, B: 28, A: 245}
		if !p.Dark {
			bg = color.NRGBA{R: 250, G: 250, B: 248, A: 248}
		}
		paint.FillShape(gtx.Ops, bg, clip.UniformRRect(cardRect, radPx).Op(gtx.Ops))
	}

	rim := color.NRGBA{R: 255, G: 255, B: 255, A: 36}
	if !p.Dark {
		rim = color.NRGBA{R: 15, G: 23, B: 42, A: 32}
	}
	paint.FillShape(gtx.Ops, rim, clip.Stroke{
		Path:  clip.UniformRRect(cardRect, radPx).Path(gtx.Ops),
		Width: 1,
	}.Op())

	innerOff := op.Offset(image.Pt(pad, pad)).Push(gtx.Ops)
	contentCall.Add(gtx.Ops)
	innerOff.Pop()
	cardOff.Pop()

	return layout.Dimensions{Size: full}
}
