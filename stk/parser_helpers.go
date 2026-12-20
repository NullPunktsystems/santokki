// SPDX-License-Identifier: Apache-2.0

package stk

import (
	"image/color"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/santokki/liquidglass"
)

func parseStyleSection(src string, dst map[string]StyleRule) {
	for _, rawLine := range strings.Split(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		idx := strings.IndexByte(line, ':')
		if idx <= 0 {
			continue
		}
		name := strings.TrimSpace(line[:idx])
		props := strings.Fields(line[idx+1:])
		rule := dst[name]
		for _, prop := range props {
			eq := strings.IndexByte(prop, '=')
			if eq <= 0 {
				continue
			}
			k := strings.ToLower(prop[:eq])
			val := strings.Trim(prop[eq+1:], `"'`)
			switch k {
			case "radius":
				if f, err := strconv.ParseFloat(val, 32); err == nil {
					rule.Radius = float32(f)
					rule.HasRadius = true
				}
			case "pad", "padding":
				if f, err := strconv.ParseFloat(val, 32); err == nil {
					rule.Pad = float32(f)
					rule.HasPad = true
				}
			case "gap":
				if f, err := strconv.ParseFloat(val, 32); err == nil {
					rule.Gap = float32(f)
					rule.HasGap = true
				}
			case "glass":
				if g, ok := parseGlassStyle(val); ok {
					rule.Glass = g
					rule.HasGlass = true
				}
			case "bg":
				if c, ok := parseHexColor(val); ok {
					rule.Bg = c
					rule.HasBg = true
				}
			case "fg", "color":
				if c, ok := parseHexColor(val); ok {
					rule.Fg = c
					rule.HasFg = true
				}
			}
		}
		dst[name] = rule
	}
}

func parseGlassStyle(s string) (liquidglass.StylePreset, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "clear":
		return liquidglass.StyleClear, true
	case "frosted":
		return liquidglass.StyleFrosted, true
	case "obsidian", "darkobsidian", "dark":
		return liquidglass.StyleDarkObsidian, true
	case "tinted":
		return liquidglass.StyleTinted, true
	case "prism":
		return liquidglass.StylePrism, true
	case "ultrathin", "thin":
		return liquidglass.StyleUltraThin, true
	case "industrial":
		return liquidglass.StyleIndustrial, true
	default:
		return liquidglass.StyleFrosted, false
	}
}

func parseHexColor(s string) (color.NRGBA, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	switch len(s) {
	case 6:
		v, err := strconv.ParseUint(s, 16, 32)
		if err != nil {
			return color.NRGBA{}, false
		}
		return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}, true
	case 8:
		v, err := strconv.ParseUint(s, 16, 32)
		if err != nil {
			return color.NRGBA{}, false
		}
		return color.NRGBA{R: uint8(v >> 24), G: uint8(v >> 16), B: uint8(v >> 8), A: uint8(v)}, true
	default:
		return color.NRGBA{}, false
	}
}

func applyStyleRule(node *Node, rule StyleRule) {
	if node == nil {
		return
	}
	if rule.HasRadius {
		node.Radius = rule.Radius
		node.HasRadius = true
	}
	if rule.HasPad {
		node.Pad = rule.Pad
	}
	if rule.HasGap {
		node.Gap = rule.Gap
	}
	if rule.HasGlass {
		node.GlassStyle = rule.Glass
		node.HasGlass = true
	}
	if rule.HasBg {
		node.Bg = rule.Bg
		node.HasBg = true
	}
	if rule.HasFg {
		node.Fg = rule.Fg
		node.HasFg = true
	}
}

// parseInlineMarkdown pre-parses **bold**, *italic*, and `code` spans plus {{key}} templates.
func parseInlineMarkdown(s string) []TextSpan {
	var spans []TextSpan
	i := 0
	n := len(s)
	plainStart := 0

	flushPlain := func(end int) {
		if end > plainStart {
			spans = append(spans, TextSpan{
				Style: SpanPlain,
				Parts: parseTemplateParts(s[plainStart:end]),
			})
		}
	}

	for i < n {
		if i+1 < n && s[i] == '*' && s[i+1] == '*' {
			if closeIdx := strings.Index(s[i+2:], "**"); closeIdx > 0 {
				flushPlain(i)
				spans = append(spans, TextSpan{
					Style: SpanBold,
					Parts: parseTemplateParts(s[i+2 : i+2+closeIdx]),
				})
				i = i + 2 + closeIdx + 2
				plainStart = i
				continue
			}
		}
		if s[i] == '`' {
			if closeIdx := strings.IndexByte(s[i+1:], '`'); closeIdx > 0 {
				flushPlain(i)
				spans = append(spans, TextSpan{
					Style: SpanCode,
					Parts: parseTemplateParts(s[i+1 : i+1+closeIdx]),
				})
				i = i + 1 + closeIdx + 1
				plainStart = i
				continue
			}
		}
		if s[i] == '*' {
			if closeIdx := strings.IndexByte(s[i+1:], '*'); closeIdx > 0 {
				flushPlain(i)
				spans = append(spans, TextSpan{
					Style: SpanItalic,
					Parts: parseTemplateParts(s[i+1 : i+1+closeIdx]),
				})
				i = i + 1 + closeIdx + 1
				plainStart = i
				continue
			}
		}
		i++
	}
	flushPlain(n)
	return spans
}

func parseTemplateParts(s string) []TemplatePart {
	var parts []TemplatePart
	i := 0
	for i < len(s) {
		openIdx := strings.Index(s[i:], "{{")
		if openIdx < 0 {
			parts = append(parts, TemplatePart{Text: s[i:]})
			break
		}
		if openIdx > 0 {
			parts = append(parts, TemplatePart{Text: s[i : i+openIdx]})
		}
		varStart := i + openIdx + 2
		closeIdx := strings.Index(s[varStart:], "}}")
		if closeIdx < 0 {
			parts = append(parts, TemplatePart{Text: s[i+openIdx:]})
			break
		}
		key := strings.TrimSpace(s[varStart : varStart+closeIdx])
		if key != "" {
			parts = append(parts, TemplatePart{IsVar: true, Text: key})
		}
		i = varStart + closeIdx + 2
	}
	return parts
}
