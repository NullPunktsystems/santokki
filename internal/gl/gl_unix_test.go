// SPDX-License-Identifier: Unlicense OR MIT

//go:build darwin || linux || freebsd || openbsd

package gl

import (
	"strings"
	"testing"
)

func TestShaderSourceHeapAllocatedString(t *testing.T) {
	t.Parallel()

	f := newNoopShaderSourceFunctions()

	// Static string literal.
	f.ShaderSource(Shader{V: 1}, "#version 300 es\nvoid main() {}\n")

	// Empty string.
	f.ShaderSource(Shader{V: 2}, "")

	// Dynamically heap-allocated Go string (regression for cgo pointer-to-Go-pointer panic).
	heapSrc := "#version 300 es\n" + strings.Repeat("void helper() {}\n", 8) + "void main() {}\n"
	f.ShaderSource(Shader{V: 3}, heapSrc)
}
