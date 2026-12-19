// SPDX-License-Identifier: Apache-2.0

// Package stk implements Santokki's zero-JSON, zero-alloc declarative segmented
// UI language (.stk) and runtime engine.
package stk

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"unsafe"

	"github.com/NullPunktsystems/santokki/layout"
)

// State holds reactive key-value data for a View.
// Create directly as stk.State{"title": "Flight Inspector", "fuel": 100}
// or populate from a Go struct via BindStruct.
type State map[string]any

// Set assigns key to val, initializing the map if needed.
func (s State) Set(key string, val any) {
	if s != nil {
		s[key] = val
	}
}

// String returns the string value for key, or "" if absent.
func (s State) String(key string) string {
	v, ok := s[key]
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(x)
	}
}

// Float returns the float32 value for key, or 0 if absent or non-numeric.
func (s State) Float(key string) float32 {
	v, ok := s[key]
	if !ok || v == nil {
		return 0
	}
	switch x := v.(type) {
	case float32:
		return x
	case float64:
		return float32(x)
	case int:
		return float32(x)
	case int64:
		return float32(x)
	case int32:
		return float32(x)
	case uint:
		return float32(x)
	case uint64:
		return float32(x)
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(x), 32)
		return float32(f)
	default:
		return 0
	}
}

// Int returns the int value for key, or 0 if absent or non-numeric.
func (s State) Int(key string) int {
	v, ok := s[key]
	if !ok || v == nil {
		return 0
	}
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case int32:
		return int(x)
	case float32:
		return int(math.Round(float64(x)))
	case float64:
		return int(math.Round(x))
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	default:
		return 0
	}
}

// Bool returns the boolean truthiness of key.
func (s State) Bool(key string) bool {
	v, ok := s[key]
	if !ok || v == nil {
		return false
	}
	switch x := v.(type) {
	case bool:
		return x
	case int:
		return x != 0
	case int64:
		return x != 0
	case float32:
		return x != 0
	case float64:
		return x != 0
	case string:
		return x != "" && x != "false" && x != "0"
	case []string:
		return len(x) > 0
	case []any:
		return len(x) > 0
	default:
		return true
	}
}

// Event describes a user interaction emitted by a .stk widget.
type Event struct {
	// Action is the handler name from on:click="..." or on:change="...".
	Action string
	// Bind is the bound state key, if any.
	Bind string
	// Value holds the updated value for on:change events (string, float32, bool, int).
	Value any
	// Index holds the selected tab or list item index, if applicable.
	Index int
}

// Actions maps handler names declared in .stk (on:click, on:change) to Go callbacks.
type Actions map[string]func(Event)

// Slots maps <slot name="..."/> placeholders to custom Go layout.Widgets
// (e.g., 3D Vulkan/DMABUF viewports, custom charts, or native canvases).
type Slots map[string]layout.Widget

// StructBinding binds a Go struct pointer to a State map so fields can be
// edited declaratively in .stk and synced back to the struct.
type StructBinding struct {
	ptr    any
	rv     reflect.Value
	fields []structFieldBinding
	State  State
}

type structFieldBinding struct {
	key   string
	index []int
	kind  reflect.Kind
}

// BindStruct creates a StructBinding from a non-nil pointer to a Go struct.
// Exported fields are exposed by their `stk:"name"` tag, or lowerCamelCase
// field name when no tag is present.
func BindStruct(ptr any) (*StructBinding, error) {
	if ptr == nil {
		return nil, fmt.Errorf("stk: BindStruct requires a non-nil struct pointer")
	}
	rv := reflect.ValueOf(ptr)
	if rv.Kind() != reflect.Pointer || rv.IsNil() || rv.Elem().Kind() != reflect.Struct {
		return nil, fmt.Errorf("stk: BindStruct requires a non-nil pointer to struct, got %T", ptr)
	}
	elem := rv.Elem()
	rt := elem.Type()
	b := &StructBinding{
		ptr:   ptr,
		rv:    elem,
		State: make(State, rt.NumField()),
	}
	for i := range rt.NumField() {
		sf := rt.Field(i)
		if !sf.IsExported() {
			continue
		}
		key := sf.Tag.Get("stk")
		if key == "-" {
			continue
		}
		if key == "" {
			key = lowerFirst(sf.Name)
		}
		b.fields = append(b.fields, structFieldBinding{
			key:   key,
			index: sf.Index,
			kind:  sf.Type.Kind(),
		})
	}
	b.Pull()
	return b, nil
}

// Pull copies current Go struct field values into b.State.
func (b *StructBinding) Pull() {
	if b == nil {
		return
	}
	for _, f := range b.fields {
		fv := b.rv.FieldByIndex(f.index)
		b.State[f.key] = fv.Interface()
	}
}

// Push writes modified values from b.State back into the bound Go struct.
func (b *StructBinding) Push() {
	if b == nil {
		return
	}
	for _, f := range b.fields {
		v, ok := b.State[f.key]
		if !ok || v == nil {
			continue
		}
		fv := b.rv.FieldByIndex(f.index)
		if !fv.CanSet() {
			continue
		}
		switch f.kind {
		case reflect.String:
			fv.SetString(b.State.String(f.key))
		case reflect.Bool:
			fv.SetBool(b.State.Bool(f.key))
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			fv.SetInt(int64(b.State.Int(f.key)))
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			n := b.State.Int(f.key)
			if n < 0 {
				n = 0
			}
			fv.SetUint(uint64(n))
		case reflect.Float32, reflect.Float64:
			fv.SetFloat(float64(b.State.Float(f.key)))
		}
	}
}

func lowerFirst(s string) string {
	if s == "" {
		return ""
	}
	c := s[0]
	if c >= 'A' && c <= 'Z' {
		return string(c+('a'-'A')) + s[1:]
	}
	return s
}

// appendAny formats v into dst with 0 heap allocations for common scalar types.
func appendAny(dst []byte, v any) []byte {
	if v == nil {
		return dst
	}
	switch x := v.(type) {
	case string:
		return append(dst, x...)
	case int:
		return strconv.AppendInt(dst, int64(x), 10)
	case int64:
		return strconv.AppendInt(dst, x, 10)
	case int32:
		return strconv.AppendInt(dst, int64(x), 10)
	case uint:
		return strconv.AppendUint(dst, uint64(x), 10)
	case uint64:
		return strconv.AppendUint(dst, x, 10)
	case float32:
		if float32(int(x)) == x {
			return strconv.AppendInt(dst, int64(int(x)), 10)
		}
		return strconv.AppendFloat(dst, float64(x), 'f', 1, 32)
	case float64:
		if float64(int64(x)) == x {
			return strconv.AppendInt(dst, int64(x), 10)
		}
		return strconv.AppendFloat(dst, x, 'f', 1, 64)
	case bool:
		return strconv.AppendBool(dst, x)
	default:
		return fmt.Append(dst, x)
	}
}

// bytesToStringZeroCopy creates a temporary string header over b.
// The caller MUST NOT retain the returned string past the next mutation of b.
func bytesToStringZeroCopy(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	return unsafe.String(unsafe.SliceData(b), len(b))
}
