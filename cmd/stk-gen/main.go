// SPDX-License-Identifier: Apache-2.0

// Command stk-gen validates .stk declarative UI files at compile time and
// generates typed Go State, Actions, and Slots structs so applications have
// zero runtime string-key typos. Compatible with `go generate`.
//
// Usage:
//
//	//go:generate go run github.com/NullPunktsystems/santokki/cmd/stk-gen -in inspector.stk -out inspector_stk_gen.go -pkg ui -name Inspector
package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/NullPunktsystems/santokki/stk"
)

func main() {
	inPath := flag.String("in", "", "input .stk file path")
	outPath := flag.String("out", "", "output Go file path (default: <in>_stk_gen.go)")
	pkgName := flag.String("pkg", "main", "target Go package name")
	typeName := flag.String("name", "", "generated type prefix (default: derived from input filename)")
	checkOnly := flag.Bool("check", false, "validate .stk file(s) without writing generated Go code")
	flag.Parse()

	if err := run(*inPath, *outPath, *pkgName, *typeName, *checkOnly, flag.Args()); err != nil {
		fmt.Fprintf(os.Stderr, "stk-gen: %v\n", err)
		os.Exit(1)
	}
}

func cleanDirPattern(p string) string {
	p = strings.TrimSuffix(p, "/...")
	p = strings.TrimSuffix(p, `\...`)
	if p == "" {
		return "."
	}
	return p
}

func isDirPath(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func run(inPath, outPath, pkgName, typeName string, checkOnly bool, extraArgs []string) error {
	if checkOnly {
		paths := extraArgs
		if inPath != "" {
			paths = append([]string{inPath}, paths...)
		}
		if len(paths) == 0 {
			return fmt.Errorf("no input .stk files or directories provided")
		}
		for _, p := range paths {
			clean := cleanDirPattern(p)
			if isDirPath(clean) {
				if _, err := stk.LoadDir(clean); err != nil {
					return fmt.Errorf("validate dir %s: %w", p, err)
				}
				continue
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				return fmt.Errorf("read %s: %w", p, err)
			}
			v, err := stk.Parse(string(raw))
			if err != nil {
				return fmt.Errorf("validate %s: %w", p, err)
			}
			if v.NodeCount() <= 1 {
				return fmt.Errorf("validate %s: empty UI section", p)
			}
		}
		return nil
	}

	if inPath == "" && len(extraArgs) > 0 {
		inPath = extraArgs[0]
	}
	if inPath == "" {
		return fmt.Errorf("-in is required")
	}
	if pkgName == "" {
		pkgName = "main"
	}

	clean := cleanDirPattern(inPath)
	if isDirPath(clean) {
		if typeName == "" {
			typeName = exportIdent(filepath.Base(clean))
		}
		code, err := GenerateProject(clean, pkgName, typeName)
		if err != nil {
			return fmt.Errorf("generate project %s: %w", inPath, err)
		}
		if outPath == "" {
			outPath = filepath.Join(clean, "stk_project_gen.go")
		}
		if err := os.WriteFile(outPath, code, 0o644); err != nil {
			return fmt.Errorf("write %s: %w", outPath, err)
		}
		return nil
	}

	raw, err := os.ReadFile(inPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", inPath, err)
	}
	if typeName == "" {
		base := strings.TrimSuffix(filepath.Base(inPath), filepath.Ext(inPath))
		typeName = exportIdent(base)
	}

	code, err := Generate(string(raw), pkgName, typeName)
	if err != nil {
		return fmt.Errorf("generate %s: %w", inPath, err)
	}
	if outPath == "" {
		base := strings.TrimSuffix(inPath, filepath.Ext(inPath))
		outPath = base + "_stk_gen.go"
	}
	if err := os.WriteFile(outPath, code, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", outPath, err)
	}
	return nil
}

// GenerateProject validates all **/*.stk files, includes, and shared styles in
// dir and emits gofmt-formatted Go source containing typed Screen constants,
// Action constants, and merged State/Actions/Slots structs.
func GenerateProject(dir, pkgName, typeName string) ([]byte, error) {
	proj, err := stk.LoadDir(dir)
	if err != nil {
		return nil, err
	}
	schema := proj.Schema()
	typeName = exportIdent(typeName)
	if typeName == "" {
		typeName = "Project"
	}
	if pkgName == "" {
		pkgName = "main"
	}

	var extra bytes.Buffer
	if len(schema.Screens) > 0 {
		fmt.Fprintf(&extra, "// Typed screen name constants for %s.\nconst (\n", typeName)
		for _, sc := range schema.Screens {
			fmt.Fprintf(&extra, "\t%sScreen%s = %q\n", typeName, exportIdent(sc), sc)
		}
		fmt.Fprintf(&extra, ")\n\n")
	}
	if len(schema.Actions) > 0 {
		fmt.Fprintf(&extra, "// Typed action name constants for %s.\nconst (\n", typeName)
		for _, a := range schema.Actions {
			fmt.Fprintf(&extra, "\t%sAction%s = %q\n", typeName, exportIdent(a), a)
		}
		fmt.Fprintf(&extra, ")\n\n")
	}

	return renderGeneratedSource(pkgName, typeName, extra.String(), stk.ViewSchema{
		Defaults: schema.Defaults,
		Actions:  schema.Actions,
		Bindings: schema.Bindings,
		Slots:    schema.Slots,
	})
}

// Generate validates src as a .stk document and returns gofmt-formatted Go
// source containing typed State, Actions, and Slots structs for typeName.
func Generate(src, pkgName, typeName string) ([]byte, error) {
	v, err := stk.Parse(src)
	if err != nil {
		return nil, err
	}
	if v.NodeCount() <= 1 {
		return nil, fmt.Errorf("stk document has no UI nodes")
	}
	schema := v.Schema()
	typeName = exportIdent(typeName)
	if typeName == "" {
		typeName = "View"
	}
	return renderGeneratedSource(pkgName, typeName, "", schema)
}

func renderGeneratedSource(pkgName, typeName, constBlock string, schema stk.ViewSchema) ([]byte, error) {
	// Merge default data keys and referenced bindings into a deterministic field list.
	fieldKeys := make(map[string]any, len(schema.Defaults)+len(schema.Bindings))
	for k, val := range schema.Defaults {
		fieldKeys[k] = val
	}
	for _, k := range schema.Bindings {
		if _, exists := fieldKeys[k]; !exists {
			fieldKeys[k] = nil
		}
	}
	sortedFields := make([]string, 0, len(fieldKeys))
	for k := range fieldKeys {
		sortedFields = append(sortedFields, k)
	}
	sort.Strings(sortedFields)

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "// Code generated by stk-gen; DO NOT EDIT.\n\n")
	fmt.Fprintf(&buf, "package %s\n\n", pkgName)
	fmt.Fprintf(&buf, "import (\n\t\"github.com/NullPunktsystems/santokki/layout\"\n\t\"github.com/NullPunktsystems/santokki/stk\"\n)\n\n")
	if constBlock != "" {
		buf.WriteString(constBlock)
	}

	// Typed State struct.
	fmt.Fprintf(&buf, "// %sState is the compile-time typed state for the %s .stk view.\n", typeName, typeName)
	fmt.Fprintf(&buf, "type %sState struct {\n", typeName)
	for _, k := range sortedFields {
		fmt.Fprintf(&buf, "\t%s %s\n", exportIdent(k), goTypeFor(fieldKeys[k]))
	}
	fmt.Fprintf(&buf, "}\n\n")

	// DefaultState constructor.
	fmt.Fprintf(&buf, "// Default%sState returns a %sState populated from `--- data` defaults.\n", typeName, typeName)
	fmt.Fprintf(&buf, "func Default%sState() %sState {\n\treturn %sState{\n", typeName, typeName, typeName)
	for _, k := range sortedFields {
		if val, ok := schema.Defaults[k]; ok && val != nil {
			fmt.Fprintf(&buf, "\t\t%s: %#v,\n", exportIdent(k), val)
		}
	}
	fmt.Fprintf(&buf, "\t}\n}\n\n")

	// ToState method.
	fmt.Fprintf(&buf, "// ToState converts %sState into a runtime stk.State map.\n", typeName)
	fmt.Fprintf(&buf, "func (s %sState) ToState() stk.State {\n\treturn stk.State{\n", typeName)
	for _, k := range sortedFields {
		fmt.Fprintf(&buf, "\t\t%q: s.%s,\n", k, exportIdent(k))
	}
	fmt.Fprintf(&buf, "\t}\n}\n\n")

	// Typed Actions struct.
	fmt.Fprintf(&buf, "// %sActions binds typed callbacks for all on:click/on:change/on:select handlers.\n", typeName)
	fmt.Fprintf(&buf, "type %sActions struct {\n", typeName)
	for _, a := range schema.Actions {
		fmt.Fprintf(&buf, "\t%s func(stk.Event)\n", exportIdent(a))
	}
	fmt.Fprintf(&buf, "}\n\n")

	fmt.Fprintf(&buf, "// ToActions converts %sActions into a runtime stk.Actions map.\n", typeName)
	fmt.Fprintf(&buf, "func (a %sActions) ToActions() stk.Actions {\n\tout := make(stk.Actions, %d)\n", typeName, len(schema.Actions))
	for _, a := range schema.Actions {
		fName := exportIdent(a)
		fmt.Fprintf(&buf, "\tif a.%s != nil {\n\t\tout[%q] = a.%s\n\t}\n", fName, a, fName)
	}
	fmt.Fprintf(&buf, "\treturn out\n}\n\n")

	// Typed Slots struct.
	fmt.Fprintf(&buf, "// %sSlots binds typed widget slots for all <slot name=...> placeholders.\n", typeName)
	fmt.Fprintf(&buf, "type %sSlots struct {\n", typeName)
	for _, sl := range schema.Slots {
		fmt.Fprintf(&buf, "\t%s layout.Widget\n", exportIdent(sl))
	}
	fmt.Fprintf(&buf, "}\n\n")

	fmt.Fprintf(&buf, "// ToSlots converts %sSlots into a runtime stk.Slots map.\n", typeName)
	fmt.Fprintf(&buf, "func (s %sSlots) ToSlots() stk.Slots {\n\tout := make(stk.Slots, %d)\n", typeName, len(schema.Slots))
	for _, sl := range schema.Slots {
		fName := exportIdent(sl)
		fmt.Fprintf(&buf, "\tif s.%s != nil {\n\t\tout[%q] = s.%s\n\t}\n", fName, sl, fName)
	}
	fmt.Fprintf(&buf, "\treturn out\n}\n")

	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("gofmt generated code: %w\n%s", err, buf.String())
	}
	return formatted, nil
}

func goTypeFor(v any) string {
	switch v.(type) {
	case bool:
		return "bool"
	case int:
		return "int"
	case int64:
		return "int64"
	case float32:
		return "float32"
	case float64:
		return "float64"
	case string:
		return "string"
	case []string:
		return "[]string"
	default:
		return "any"
	}
}

func exportIdent(raw string) string {
	var b strings.Builder
	capNext := true
	for _, r := range raw {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			capNext = true
			continue
		}
		if b.Len() == 0 && unicode.IsDigit(r) {
			b.WriteByte('F')
		}
		if capNext {
			b.WriteRune(unicode.ToUpper(r))
			capNext = false
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
