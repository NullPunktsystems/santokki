// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseBenchOutputAndMarkdown(t *testing.T) {
	t.Parallel()

	sample := `goos: linux
goarch: amd64
pkg: github.com/NullPunktsystems/santokki/op/clip
cpu: Intel(R) Xeon(R) CPU @ 2.20GHz
BenchmarkClipRRect256-8     50000    24000 ns/op    0 B/op    0 allocs/op
BenchmarkClipRRect256-8     50000    26000 ns/op    0 B/op    0 allocs/op
pkg: github.com/NullPunktsystems/santokki/text
BenchmarkShaperLiveTelemetry_FastDigits-8   2000000   650.0 ns/op   0 B/op   0 allocs/op
`
	rows := parseBenchOutput(strings.NewReader(sample))
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(rows))
	}
	if rows[0].pkg != "op/clip" || rows[0].name != "BenchmarkClipRRect256" || rows[0].runs != 2 {
		t.Fatalf("unexpected row[0]: %+v", rows[0])
	}
	var md bytes.Buffer
	printMarkdown(&md, []string{"test", "-run=^$", "-bench=.", "-benchmem"}, rows)
	out := md.String()
	if !strings.Contains(out, "`BenchmarkClipRRect256`") || !strings.Contains(out, "25.00 us/op") {
		t.Fatalf("unexpected markdown:\n%s", out)
	}
	if !strings.Contains(out, "`BenchmarkShaperLiveTelemetry_FastDigits`") || !strings.Contains(out, "650.0 ns/op") {
		t.Fatalf("unexpected markdown:\n%s", out)
	}
}
