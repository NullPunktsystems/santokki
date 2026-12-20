// SPDX-License-Identifier: Apache-2.0

package stk

import "strings"

// FacadeImportPath is the sole Santokki import path permitted inside downstream
// application UI packages built on .stk (for example, internal/ui/stkui/...).
//
// Downstream applications MUST NOT import low-level Santokki subpackages such as
// santokki/app, santokki/layout, santokki/op, santokki/op/paint, santokki/op/clip,
// santokki/widget, santokki/io/*, santokki/gpu, santokki/liquidglass, santokki/unit,
// santokki/f32, santokki/text, or santokki/font directly. Any capability needed by
// a downstream .stk application belongs in github.com/NullPunktsystems/santokki/stk.
const FacadeImportPath = "github.com/NullPunktsystems/santokki/stk"

const santokkiModulePrefix = "github.com/NullPunktsystems/santokki/"

// IsForbiddenSubpackageImport reports whether importPath directly imports a
// low-level Santokki subpackage instead of the self-contained stk facade.
// Downstream archcheck tests can call this helper on every go/ast ImportSpec
// inside their .stk UI packages.
func IsForbiddenSubpackageImport(importPath string) bool {
	cleaned := strings.Trim(strings.TrimSpace(importPath), `"`)
	if cleaned == "" || cleaned == FacadeImportPath {
		return false
	}
	return strings.HasPrefix(cleaned, santokkiModulePrefix)
}
