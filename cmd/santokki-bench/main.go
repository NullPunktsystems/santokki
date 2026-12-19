// SPDX-License-Identifier: Apache-2.0

// Command santokki-bench runs reproducible Go benchmarks across Santokki's hot
// packages and prints a Markdown summary table with exact command, hardware,
// Go toolchain, mean latency (ns/op), bytes allocated (B/op), and allocs/op.
//
// Usage:
//
//	go run ./cmd/santokki-bench
//	go run ./cmd/santokki-bench -count=3 -benchtime=500ms
package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

var defaultPackages = []string{
	"./liquidglass",
	"./text",
	"./op/clip",
	"./op/paint",
	"./gpu",
	"./widget/datagrid",
	"./widget/splitter",
	"./widget/toast",
	"./io/a11y",
	"./io/focus",
	"./io/shortcut",
	"./layout/ui",
}

type benchSample struct {
	pkg      string
	name     string
	nsPerOp  float64
	bPerOp   float64
	allocsOp float64
}

type benchSummary struct {
	pkg      string
	name     string
	runs     int
	nsSum    float64
	bSum     float64
	allocSum float64
}

func main() {
	count := flag.Int("count", 3, "number of benchmark iterations per package")
	benchtime := flag.String("benchtime", "", "optional -benchtime value passed to go test (e.g. 500ms)")
	pkgsFlag := flag.String("pkgs", "", "comma-separated list of packages (defaults to Santokki hot packages)")
	raw := flag.Bool("raw", false, "also print raw go test benchmark output to stderr")
	flag.Parse()

	pkgs := defaultPackages
	if strings.TrimSpace(*pkgsFlag) != "" {
		pkgs = nil
		for _, p := range strings.Split(*pkgsFlag, ",") {
			if p = strings.TrimSpace(p); p != "" {
				pkgs = append(pkgs, p)
			}
		}
	}

	args := []string{"test", "-run=^$", "-bench=.", "-benchmem", fmt.Sprintf("-count=%d", max(1, *count))}
	if strings.TrimSpace(*benchtime) != "" {
		args = append(args, "-benchtime="+strings.TrimSpace(*benchtime))
	}
	args = append(args, pkgs...)

	cmd := exec.Command("go", args...)
	var outBuf bytes.Buffer
	if *raw {
		cmd.Stdout = io.MultiWriter(&outBuf, os.Stderr)
		cmd.Stderr = os.Stderr
	} else {
		cmd.Stdout = &outBuf
		cmd.Stderr = os.Stderr
	}

	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "santokki-bench: go %s failed: %v\n", strings.Join(args, " "), err)
		os.Exit(1)
	}

	summaries := parseBenchOutput(&outBuf)
	printMarkdown(os.Stdout, args, summaries)
}

func parseBenchOutput(r io.Reader) []*benchSummary {
	var order []*benchSummary
	byKey := make(map[string]*benchSummary)
	curPkg := ""

	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "pkg:") {
			curPkg = strings.TrimSpace(strings.TrimPrefix(line, "pkg:"))
			curPkg = strings.TrimPrefix(curPkg, "github.com/NullPunktsystems/santokki/")
			continue
		}
		if !strings.HasPrefix(line, "Benchmark") {
			continue
		}
		s, ok := parseBenchLine(curPkg, line)
		if !ok {
			continue
		}
		key := s.pkg + "|" + s.name
		agg, exists := byKey[key]
		if !exists {
			agg = &benchSummary{pkg: s.pkg, name: s.name}
			byKey[key] = agg
			order = append(order, agg)
		}
		agg.runs++
		agg.nsSum += s.nsPerOp
		agg.bSum += s.bPerOp
		agg.allocSum += s.allocsOp
	}
	return order
}

func parseBenchLine(pkg, line string) (benchSample, bool) {
	fields := strings.Fields(line)
	if len(fields) < 4 {
		return benchSample{}, false
	}
	name := fields[0]
	if idx := strings.LastIndexByte(name, '-'); idx > 0 {
		if _, err := strconv.Atoi(name[idx+1:]); err == nil {
			name = name[:idx]
		}
	}
	sample := benchSample{pkg: pkg, name: name}
	foundNs := false
	for i := 2; i+1 < len(fields); i++ {
		switch fields[i+1] {
		case "ns/op":
			if v, err := strconv.ParseFloat(fields[i], 64); err == nil {
				sample.nsPerOp = v
				foundNs = true
			}
		case "B/op":
			if v, err := strconv.ParseFloat(fields[i], 64); err == nil {
				sample.bPerOp = v
			}
		case "allocs/op":
			if v, err := strconv.ParseFloat(fields[i], 64); err == nil {
				sample.allocsOp = v
			}
		}
	}
	return sample, foundNs
}

func detectCPU() string {
	if data, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "model name") {
				if idx := strings.IndexByte(line, ':'); idx >= 0 {
					return strings.TrimSpace(line[idx+1:])
				}
			}
		}
	}
	return fmt.Sprintf("%s/%s (%d cores)", runtime.GOOS, runtime.GOARCH, runtime.NumCPU())
}

func formatLatency(ns float64) string {
	switch {
	case ns >= 1_000_000:
		return fmt.Sprintf("%.2f ms/op", ns/1_000_000)
	case ns >= 1_000:
		return fmt.Sprintf("%.2f us/op", ns/1_000)
	default:
		return fmt.Sprintf("%.1f ns/op", ns)
	}
}

func printMarkdown(w io.Writer, goArgs []string, rows []*benchSummary) {
	fmt.Fprintf(w, "### Santokki Benchmark Summary\n\n")
	fmt.Fprintf(w, "- **Command:** `go %s`\n", strings.Join(goArgs, " "))
	fmt.Fprintf(w, "- **Host:** `%s` (%d logical CPUs, `%s/%s`, `%s`)\n\n",
		detectCPU(), runtime.NumCPU(), runtime.GOOS, runtime.GOARCH, runtime.Version())
	fmt.Fprintf(w, "| Package | Benchmark | Mean Latency | B/op | allocs/op |\n")
	fmt.Fprintf(w, "| :--- | :--- | ---: | ---: | ---: |\n")
	for _, r := range rows {
		n := float64(max(1, r.runs))
		fmt.Fprintf(w, "| `%s` | `%s` | %s | %.0f | %.0f |\n",
			r.pkg, r.name, formatLatency(r.nsSum/n), r.bSum/n, r.allocSum/n)
	}
}
