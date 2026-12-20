// SPDX-License-Identifier: Apache-2.0

package stk

import (
	"fmt"
	"html"
	"image/color"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/santokki/liquidglass"
)

// TagKind identifies a compiled .stk UI node type.
type TagKind uint8

const (
	TagRoot TagKind = iota
	TagGlass
	TagVStack
	TagHStack
	TagZStack
	TagCard
	TagPanel
	TagTabs
	TagButton
	TagBadge
	TagText
	TagH1
	TagH2
	TagH3
	TagDivider
	TagSpacer
	TagInput
	TagSlider
	TagToggle
	TagScroll
	TagSplitter
	TagToast
	TagSlot
	TagCommandPalette
	TagDataGrid
	TagMenu
	TagOverlay
	TagSegmented
	TagIcon
	TagIconBtn
	TagAccordion
	TagModal
	TagInclude
	TagViewport
	TagPopover
	TagSwatch
	TagMarquee
)

// SpanStyle represents inline Markdown styling inside text nodes.
type SpanStyle uint8

const (
	SpanPlain SpanStyle = iota
	SpanBold
	SpanItalic
	SpanCode
)

// TemplatePart is a pre-compiled literal or {{key}} reference inside a text span.
type TemplatePart struct {
	IsVar bool
	Text  string
}

// TextSpan is a pre-parsed inline Markdown segment (plain, **bold**, *italic*, `code`).
type TextSpan struct {
	Style SpanStyle
	Parts []TemplatePart
}

// StyleRule holds parsed key=value properties from a `--- style` block.
type StyleRule struct {
	Radius    float32
	HasRadius bool
	Pad       float32
	HasPad    bool
	Gap       float32
	HasGap    bool
	Glass     liquidglass.StylePreset
	HasGlass  bool
	Bg        color.NRGBA
	HasBg     bool
	Fg        color.NRGBA
	HasFg     bool
}

// Node is a flat-arena compiled UI node (zero pointer chasing during Layout).
type Node struct {
	Kind        TagKind
	FirstChild  int32 // -1 if none
	NextSibling int32 // -1 if none

	// Common layout/style properties (resolved from inline attrs + style class).
	ID         string
	Class      string
	Gap        float32
	Pad        float32
	Radius     float32
	HasRadius  bool
	Width      float32
	Height     float32
	Justify    string // start, center, end, between
	Align      string // start, center, end
	Bg         color.NRGBA
	HasBg      bool
	Fg         color.NRGBA
	HasFg      bool

	// Boolean shorthand flags.
	Primary  bool
	Bold     bool
	Italic   bool
	Mono     bool
	Accent   bool
	Ghost    bool
	Disabled  bool
	Vertical  bool
	FullWidth bool

	// Control flow & data binding.
	IfExpr     string
	IfNegated  bool
	ForVar     string
	ForListKey string
	BindKey    string
	OnClick    string
	OnChange   string
	OnClose    string
	SlotName   string

	// Widget-specific attributes.
	GlassStyle    liquidglass.StylePreset
	HasGlass      bool
	Min           float32
	Max           float32
	Step          float32
	Ratio         float32
	Placeholder   string
	Items         []string
	Columns       []string
	RowsKey       string
	Anchor        string
	InsetX        float32
	InsetY        float32
	IconName      string
	IconSize      float32
	ActiveExpr    string
	ActiveNegated bool
	Title         string
	OpenExpr      string
	OpenNegated   bool
	OpenDefault   bool
	HasOpenAttr   bool
	IncludeSrc    string
	XExpr         string
	YExpr         string
	WExpr         string
	HExpr         string
	PosX          float32
	PosY          float32
	Label         string
	ValueExpr     string
	ValueDefault  float32
	HasValueAttr  bool

	// Pre-compiled text spans (for text/h1..h3/button/badge/toast).
	Spans []TextSpan

	// Pre-allocated widget state slot indices (-1 if unused).
	ClickIdx   int32
	BoolIdx    int32
	FloatIdx   int32
	EditorIdx  int32
	ListIdx    int32
	SplitIdx   int32
	GlassIdx   int32
	TabStart   int32
	SpringIdx  int32
	AccOpenIdx int32
	PaletteIdx int32
	GridIdx     int32
	MenuIdx     int32
	ViewportIdx int32
}

// Parse parses a .stk segmented document into a pre-compiled zero-alloc View.
func Parse(src string) (*View, error) {
	return parseWithOptions(src, nil, nil)
}

// includeResolver resolves an <include src="..."> path relative to the current
// file and returns the raw .stk UI source (plus optional style/data sections)
// and canonical key for cycle detection.
type includeResolver func(srcPath string) (canonical string, content string, err error)

func parseWithOptions(src string, baseStyles map[string]StyleRule, resolve includeResolver) (*View, error) {
	sections, err := splitSections(src)
	if err != nil {
		return nil, err
	}

	v := &View{
		defaults: make(State),
		styles:   make(map[string]StyleRule, len(baseStyles)),
		nodes:    make([]Node, 1, 32),
		scratch:  make([]byte, 0, 256),
	}
	for k, rule := range baseStyles {
		v.styles[k] = rule
	}
	v.nodes[0] = Node{Kind: TagRoot, FirstChild: -1, NextSibling: -1}

	if dataSec, ok := sections["data"]; ok {
		parseDataSection(dataSec, v.defaults)
	}
	if styleSec, ok := sections["style"]; ok {
		parseStyleSection(styleSec, v.styles)
	}
	if uiSec, ok := sections["ui"]; ok {
		if err := v.parseUISectionWithIncludes(uiSec, resolve, nil); err != nil {
			return nil, err
		}
	} else if len(sections) == 0 && strings.Contains(src, "<") {
		// Allow raw UI fragment without explicit --- ui header.
		if err := v.parseUISectionWithIncludes(src, resolve, nil); err != nil {
			return nil, err
		}
	}

	v.allocateWidgetPool()
	return v, nil
}

// MustParse parses src and panics on error.
func MustParse(src string) *View {
	v, err := Parse(src)
	if err != nil {
		panic(err)
	}
	return v
}

func splitSections(src string) (map[string]string, error) {
	sections := make(map[string]string)
	lines := strings.Split(src, "\n")
	curName := ""
	var curBuf strings.Builder

	flush := func() {
		if curName != "" {
			if prev, exists := sections[curName]; exists {
				sections[curName] = prev + "\n" + curBuf.String()
			} else {
				sections[curName] = curBuf.String()
			}
			curBuf.Reset()
		}
	}

	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if strings.HasPrefix(trimmed, "---") {
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "---"))
			if rest == "" {
				// Closing fence `---`.
				flush()
				curName = ""
				continue
			}
			// Opening fence `--- data`, `--- style`, `--- ui`, `--- code`.
			flush()
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				curName = strings.ToLower(fields[0])
			}
			continue
		}
		if curName != "" {
			curBuf.WriteString(rawLine)
			curBuf.WriteByte('\n')
		}
	}
	flush()
	return sections, nil
}

func parseDataSection(src string, dst State) {
	for _, rawLine := range strings.Split(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		idx := strings.IndexByte(line, ':')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		if key == "" {
			continue
		}
		dst[key] = parseScalar(val)
	}
}

func parseScalar(val string) any {
	if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
		return val[1 : len(val)-1]
	}
	if len(val) >= 2 && val[0] == '[' && val[len(val)-1] == ']' {
		inner := strings.TrimSpace(val[1 : len(val)-1])
		if inner == "" {
			return []string(nil)
		}
		parts := strings.Split(inner, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			p = strings.TrimSpace(p)
			p = strings.Trim(p, `"'`)
			if p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	switch strings.ToLower(val) {
	case "true":
		return true
	case "false":
		return false
	}
	if iv, err := strconv.Atoi(val); err == nil {
		return iv
	}
	if fv, err := strconv.ParseFloat(val, 32); err == nil {
		return float32(fv)
	}
	return val
}

func tagKindFromName(name string) (TagKind, bool) {
	switch strings.ToLower(name) {
	case "glass":
		return TagGlass, true
	case "vstack", "col", "column":
		return TagVStack, true
	case "hstack", "row":
		return TagHStack, true
	case "zstack", "stack":
		return TagZStack, true
	case "card":
		return TagCard, true
	case "panel":
		return TagPanel, true
	case "tabs":
		return TagTabs, true
	case "button", "btn":
		return TagButton, true
	case "badge", "pill":
		return TagBadge, true
	case "text", "p", "span", "label":
		return TagText, true
	case "h1":
		return TagH1, true
	case "h2":
		return TagH2, true
	case "h3":
		return TagH3, true
	case "divider", "hr":
		return TagDivider, true
	case "spacer":
		return TagSpacer, true
	case "input", "textfield":
		return TagInput, true
	case "slider":
		return TagSlider, true
	case "toggle", "switch", "checkbox":
		return TagToggle, true
	case "scroll":
		return TagScroll, true
	case "splitter", "split":
		return TagSplitter, true
	case "toast":
		return TagToast, true
	case "slot":
		return TagSlot, true
	case "commandpalette", "palette":
		return TagCommandPalette, true
	case "datagrid", "grid":
		return TagDataGrid, true
	case "menu", "contextmenu":
		return TagMenu, true
	case "overlay":
		return TagOverlay, true
	case "segmented":
		return TagSegmented, true
	case "icon":
		return TagIcon, true
	case "iconbtn", "icon-btn":
		return TagIconBtn, true
	case "accordion":
		return TagAccordion, true
	case "modal":
		return TagModal, true
	case "include":
		return TagInclude, true
	case "viewport":
		return TagViewport, true
	case "popover":
		return TagPopover, true
	case "swatch":
		return TagSwatch, true
	case "marquee":
		return TagMarquee, true
	default:
		return TagRoot, false
	}
}

func (v *View) parseUISectionWithIncludes(src string, resolve includeResolver, activeStack []string) error {
	return v.parseUIFragment(src, 0, resolve, activeStack)
}

func (v *View) parseUIFragment(src string, rootParent int32, resolve includeResolver, activeStack []string) error {
	const maxNodes = 4096
	const maxDepth = 64

	stack := make([]int32, 1, 16)
	stack[0] = rootParent
	lastChild := make(map[int32]int32, 16)
	// Seed lastChild[rootParent] if rootParent already has children.
	if c := v.nodes[rootParent].FirstChild; c >= 0 {
		for v.nodes[c].NextSibling >= 0 {
			c = v.nodes[c].NextSibling
		}
		lastChild[rootParent] = c
	}

	appendChild := func(parent int32, child int32) {
		if prev, ok := lastChild[parent]; ok {
			v.nodes[prev].NextSibling = child
		} else {
			v.nodes[parent].FirstChild = child
		}
		lastChild[parent] = child
	}

	i := 0
	n := len(src)
	for i < n {
		// Skip HTML comments <!-- ... -->
		if strings.HasPrefix(src[i:], "<!--") {
			end := strings.Index(src[i+4:], "-->")
			if end < 0 {
				break
			}
			i += 4 + end + 3
			continue
		}

		if src[i] == '<' {
			// Closing tag </name>
			if i+1 < n && src[i+1] == '/' {
				end := strings.IndexByte(src[i+2:], '>')
				if end < 0 {
					return fmt.Errorf("stk: unterminated closing tag at offset %d", i)
				}
				if len(stack) > 1 {
					stack = stack[:len(stack)-1]
				}
				i += 2 + end + 1
				continue
			}

			// Opening or self-closing tag <name ...>
			tagEnd, err := findTagEnd(src, i+1)
			if err != nil {
				return err
			}
			rawTag := strings.TrimSpace(src[i+1 : tagEnd])
			selfClosing := false
			if strings.HasSuffix(rawTag, "/") {
				selfClosing = true
				rawTag = strings.TrimSpace(strings.TrimSuffix(rawTag, "/"))
			}
			if rawTag == "" {
				i = tagEnd + 1
				continue
			}

			name, attrStr := splitTagName(rawTag)
			kind, ok := tagKindFromName(name)
			if !ok {
				return fmt.Errorf("stk: unknown tag <%s>", name)
			}
			if len(v.nodes) >= maxNodes {
				return fmt.Errorf("stk: node limit (%d) exceeded", maxNodes)
			}

			node := Node{
				Kind:        kind,
				FirstChild:  -1,
				NextSibling: -1,
				Max:         100,
				Ratio:       0.5,
				IconSize:    18,
				ClickIdx:    -1,
				BoolIdx:     -1,
				FloatIdx:    -1,
				EditorIdx:   -1,
				ListIdx:     -1,
				SplitIdx:    -1,
				GlassIdx:    -1,
				TabStart:    -1,
				SpringIdx:   -1,
				AccOpenIdx:  -1,
				PaletteIdx:  -1,
				GridIdx:     -1,
				MenuIdx:     -1,
				ViewportIdx: -1,
			}
			parseAttrs(attrStr, &node, v.styles)

			// Compile-time <include src="..." if="..." /> expansion.
			if kind == TagInclude {
				if node.IncludeSrc == "" {
					return fmt.Errorf("stk: <include> requires src attribute")
				}
				if resolve == nil {
					return fmt.Errorf("stk: <include src=%q> requires Project (LoadDir/LoadFS)", node.IncludeSrc)
				}
				canonical, incRaw, err := resolve(node.IncludeSrc)
				if err != nil {
					return err
				}
				for _, prev := range activeStack {
					if prev == canonical {
						return fmt.Errorf("stk: circular <include> detected: %s -> %s", strings.Join(activeStack, " -> "), canonical)
					}
				}
				incSections, err := splitSections(incRaw)
				if err != nil {
					return err
				}
				if dSec, ok := incSections["data"]; ok {
					incData := make(State)
					parseDataSection(dSec, incData)
					for k, val := range incData {
						if _, exists := v.defaults[k]; !exists {
							v.defaults[k] = val
						}
					}
				}
				if sSec, ok := incSections["style"]; ok {
					incStyles := make(map[string]StyleRule)
					parseStyleSection(sSec, incStyles)
					for k, rule := range incStyles {
						if _, exists := v.styles[k]; !exists {
							v.styles[k] = rule
						}
					}
				}
				incUI := incRaw
				if uSec, ok := incSections["ui"]; ok {
					incUI = uSec
				} else if len(incSections) > 0 {
					incUI = ""
				}
				targetParent := stack[len(stack)-1]
				if node.IfExpr != "" {
					wrap := Node{
						Kind:        TagVStack,
						FirstChild:  -1,
						NextSibling: -1,
						IfExpr:      node.IfExpr,
						IfNegated:   node.IfNegated,
						ClickIdx:    -1,
						BoolIdx:     -1,
						FloatIdx:    -1,
						EditorIdx:   -1,
						ListIdx:     -1,
						SplitIdx:    -1,
						GlassIdx:    -1,
						TabStart:    -1,
						SpringIdx:   -1,
						AccOpenIdx:  -1,
						PaletteIdx:  -1,
						GridIdx:     -1,
						MenuIdx:     -1,
						ViewportIdx: -1,
					}
					wIdx := int32(len(v.nodes))
					v.nodes = append(v.nodes, wrap)
					appendChild(targetParent, wIdx)
					targetParent = wIdx
				}
				if incUI != "" {
					nextStack := append(activeStack, canonical)
					if err := v.parseUIFragment(incUI, targetParent, resolve, nextStack); err != nil {
						return err
					}
					// Refresh lastChild[targetParent] after recursive insertion.
					if c := v.nodes[targetParent].FirstChild; c >= 0 {
						for v.nodes[c].NextSibling >= 0 {
							c = v.nodes[c].NextSibling
						}
						lastChild[targetParent] = c
					}
				}
				i = tagEnd + 1
				continue
			}

			idx := int32(len(v.nodes))
			v.nodes = append(v.nodes, node)
			appendChild(stack[len(stack)-1], idx)

			if !selfClosing && !isVoidTag(kind) {
				if len(stack) >= maxDepth {
					return fmt.Errorf("stk: nesting depth limit (%d) exceeded", maxDepth)
				}
				stack = append(stack, idx)
			}
			i = tagEnd + 1
			continue
		}

		// Text content between tags.
		nextTag := strings.IndexByte(src[i:], '<')
		var textChunk string
		if nextTag < 0 {
			textChunk = src[i:]
			i = n
		} else {
			textChunk = src[i : i+nextTag]
			i += nextTag
		}
		trimmed := html.UnescapeString(strings.TrimSpace(textChunk))
		if trimmed == "" {
			continue
		}
		parentIdx := stack[len(stack)-1]
		if parentIdx > 0 {
			spans := parseInlineMarkdown(trimmed)
			v.nodes[parentIdx].Spans = append(v.nodes[parentIdx].Spans, spans...)
		}
	}

	return nil
}

func isVoidTag(k TagKind) bool {
	switch k {
	case TagDivider, TagSpacer, TagSlot, TagSlider, TagInput, TagToggle, TagTabs, TagSegmented, TagIcon, TagIconBtn, TagInclude, TagCommandPalette, TagDataGrid, TagMenu, TagViewport, TagSwatch, TagMarquee:
		return true
	default:
		return false
	}
}

func findTagEnd(src string, start int) (int, error) {
	var quote byte
	for i := start; i < len(src); i++ {
		c := src[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		if c == '>' {
			return i, nil
		}
	}
	return -1, fmt.Errorf("stk: unterminated tag starting at offset %d", start-1)
}

func splitTagName(raw string) (name, rest string) {
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			return raw[:i], strings.TrimSpace(raw[i+1:])
		}
	}
	return raw, ""
}

func parseAttrs(s string, node *Node, styles map[string]StyleRule) {
	i := 0
	n := len(s)
	for i < n {
		for i < n && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
			i++
		}
		if i >= n {
			break
		}
		kStart := i
		for i < n && s[i] != '=' && s[i] != ' ' && s[i] != '\t' && s[i] != '\n' && s[i] != '\r' {
			i++
		}
		key := strings.ToLower(s[kStart:i])
		for i < n && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		hasVal := false
		val := ""
		if i < n && s[i] == '=' {
			hasVal = true
			i++
			for i < n && (s[i] == ' ' || s[i] == '\t') {
				i++
			}
			if i < n && (s[i] == '"' || s[i] == '\'') {
				q := s[i]
				i++
				vStart := i
				for i < n && s[i] != q {
					i++
				}
				val = s[vStart:i]
				if i < n {
					i++
				}
			} else {
				vStart := i
				for i < n && s[i] != ' ' && s[i] != '\t' && s[i] != '\n' && s[i] != '\r' {
					i++
				}
				val = s[vStart:i]
			}
			val = html.UnescapeString(val)
		}

		if !hasVal {
			switch key {
			case "primary":
				node.Primary = true
			case "bold":
				node.Bold = true
			case "italic":
				node.Italic = true
			case "mono", "code":
				node.Mono = true
			case "accent":
				node.Accent = true
			case "ghost":
				node.Ghost = true
			case "disabled":
				node.Disabled = true
			case "vertical":
				node.Vertical = true
			case "fullwidth", "full-width":
				node.FullWidth = true
			case "active":
				node.ActiveExpr = "true"
			}
			continue
		}

		switch key {
		case "id":
			node.ID = strings.TrimSpace(val)
		case "class":
			node.Class = val
			for _, cls := range strings.Fields(val) {
				if strings.EqualFold(cls, "treerow") {
					node.FullWidth = true
				}
				if rule, ok := styles[cls]; ok {
					applyStyleRule(node, rule)
				}
			}
		case "style":
			if g, ok := parseGlassStyle(val); ok {
				node.GlassStyle = g
				node.HasGlass = true
			}
		case "gap":
			if f, err := strconv.ParseFloat(val, 32); err == nil {
				node.Gap = float32(f)
			}
		case "pad", "padding":
			if f, err := strconv.ParseFloat(val, 32); err == nil {
				node.Pad = float32(f)
			}
		case "radius":
			if f, err := strconv.ParseFloat(val, 32); err == nil {
				node.Radius = float32(f)
				node.HasRadius = true
			}
		case "width", "w":
			expr := strings.TrimSpace(val)
			if strings.HasPrefix(expr, "{{") && strings.HasSuffix(expr, "}}") {
				node.WExpr = strings.TrimSpace(expr[2 : len(expr)-2])
			} else if f, err := strconv.ParseFloat(expr, 32); err == nil {
				node.Width = float32(f)
			} else if expr != "" {
				node.WExpr = expr
			}
		case "height", "h":
			expr := strings.TrimSpace(val)
			if strings.HasPrefix(expr, "{{") && strings.HasSuffix(expr, "}}") {
				node.HExpr = strings.TrimSpace(expr[2 : len(expr)-2])
			} else if f, err := strconv.ParseFloat(expr, 32); err == nil {
				node.Height = float32(f)
			} else if expr != "" {
				node.HExpr = expr
			}
		case "justify":
			node.Justify = strings.ToLower(val)
		case "align":
			node.Align = strings.ToLower(val)
		case "bg":
			if c, ok := parseHexColor(val); ok {
				node.Bg = c
				node.HasBg = true
			}
		case "fg", "color":
			if c, ok := parseHexColor(val); ok {
				node.Fg = c
				node.HasFg = true
			}
		case "if":
			expr := strings.TrimSpace(val)
			if strings.HasPrefix(expr, "!") {
				node.IfNegated = true
				expr = strings.TrimSpace(expr[1:])
			}
			node.IfExpr = expr
		case "for":
			// "item in items"
			parts := strings.Split(val, " in ")
			if len(parts) == 2 {
				node.ForVar = strings.TrimSpace(parts[0])
				node.ForListKey = strings.TrimSpace(parts[1])
			}
		case "bind":
			node.BindKey = strings.TrimSpace(val)
		case "on:click", "onclick":
			node.OnClick = strings.TrimSpace(val)
		case "on:change", "on:select", "onchange", "onselect":
			node.OnChange = strings.TrimSpace(val)
		case "on:close", "onclose":
			node.OnClose = strings.TrimSpace(val)
		case "x":
			expr := strings.TrimSpace(val)
			if strings.HasPrefix(expr, "{{") && strings.HasSuffix(expr, "}}") {
				node.XExpr = strings.TrimSpace(expr[2 : len(expr)-2])
			} else if f, err := strconv.ParseFloat(expr, 32); err == nil {
				node.PosX = float32(f)
			} else {
				node.XExpr = expr
			}
		case "y":
			expr := strings.TrimSpace(val)
			if strings.HasPrefix(expr, "{{") && strings.HasSuffix(expr, "}}") {
				node.YExpr = strings.TrimSpace(expr[2 : len(expr)-2])
			} else if f, err := strconv.ParseFloat(expr, 32); err == nil {
				node.PosY = float32(f)
			} else {
				node.YExpr = expr
			}
		case "name":
			if node.Kind == TagIcon {
				node.IconName = strings.TrimSpace(val)
			} else {
				node.SlotName = strings.TrimSpace(val)
			}
		case "icon":
			node.IconName = strings.TrimSpace(val)
		case "size":
			if f, err := strconv.ParseFloat(val, 32); err == nil && f > 0 {
				node.IconSize = float32(f)
			}
		case "anchor":
			node.Anchor = strings.ToLower(strings.TrimSpace(val))
		case "inset":
			if f, err := strconv.ParseFloat(val, 32); err == nil {
				node.InsetX = float32(f)
				node.InsetY = float32(f)
			}
		case "inset-x":
			if f, err := strconv.ParseFloat(val, 32); err == nil {
				node.InsetX = float32(f)
			}
		case "inset-y":
			if f, err := strconv.ParseFloat(val, 32); err == nil {
				node.InsetY = float32(f)
			}
		case "active":
			expr := strings.TrimSpace(val)
			if strings.HasPrefix(expr, "{{") && strings.HasSuffix(expr, "}}") {
				expr = strings.TrimSpace(expr[2 : len(expr)-2])
			}
			if strings.HasPrefix(expr, "!") {
				node.ActiveNegated = true
				expr = strings.TrimSpace(expr[1:])
			}
			node.ActiveExpr = expr
		case "title":
			node.Title = val
		case "open":
			node.HasOpenAttr = true
			expr := strings.TrimSpace(val)
			switch strings.ToLower(expr) {
			case "true", "1":
				node.OpenDefault = true
			case "false", "0":
				node.OpenDefault = false
			default:
				if strings.HasPrefix(expr, "!") {
					node.OpenNegated = true
					expr = strings.TrimSpace(expr[1:])
				}
				node.OpenExpr = expr
			}
		case "src":
			node.IncludeSrc = strings.TrimSpace(val)
		case "min":
			if f, err := strconv.ParseFloat(val, 32); err == nil {
				node.Min = float32(f)
			}
		case "max":
			if f, err := strconv.ParseFloat(val, 32); err == nil {
				node.Max = float32(f)
			}
		case "step":
			if f, err := strconv.ParseFloat(val, 32); err == nil {
				node.Step = float32(f)
			}
		case "label":
			node.Label = val
		case "value":
			node.HasValueAttr = true
			expr := strings.TrimSpace(val)
			if strings.HasPrefix(expr, "{{") && strings.HasSuffix(expr, "}}") {
				node.ValueExpr = strings.TrimSpace(expr[2 : len(expr)-2])
			} else if f, err := strconv.ParseFloat(expr, 32); err == nil {
				node.ValueDefault = float32(f)
			} else if expr != "" {
				node.ValueExpr = expr
			}
		case "ratio":
			if f, err := strconv.ParseFloat(val, 32); err == nil {
				node.Ratio = float32(f)
			}
		case "placeholder":
			node.Placeholder = val
		case "items":
			rawItems := strings.Split(val, ",")
			node.Items = make([]string, 0, len(rawItems))
			for _, it := range rawItems {
				if it = strings.TrimSpace(it); it != "" {
					node.Items = append(node.Items, it)
				}
			}
		case "columns":
			rawCols := strings.Split(val, ",")
			node.Columns = make([]string, 0, len(rawCols))
			for _, col := range rawCols {
				if col = strings.TrimSpace(col); col != "" {
					node.Columns = append(node.Columns, col)
				}
			}
		case "rows":
			node.RowsKey = strings.TrimSpace(val)
		case "axis":
			node.Vertical = strings.EqualFold(val, "vertical")
		}
	}
}
