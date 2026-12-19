// SPDX-License-Identifier: Apache-2.0

package terminal

import (
	"fmt"
	"image"
	"image/color"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func TestParseANSI16_256_TrueColor(t *testing.T) {
	raw := []byte("\x1b[1;31mERR\x1b[0m \x1b[38;5;208mWARN\x1b[0m \x1b[38;2;232;111;58mSIGNAL\x1b[0m")
	plain, spans := ParseANSI(raw, nil, nil)
	if string(plain) != "ERR WARN SIGNAL" {
		t.Fatalf("plain = %q, want %q", string(plain), "ERR WARN SIGNAL")
	}
	if len(spans) < 5 {
		t.Fatalf("expected >=5 spans, got %d: %+v", len(spans), spans)
	}
	if !spans[0].Style.Bold || spans[0].Style.Fg != ansi16[1] {
		t.Fatalf("span 0 expected bold red, got %+v", spans[0].Style)
	}
	if spans[2].Style.Fg != Color256(208) {
		t.Fatalf("span 2 expected color 208, got %+v", spans[2].Style)
	}
	wantRGB := color.NRGBA{R: 232, G: 111, B: 58, A: 255}
	if spans[4].Style.Fg != wantRGB {
		t.Fatalf("span 4 expected %+v, got %+v", wantRGB, spans[4].Style.Fg)
	}
}

func TestScrollbackRingAndFollowTail(t *testing.T) {
	term := New(4)
	for i := 0; i < 6; i++ {
		fmt.Fprintf(term, "\x1b[32m[ok]\x1b[0m step %d\n", i)
	}
	if term.Scrollback.Len() != 4 {
		t.Fatalf("Len() = %d, want 4", term.Scrollback.Len())
	}
	if got := string(term.Scrollback.Line(0)); got != "\x1b[32m[ok]\x1b[0m step 2" {
		t.Fatalf("oldest line = %q, want step 2", got)
	}
	if got := string(term.Scrollback.Line(3)); got != "\x1b[32m[ok]\x1b[0m step 5" {
		t.Fatalf("newest line = %q, want step 5", got)
	}
}

func BenchmarkTerminal10kANSILines(b *testing.B) {
	term := New(10000)
	for i := 0; i < 10000; i++ {
		fmt.Fprintf(term, "\x1b[38;2;232;111;58m[%05d]\x1b[0m \x1b[1;32mPASS\x1b[0m \x1b[38;5;39mpkg/solver\x1b[0m dt=0.%03dms\n", i, i%999)
	}
	term.FollowTail = true
	term.SetSearch([]byte("PASS"))

	var ops op.Ops
	ops.Reserve(128*1024, 128)
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1280, 720)),
	}
	renderHdr := func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	renderLine := func(gtx layout.Context, lineIdx int, plain []byte, spans []Span) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}

	// Warm up backing buffers once.
	_ = term.Layout(gtx, renderHdr, renderLine)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ops.Reset()
		_ = term.Layout(gtx, renderHdr, renderLine)
	}
}
