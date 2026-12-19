// SPDX-License-Identifier: Apache-2.0

package codeview

import (
	"bytes"
	"fmt"
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func TestTokenizeLanguages(t *testing.T) {
	var toks []Token

	// Go
	toks = TokenizeLine(LangGo, []byte(`func main() { x := 42; s := "hi" // note`), toks)
	hasKW, hasNum, hasStr, hasCmt := false, false, false, false
	for _, tk := range toks {
		switch tk.Kind {
		case TokKeyword:
			hasKW = true
		case TokNumber:
			hasNum = true
		case TokString:
			hasStr = true
		case TokComment:
			hasCmt = true
		}
	}
	if !hasKW || !hasNum || !hasStr || !hasCmt {
		t.Fatalf("Go tokenizer missed token kinds: kw=%v num=%v str=%v cmt=%v", hasKW, hasNum, hasStr, hasCmt)
	}

	// Log
	toks = TokenizeLine(LangLog, []byte(`2026-12-19 ERROR solver diverged WARN retry INFO ok`), toks)
	hasErr, hasWarn, hasInfo := false, false, false
	for _, tk := range toks {
		switch tk.Kind {
		case TokError:
			hasErr = true
		case TokWarn:
			hasWarn = true
		case TokInfo:
			hasInfo = true
		}
	}
	if !hasErr || !hasWarn || !hasInfo {
		t.Fatalf("Log tokenizer missed severity tags: err=%v warn=%v info=%v", hasErr, hasWarn, hasInfo)
	}

	// Diff
	toks = TokenizeLine(LangDiff, []byte("+added line"), toks)
	if len(toks) != 1 || toks[0].Kind != TokDiffAdd {
		t.Fatalf("expected TokDiffAdd, got %+v", toks)
	}

	// STK
	toks = TokenizeLine(LangSTK, []byte(`<glass class="card">hello</glass>`), toks)
	if len(toks) == 0 || toks[0].Kind != TokTag {
		t.Fatalf("expected TokTag for STK, got %+v", toks)
	}
}

func build100kLinesGo() []byte {
	var buf bytes.Buffer
	buf.Grow(100000 * 52)
	for i := 0; i < 100000; i++ {
		fmt.Fprintf(&buf, "func stage%06d(x int) int { return x + %d } // tick\n", i, i%97)
	}
	return buf.Bytes()
}

func TestCodeViewIndexingAndSearch(t *testing.T) {
	cv := New(LangGo)
	cv.SetText([]byte("package main\nfunc hello() {\n\treturn // ok\n}\n"))
	if cv.LineCount() != 4 {
		t.Fatalf("LineCount() = %d, want 4", cv.LineCount())
	}
	if got := string(cv.LineBytes(1)); got != "func hello() {" {
		t.Fatalf("LineBytes(1) = %q", got)
	}
	cv.SetSearch([]byte("HELLO"))
	cv.ActiveLine = 1

	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(800, 400)),
	}
	rendered := 0
	cv.Layout(gtx, func(gtx layout.Context, lineNum int, line []byte, tokens []Token, gutterWidthPx int) layout.Dimensions {
		rendered++
		return layout.Dimensions{Size: gtx.Constraints.Max}
	})
	if rendered != 4 {
		t.Fatalf("rendered %d lines, want 4", rendered)
	}
}

func BenchmarkCodeView100kLines(b *testing.B) {
	cv := New(LangGo)
	cv.SetText(build100kLinesGo())
	cv.ScrollY = 50000 * 20 // scroll to line 50,000
	cv.ActiveLine = 50005
	cv.SetSearch([]byte("return"))

	var ops op.Ops
	ops.Reserve(128*1024, 128)
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1280, 720)),
	}
	renderLine := func(gtx layout.Context, lineNum int, line []byte, tokens []Token, gutterWidthPx int) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}

	// Warm up backing buffers.
	_ = cv.Layout(gtx, renderLine)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ops.Reset()
		_ = cv.Layout(gtx, renderLine)
	}
}
