// SPDX-License-Identifier: Apache-2.0

package svg

import (
	"sort"
	"sync"
)

// IconID identifies a built-in industrial CAD/UI vector icon.
type IconID string

const (
	IconPlay        IconID = "play"
	IconPause       IconID = "pause"
	IconSearch      IconID = "search"
	IconFolder      IconID = "folder"
	IconFile        IconID = "file"
	IconChevron     IconID = "chevron"
	IconChevronDown IconID = "chevron-down"
	IconChevronLeft IconID = "chevron-left"
	IconChevronUp   IconID = "chevron-up"
	IconClose       IconID = "close"
	IconCheck       IconID = "check"
	IconWarning     IconID = "warning"
	IconSettings    IconID = "settings"
	IconEye         IconID = "eye"
	IconLock        IconID = "lock"
	IconGrid        IconID = "grid"
	IconCube        IconID = "cube"
	IconLayers      IconID = "layers"
	IconPlus        IconID = "plus"
	IconMinus       IconID = "minus"
	IconCursor      IconID = "cursor"
	IconMove        IconID = "move"
	IconScale       IconID = "scale"
	IconRotate      IconID = "rotate"
	IconMeasure     IconID = "measure"
	IconComment     IconID = "comment"
)

var builtinIconSources = map[IconID]string{
	IconPlay: `<svg viewBox="0 0 24 24" fill="currentColor" stroke="none">
  <path d="M6.5 4.5 L19.5 12 L6.5 19.5 Z"/>
</svg>`,

	IconPause: `<svg viewBox="0 0 24 24" fill="currentColor" stroke="none">
  <rect x="6" y="4.5" width="4" height="15" rx="1"/>
  <rect x="14" y="4.5" width="4" height="15" rx="1"/>
</svg>`,

	IconSearch: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
  <circle cx="10.5" cy="10.5" r="6.5"/>
  <line x1="15.3" y1="15.3" x2="20.5" y2="20.5"/>
</svg>`,

	IconFolder: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
  <path d="M3 6.5 C3 5.4 3.9 4.5 5 4.5 H9.4 L11.4 7 H19 C20.1 7 21 7.9 21 9 V17.5 C21 18.6 20.1 19.5 19 19.5 H5 C3.9 19.5 3 18.6 3 17.5 Z"/>
</svg>`,

	IconFile: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
  <path d="M6 3.5 H14 L18.5 8 V20.5 H6 Z"/>
  <path d="M14 3.5 V8 H18.5"/>
</svg>`,

	IconChevron: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
  <path d="M9 5.5 L15.5 12 L9 18.5"/>
</svg>`,

	IconChevronDown: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
  <path d="M5.5 9 L12 15.5 L18.5 9"/>
</svg>`,

	IconChevronLeft: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
  <path d="M15 5.5 L8.5 12 L15 18.5"/>
</svg>`,

	IconChevronUp: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
  <path d="M5.5 15 L12 8.5 L18.5 15"/>
</svg>`,

	IconClose: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
  <line x1="6" y1="6" x2="18" y2="18"/>
  <line x1="18" y1="6" x2="6" y2="18"/>
</svg>`,

	IconCheck: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2">
  <path d="M4.5 12.5 L9.5 17.5 L19.5 6.5"/>
</svg>`,

	IconWarning: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
  <path d="M12 3.5 L21 19.5 H3 Z"/>
  <line x1="12" y1="9.5" x2="12" y2="14"/>
  <circle cx="12" cy="17" r="0.9" fill="currentColor" stroke="none"/>
</svg>`,

	IconSettings: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
  <circle cx="12" cy="12" r="3.2"/>
  <path d="M12 2.5 V5 M12 19 V21.5 M2.5 12 H5 M19 12 H21.5 M5.3 5.3 L7.1 7.1 M16.9 16.9 L18.7 18.7 M18.7 5.3 L16.9 7.1 M7.1 16.9 L5.3 18.7"/>
  <circle cx="12" cy="12" r="7.2"/>
</svg>`,

	IconEye: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
  <path d="M2.5 12 C5 7 8.2 5.5 12 5.5 C15.8 5.5 19 7 21.5 12 C19 17 15.8 18.5 12 18.5 C8.2 18.5 5 17 2.5 12 Z"/>
  <circle cx="12" cy="12" r="2.8"/>
</svg>`,

	IconLock: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
  <rect x="5" y="10.5" width="14" height="10" rx="2"/>
  <path d="M8 10.5 V7.5 A4 4 0 0 1 16 7.5 V10.5"/>
  <circle cx="12" cy="15.5" r="1.1" fill="currentColor" stroke="none"/>
</svg>`,

	IconGrid: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
  <rect x="3.5" y="3.5" width="7" height="7" rx="1"/>
  <rect x="13.5" y="3.5" width="7" height="7" rx="1"/>
  <rect x="3.5" y="13.5" width="7" height="7" rx="1"/>
  <rect x="13.5" y="13.5" width="7" height="7" rx="1"/>
</svg>`,

	IconCube: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
  <path d="M12 2.8 L20.2 7.5 V16.5 L12 21.2 L3.8 16.5 V7.5 Z"/>
  <path d="M3.8 7.5 L12 12.2 L20.2 7.5"/>
  <line x1="12" y1="12.2" x2="12" y2="21.2"/>
</svg>`,

	IconLayers: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
  <path d="M12 3.5 L21 8.2 L12 12.9 L3 8.2 Z"/>
  <path d="M3 12.2 L12 16.9 L21 12.2"/>
  <path d="M3 16.2 L12 20.9 L21 16.2"/>
</svg>`,

	IconPlus: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
  <line x1="12" y1="5" x2="12" y2="19"/>
  <line x1="5" y1="12" x2="19" y2="12"/>
</svg>`,

	IconMinus: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
  <line x1="5" y1="12" x2="19" y2="12"/>
</svg>`,

	IconCursor: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
  <path d="M5.5 3.5 L18.5 11.5 L12.5 13 L10 19.5 Z"/>
</svg>`,

	IconMove: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
  <line x1="12" y1="3.5" x2="12" y2="20.5"/>
  <line x1="3.5" y1="12" x2="20.5" y2="12"/>
  <path d="M9 6.5 L12 3.5 L15 6.5"/>
  <path d="M9 17.5 L12 20.5 L15 17.5"/>
  <path d="M6.5 9 L3.5 12 L6.5 15"/>
  <path d="M17.5 9 L20.5 12 L17.5 15"/>
</svg>`,

	IconScale: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
  <rect x="4" y="4" width="16" height="16" rx="2"/>
  <path d="M14 10 L18 6 M18 6 H14.5 M18 6 V9.5"/>
  <path d="M10 14 L6 18 M6 18 H9.5 M6 18 V14.5"/>
</svg>`,

	IconRotate: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
  <path d="M19.5 12 A7.5 7.5 0 1 1 17.3 6.7"/>
  <path d="M17.5 3.5 V7.5 H13.5"/>
</svg>`,

	IconMeasure: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
  <rect x="3" y="8" width="18" height="8" rx="1.5"/>
  <line x1="7" y1="8" x2="7" y2="12"/>
  <line x1="11" y1="8" x2="11" y2="11"/>
  <line x1="15" y1="8" x2="15" y2="12"/>
  <line x1="19" y1="8" x2="19" y2="11"/>
</svg>`,

	IconComment: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
  <path d="M4 5.5 C4 4.4 4.9 3.5 6 3.5 H18 C19.1 3.5 20 4.4 20 5.5 V14.5 C20 15.6 19.1 16.5 18 16.5 H9.5 L5 20.5 V16.5 H6 C4.9 16.5 4 15.6 4 14.5 Z"/>
</svg>`,
}

// Canonical vector paths from assets/santokki.svg (500x500 viewBox).
const santokkiMarkPathsSVG = `
  <g fill="#000000">
    <path d="
      M 118,224
      C 122,165 166,126 220,126
      C 262,126 286,158 308,158
      C 320,158 325,146 318,132
      C 302,102 276,70 274,50
      C 273,38 289,36 304,46
      C 326,61 336,92 354,110
      C 382,130 414,148 426,182
      C 433,202 426,220 404,224
      C 384,227 368,226 356,244
      C 340,270 320,298 292,314
      C 298,266 282,218 234,196
      C 268,220 282,266 276,324
      C 275,332 280,335 292,334
      C 326,330 362,331 384,340
      C 398,346 396,363 380,365
      C 356,368 328,358 290,366
      C 268,371 256,366 246,350
      C 232,326 208,316 174,306
      C 134,294 115,262 118,224
      Z
    " />
    <path d="
      M 114,224
      C 96,208 72,214 68,234
      C 64,254 84,268 106,258
      C 114,254 117,240 114,224
      Z
    " />
    <path d="
      M 304,136
      C 272,128 236,112 230,88
      C 227,74 241,65 256,72
      C 276,82 292,110 304,136
      Z
    " />
    <path d="
      M 230,342
      C 235,350 239,358 242,366
      C 222,380 200,384 182,382
      C 168,380 168,360 184,358
      C 202,356 216,356 230,342
      Z
    " />
  </g>
`

const santokkiLogoSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 500 500" width="500" height="500">
  <rect width="500" height="500" fill="#FFFFFF" />` + santokkiMarkPathsSVG + `</svg>`

const santokkiMarkSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 500 500" width="500" height="500">` + santokkiMarkPathsSVG + `</svg>`

var (
	iconsOnce     sync.Once
	compiledIcons map[IconID]*Document
	sortedIconIDs []IconID

	logoOnce        sync.Once
	compiledLogoDoc *Document
	compiledMarkDoc *Document
)

func initIcons() {
	compiledIcons = make(map[IconID]*Document, len(builtinIconSources))
	sortedIconIDs = make([]IconID, 0, len(builtinIconSources))
	for id, src := range builtinIconSources {
		compiledIcons[id] = MustParseDocument(src)
		sortedIconIDs = append(sortedIconIDs, id)
	}
	sort.Slice(sortedIconIDs, func(i, j int) bool {
		return sortedIconIDs[i] < sortedIconIDs[j]
	})
}

// Icon returns the precompiled vector Document for a built-in CAD/UI icon.
// The returned Document is immutable and safe for concurrent 0-alloc draws.
func Icon(id IconID) (*Document, bool) {
	iconsOnce.Do(initIcons)
	doc, ok := compiledIcons[id]
	return doc, ok
}

// IconByName resolves a built-in vector icon by its string name (e.g. "cursor",
// "move", "scale", "rotate", "measure", "grid", "comment", "check", "search",
// "settings", "eye", "lock", "layers", "cube", "plus", "close", "chevron").
func IconByName(name string) (*Document, bool) {
	return Icon(IconID(name))
}

// MustIcon returns the precompiled built-in icon Document or panics if unknown.
func MustIcon(id IconID) *Document {
	doc, ok := Icon(id)
	if !ok {
		panic("svg: unknown icon ID: " + string(id))
	}
	return doc
}

// AllIconIDs returns a sorted copy of all built-in icon identifiers.
func AllIconIDs() []IconID {
	iconsOnce.Do(initIcons)
	out := make([]IconID, len(sortedIconIDs))
	copy(out, sortedIconIDs)
	return out
}

func initSantokkiLogos() {
	compiledLogoDoc = MustParseDocument(santokkiLogoSVG)
	compiledMarkDoc = MustParseDocument(santokkiMarkSVG)
}

// SantokkiLogo returns the precompiled native vector Document of assets/santokki.svg
// (white 500x500 background + 4-path Santokki rabbit silhouette).
func SantokkiLogo() *Document {
	logoOnce.Do(initSantokkiLogos)
	return compiledLogoDoc
}

// SantokkiMark returns the precompiled transparent-background vector mark of
// the Santokki rabbit silhouette, ready for DrawTinted in any UI theme.
func SantokkiMark() *Document {
	logoOnce.Do(initSantokkiLogos)
	return compiledMarkDoc
}
