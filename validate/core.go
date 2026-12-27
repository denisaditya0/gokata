package validate

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/denisaditya0/gokata/checks"
	"github.com/onsi/gomega"
)

// Equal asserts data equals want. It works on any kind's result value.
func Equal(data, want any) {
	checks.Assert(
		checks.Assertion("equal", "", want, data, fmt.Sprintf("is %v", want)),
		func() {
			gomega.Expect(data).To(gomega.Equal(want), fmt.Sprintf("Expected %v, got %v", want, data))
		},
	)
}

// Exists asserts data is not nil.
func Exists(data any) {
	checks.Assert(
		checks.Assertion("exists", "", nil, data, "exists"),
		func() {
			gomega.Expect(data).NotTo(gomega.BeNil(), "Expected a non-nil value")
		},
	)
}

// NotEmpty asserts data is not nil and, for strings or collections, has length.
func NotEmpty(data any) {
	checks.Assert(
		checks.Assertion("not-empty", "", nil, data, "is not empty"),
		func() {
			gomega.Expect(data).NotTo(gomega.BeNil(), "Expected a non-empty value")
			gomega.Expect(nonEmpty(data)).To(gomega.BeTrue(), "Expected a non-empty value")
		},
	)
}

// GreaterThan asserts numeric data exceeds bound.
func GreaterThan(data any, bound float64) {
	checks.Assert(
		checks.Assertion("gt", "", bound, data, fmt.Sprintf("> %v", bound)),
		func() {
			num, numeric := toFloat(data)
			gomega.Expect(numeric).To(gomega.BeTrue(), "Expected a numeric value")
			gomega.Expect(num).To(gomega.BeNumerically(">", bound), fmt.Sprintf("Expected > %v", bound))
		},
	)
}

// Len asserts the length of a string, slice, array or map equals want.
func Len(data any, want int) {
	length, ok := lengthOf(data)
	var actual any
	if ok {
		actual = length
	}
	checks.Assert(
		checks.Assertion("length", "", want, actual, fmt.Sprintf("length is %d", want)),
		func() {
			gomega.Expect(ok).To(gomega.BeTrue(), "Expected a string, array or map")
			gomega.Expect(length).To(gomega.Equal(want), fmt.Sprintf("Expected length %d", want))
		},
	)
}

// Field asserts field of a map or struct equals want, with no query language.
func Field(data any, name string, want any) {
	got, ok := lookupField(data, name)
	checks.Assert(
		checks.Assertion("field", name, want, got, fmt.Sprintf("field '%s' is %v", name, want)),
		func() {
			gomega.Expect(ok).To(gomega.BeTrue(), fmt.Sprintf("missing field %q", name))
			gomega.Expect(got).To(gomega.Equal(want), fmt.Sprintf("field %q", name))
		},
	)
}

// FieldExists asserts a map or struct has field.
func FieldExists(data any, name string) {
	got, ok := lookupField(data, name)
	checks.Assert(
		checks.Assertion("field", name, nil, got, fmt.Sprintf("has field '%s'", name)),
		func() {
			gomega.Expect(ok).To(gomega.BeTrue(), fmt.Sprintf("missing field %q", name))
		},
	)
}

// Matches asserts data contains every field in want. Maps and structs are
// matched recursively by key; extra fields in data are allowed. Slices must
// have the same length and matching elements.
func Matches(data, want any) {
	checks.Assert(
		checks.Assertion("matches", "", want, data, "matches expected value"),
		func() {
			gomega.Expect(matchValue(data, want)).To(gomega.Succeed(), "value does not match expected result")
		},
	)
}

func lookupField(data any, name string) (any, bool) {
	if data == nil {
		return nil, false
	}
	rv := reflect.ValueOf(data)
	for rv.Kind() == reflect.Ptr || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, false
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return nil, false
		}
		for _, key := range rv.MapKeys() {
			k := key.String()
			if k == name || equalFieldName(k, name) {
				return rv.MapIndex(key).Interface(), true
			}
		}
	case reflect.Struct:
		for i := 0; i < rv.NumField(); i++ {
			field := rv.Type().Field(i)
			if field.PkgPath != "" {
				continue
			}
			col := fieldName(field)
			if col == name || equalFieldName(col, name) {
				return rv.Field(i).Interface(), true
			}
		}
	}
	return nil, false
}

func fieldName(field reflect.StructField) string {
	for _, tag := range []string{"json", "db"} {
		if value := field.Tag.Get(tag); value != "" {
			return strings.Split(value, ",")[0]
		}
	}
	return field.Name
}

func equalFieldName(a, b string) bool {
	return strings.EqualFold(strings.ReplaceAll(a, "_", ""), strings.ReplaceAll(b, "_", ""))
}

func structToMap(rv reflect.Value) map[string]any {
	out := make(map[string]any)
	for i := 0; i < rv.NumField(); i++ {
		field := rv.Type().Field(i)
		if field.PkgPath != "" {
			continue
		}
		out[fieldName(field)] = rv.Field(i).Interface()
	}
	return out
}

func matchValue(actual, expected any) error {
	if expected == nil {
		if actual != nil {
			return fmt.Errorf("expected nil, got %v", actual)
		}
		return nil
	}
	ev := reflect.ValueOf(expected)
	for ev.Kind() == reflect.Ptr || ev.Kind() == reflect.Interface {
		if ev.IsNil() {
			return fmt.Errorf("expected nil, got %v", actual)
		}
		ev = ev.Elem()
	}
	switch ev.Kind() {
	case reflect.Map, reflect.Struct:
		var want map[string]any
		if ev.Kind() == reflect.Map {
			if ev.Type().Key().Kind() != reflect.String {
				return fmt.Errorf("expected map has non-string keys")
			}
			want = make(map[string]any, ev.Len())
			for _, key := range ev.MapKeys() {
				want[key.String()] = ev.MapIndex(key).Interface()
			}
		} else {
			want = structToMap(ev)
		}
		for key, val := range want {
			got, ok := lookupField(actual, key)
			if !ok {
				return fmt.Errorf("missing field %q", key)
			}
			if err := matchValue(got, val); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
		}
		return nil
	case reflect.Slice, reflect.Array:
		av := reflect.ValueOf(actual)
		for av.Kind() == reflect.Ptr || av.Kind() == reflect.Interface {
			if av.IsNil() {
				return fmt.Errorf("expected %d elements, got nil", ev.Len())
			}
			av = av.Elem()
		}
		if av.Kind() != reflect.Slice && av.Kind() != reflect.Array {
			return fmt.Errorf("expected a slice or array, got %T", actual)
		}
		if av.Len() != ev.Len() {
			return fmt.Errorf("expected %d elements, got %d", ev.Len(), av.Len())
		}
		for i := 0; i < ev.Len(); i++ {
			if err := matchValue(av.Index(i).Interface(), ev.Index(i).Interface()); err != nil {
				return fmt.Errorf("element %d: %w", i, err)
			}
		}
		return nil
	default:
		if reflect.DeepEqual(actual, expected) {
			return nil
		}
		return fmt.Errorf("expected %v, got %v", expected, actual)
	}
}
