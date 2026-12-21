// SPDX-License-Identifier: Apache-2.0

package stk

import (
	"image"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/santokki/widget/material"
)

// LayoutNodeSnapshot captures the resolved layout geometry, hierarchy,
// interactivity, Z-layer, and single-line text metrics for one visible node in
// a frame.
type LayoutNodeSnapshot struct {
	Tag              string          // e.g. "button", "iconbtn", "label", "heading", "segmented-item", "slider", "toggle", "input", "swatch", "accordion-header", "menuitem", "tab", "vstack", "hstack", "zstack", "overlay", "modal", "popover", "scroll", "splitter", "glass", "surface", "viewport"
	ID               string          // element id or action if id empty
	Path             string          // hierarchical path e.g. "root/vstack[0]/hstack[1]/button[File]"
	Text             string          // displayed label text (single-line or control label)
	Rect             image.Rectangle // absolute bounds in Frame pixel coordinates
	ParentIndex      int             // index in LayoutSnapshot.Nodes (-1 for root)
	ParentRect       image.Rectangle // immediate parent bounds
	ScrollableParent bool            // true if any ancestor up to clipping boundary is a scroll container
	ZLayer           int             // 0 for base shell; incremented on modal/popover/overlay/open menu popup
	Interactive      bool            // true for clickable/draggable interactive controls (never duplicate both parent wrapper and single child unless distinct sibling controls)
	MeasuredTextW    int             // measured text advance width in px for single-line text controls (0 if non-text or multiline)
	InnerW           int             // allocated inner horizontal width available for that text in px
	TextWraps        bool            // true for intentionally wrapping multiline text nodes
}

// LayoutSnapshot is the complete read-only layout tree snapshot produced by
// App.StepFrameSnapshot.
type LayoutSnapshot struct {
	Width  int
	Height int
	Nodes  []LayoutNodeSnapshot
}

type snapshotFrame struct {
	nodeIndex  int
	path       string
	childCount int
	scrollable bool
	zLayer     int
}

type snapshotRecorder struct {
	snap       LayoutSnapshot
	stack      []snapshotFrame
	measureOps op.Ops
}

func newSnapshotRecorder(w, h int) *snapshotRecorder {
	return &snapshotRecorder{
		snap: LayoutSnapshot{
			Width:  w,
			Height: h,
			Nodes:  make([]LayoutNodeSnapshot, 0, 64),
		},
		stack: make([]snapshotFrame, 0, 16),
	}
}

func (r *snapshotRecorder) currentParent() (parentIdx int, parentPath string, scrollable bool, zLayer int, childOrd int) {
	if len(r.stack) == 0 {
		return -1, "", false, 0, 0
	}
	top := &r.stack[len(r.stack)-1]
	ord := top.childCount
	top.childCount++
	return top.nodeIndex, top.path, top.scrollable, top.zLayer, ord
}

func truncatePathSeg(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "/", "_")
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

func buildSnapshotPath(parentPath, tag, id, text string, ord int) string {
	if parentPath == "" {
		if tag == "" {
			return "root"
		}
		return tag
	}
	var seg string
	switch {
	case id != "":
		seg = truncatePathSeg(id, 32)
	case text != "":
		seg = truncatePathSeg(text, 32)
	default:
		seg = strconv.Itoa(ord)
	}
	return parentPath + "/" + tag + "[" + seg + "]"
}

func snapshotNodeID(n *Node) string {
	if n == nil {
		return ""
	}
	if n.ID != "" {
		return n.ID
	}
	if n.OnClick != "" {
		return n.OnClick
	}
	if n.OnChange != "" {
		return n.OnChange
	}
	if n.BindKey != "" {
		return n.BindKey
	}
	return ""
}

func snapshotTagName(k TagKind) string {
	switch k {
	case TagRoot:
		return "root"
	case TagVStack:
		return "vstack"
	case TagHStack:
		return "hstack"
	case TagZStack:
		return "zstack"
	case TagOverlay:
		return "overlay"
	case TagGlass:
		return "glass"
	case TagCard, TagPanel:
		return "surface"
	case TagTabs:
		return "tabs"
	case TagSegmented:
		return "segmented"
	case TagIcon:
		return "icon"
	case TagIconBtn:
		return "iconbtn"
	case TagAccordion:
		return "accordion"
	case TagModal:
		return "modal"
	case TagPopover:
		return "popover"
	case TagButton:
		return "button"
	case TagBadge:
		return "badge"
	case TagText:
		return "label"
	case TagH1, TagH2, TagH3:
		return "heading"
	case TagDivider:
		return "divider"
	case TagSpacer:
		return "spacer"
	case TagInput:
		return "input"
	case TagSlider:
		return "slider"
	case TagToggle:
		return "toggle"
	case TagScroll:
		return "scroll"
	case TagSplitter:
		return "splitter"
	case TagToast:
		return "toast"
	case TagCommandPalette:
		return "commandpalette"
	case TagDataGrid:
		return "datagrid"
	case TagMenu:
		return "menu"
	case TagSlot:
		return "slot"
	case TagViewport:
		return "viewport"
	case TagSwatch:
		return "swatch"
	case TagMarquee:
		return "marquee"
	default:
		return "node"
	}
}

func (r *snapshotRecorder) pushContainer(tag, id, text string, zDelta int, setScrollable, clearScrollable bool) int {
	parentIdx, parentPath, scrollable, zLayer, ord := r.currentParent()
	nodeZ := zLayer + zDelta
	nodeScroll := scrollable
	childScroll := scrollable
	if clearScrollable {
		nodeScroll = false
		childScroll = false
	}
	if setScrollable {
		childScroll = true
	}
	p := buildSnapshotPath(parentPath, tag, id, text, ord)
	idx := len(r.snap.Nodes)
	r.snap.Nodes = append(r.snap.Nodes, LayoutNodeSnapshot{
		Tag:              tag,
		ID:               id,
		Path:             p,
		Text:             text,
		ParentIndex:      parentIdx,
		ScrollableParent: nodeScroll,
		ZLayer:           nodeZ,
	})
	r.stack = append(r.stack, snapshotFrame{
		nodeIndex:  idx,
		path:       p,
		scrollable: childScroll,
		zLayer:     nodeZ,
	})
	return idx
}

func (r *snapshotRecorder) popContainer(idx int, rect image.Rectangle) {
	if len(r.stack) > 0 {
		r.stack = r.stack[:len(r.stack)-1]
	}
	if idx < 0 || idx >= len(r.snap.Nodes) {
		return
	}
	if rect.Empty() && idx == len(r.snap.Nodes)-1 {
		r.snap.Nodes = r.snap.Nodes[:idx]
		return
	}
	r.snap.Nodes[idx].Rect = rect
	for j := idx + 1; j < len(r.snap.Nodes); j++ {
		if r.snap.Nodes[j].ParentIndex == idx {
			r.snap.Nodes[j].ParentRect = rect
		}
	}
}

func (r *snapshotRecorder) recordLeaf(tag, id, text string, rect image.Rectangle, interactive bool, measuredW, innerW int, wraps bool) {
	if rect.Empty() {
		return
	}
	parentIdx, parentPath, scrollable, zLayer, ord := r.currentParent()
	p := buildSnapshotPath(parentPath, tag, id, text, ord)
	r.snap.Nodes = append(r.snap.Nodes, LayoutNodeSnapshot{
		Tag:              tag,
		ID:               id,
		Path:             p,
		Text:             text,
		Rect:             rect,
		ParentIndex:      parentIdx,
		ScrollableParent: scrollable,
		ZLayer:           zLayer,
		Interactive:      interactive,
		MeasuredTextW:    measuredW,
		InnerW:           innerW,
		TextWraps:        wraps,
	})
}

func (r *snapshotRecorder) shiftSubtree(startIdx, endIdx int, delta image.Point) {
	if delta == (image.Point{}) || startIdx >= endIdx {
		return
	}
	if endIdx > len(r.snap.Nodes) {
		endIdx = len(r.snap.Nodes)
	}
	for i := startIdx; i < endIdx; i++ {
		r.snap.Nodes[i].Rect = r.snap.Nodes[i].Rect.Add(delta)
		if r.snap.Nodes[i].ParentIndex >= startIdx {
			r.snap.Nodes[i].ParentRect = r.snap.Nodes[i].ParentRect.Add(delta)
		}
	}
}

// measureSingleLineText measures the unconstrained single-line advance width
// and line height of txt using the exact same shaper and font as drawTextRunLines.
func (r *snapshotRecorder) measureSingleLineText(gtx layout.Context, th *material.Theme, f font.Font, size unit.Sp, txt string) (width, lineH int) {
	if th == nil || txt == "" {
		return 0, 0
	}
	if th.Shaper == nil {
		w := len(txt) * max(gtx.Sp(size)*6/10, 6)
		h := max(gtx.Sp(size)+4, 14)
		return w, h
	}
	r.measureOps.Reset()
	mgtx := gtx
	mgtx.Ops = &r.measureOps
	mgtx.Constraints = layout.Constraints{
		Max: image.Pt(1<<20, 1<<20),
	}
	lbl := widget.Label{MaxLines: 1}
	d := lbl.Layout(mgtx, th.Shaper, f, size, txt, op.CallOp{})
	return d.Size.X, d.Size.Y
}

// cloneString copies a zero-copy scratch string into an owned string for the
// snapshot so subsequent formatSpans calls never overwrite snapshot text.
func cloneString(s string) string {
	if s == "" {
		return ""
	}
	return strings.Clone(s)
}

type hstackSnapChild struct {
	estOrigin image.Point
	startIdx  int
	endIdx    int
}

func (v *View) snapPushContainer(n *Node) int {
	if v.snapRec == nil || n == nil {
		return -1
	}
	zDelta := 0
	setScroll := false
	clearScroll := false
	switch n.Kind {
	case TagOverlay:
		zDelta = 1
	case TagPopover, TagMenu:
		zDelta = 2
		clearScroll = true
	case TagModal:
		zDelta = 3
		clearScroll = true
	case TagScroll:
		setScroll = true
	default:
	}
	return v.snapRec.pushContainer(snapshotTagName(n.Kind), snapshotNodeID(n), "", zDelta, setScroll, clearScroll)
}

func (v *View) snapRecordTextLeaf(gtx layout.Context, th *material.Theme, n *Node, origin image.Point, dims layout.Dimensions, txt string, f font.Font, size unit.Sp) {
	if v.snapRec == nil || n == nil || th == nil || dims.Size.X <= 0 || dims.Size.Y <= 0 {
		return
	}
	owned := cloneString(txt)
	wraps := strings.Contains(owned, "\n")
	measuredW := 0
	if !wraps && owned != "" {
		mw, lh := v.snapRec.measureSingleLineText(gtx, th, f, size, owned)
		if n.Kind == TagText && lh > 0 && dims.Size.Y > lh+lh/2 {
			// Multiline <text> node intentionally wrapped across multiple lines.
			wraps = true
		} else {
			measuredW = mw
		}
	}
	innerW := dims.Size.X
	if gtx.Constraints.Max.X > 0 && gtx.Constraints.Max.X < 1<<20 {
		innerW = gtx.Constraints.Max.X
	}
	v.snapRec.recordLeaf(
		snapshotTagName(n.Kind),
		snapshotNodeID(n),
		owned,
		image.Rectangle{Min: origin, Max: origin.Add(dims.Size)},
		false,
		measuredW,
		innerW,
		wraps,
	)
}

func (v *View) snapRecordSingleLineControl(gtx layout.Context, th *material.Theme, tag, id, txt string, origin image.Point, sz image.Point, interactive bool, f font.Font, size unit.Sp, innerW int) {
	if v.snapRec == nil || sz.X <= 0 || sz.Y <= 0 {
		return
	}
	owned := cloneString(txt)
	wraps := strings.Contains(owned, "\n")
	measuredW := 0
	if !wraps && owned != "" {
		measuredW, _ = v.snapRec.measureSingleLineText(gtx, th, f, size, owned)
	}
	if innerW < 0 {
		innerW = 0
	}
	v.snapRec.recordLeaf(
		tag,
		id,
		owned,
		image.Rectangle{Min: origin, Max: origin.Add(sz)},
		interactive,
		measuredW,
		innerW,
		wraps,
	)
}

func (v *View) snapRecordMenu(gtx layout.Context, th *material.Theme, n *Node, origin image.Point, menuSize image.Point, anchor image.Point, rowH, sepH int, items []struct {
	ID        string
	Label     string
	Disabled  bool
	Separator bool
}) {
	if v.snapRec == nil || n == nil || th == nil || menuSize.X <= 0 || menuSize.Y <= 0 {
		return
	}
	menuOrigin := origin.Add(anchor)
	menuRect := image.Rectangle{Min: menuOrigin, Max: menuOrigin.Add(menuSize)}
	idx := v.snapRec.pushContainer("menu", snapshotNodeID(n), "", 2, false, true)
	padX := gtx.Dp(12)
	y := gtx.Dp(4)
	for _, it := range items {
		if it.Separator {
			y += sepH
			continue
		}
		itemOrigin := menuOrigin.Add(image.Pt(0, y))
		itemSz := image.Pt(menuSize.X, rowH)
		id := it.ID
		if id == "" {
			id = it.Label
		}
		v.snapRecordSingleLineControl(gtx, th, "menuitem", id, it.Label, itemOrigin, itemSz, !it.Disabled, font.Font{Typeface: th.Face}, th.TextSize, max(0, menuSize.X-2*padX))
		y += rowH
	}
	v.snapRec.popContainer(idx, menuRect)
}

func (v *View) snapRecordSegmented(gtx layout.Context, th *material.Theme, n *Node, origin, size image.Point, inset, padX, maxH, activeIdx int, segXs, segWs []int) {
	if v.snapRec == nil || n == nil || th == nil || size.X <= 0 || size.Y <= 0 {
		return
	}
	contIdx := v.snapPushContainer(n)
	itemTag := "segmented-item"
	if n.Kind == TagTabs {
		itemTag = "tab"
	}
	for i, item := range n.Items {
		sx := inset
		sw := 0
		if i < len(segXs) && i < len(segWs) {
			sx = segXs[i]
			sw = segWs[i]
		}
		w := font.Normal
		if i == activeIdx {
			w = font.SemiBold
		}
		itemOrigin := origin.Add(image.Pt(sx, inset))
		v.snapRecordSingleLineControl(gtx, th, itemTag, item, item, itemOrigin, image.Pt(sw, maxH), true, font.Font{Typeface: th.Face, Weight: w}, th.TextSize, sw-2*padX)
	}
	v.snapRec.popContainer(contIdx, image.Rectangle{Min: origin, Max: origin.Add(size)})
}
