// Package response holds the typed result of one dbx statement. It performs no I/O.
package response

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// Response is the result of one SQL statement. Rows holds result rows keyed by
// column name; RowsAffected and LastInsertId are set for exec statements.
type Response struct {
	Columns      []string
	Rows         []map[string]any
	RowsAffected int64
	LastInsertId int64
	Duration     time.Duration
	Error        error
}

// New builds a Response from collected rows or exec results.
func New(columns []string, rows []map[string]any, affected, lastID int64, duration time.Duration) *Response {
	return &Response{
		Columns:      columns,
		Rows:         rows,
		RowsAffected: affected,
		LastInsertId: lastID,
		Duration:     duration,
	}
}

// Count returns the number of result rows, or RowsAffected for an exec result.
func (r *Response) Count() int64 {
	if len(r.Rows) > 0 || len(r.Columns) > 0 {
		return int64(len(r.Rows))
	}
	return r.RowsAffected
}

// Row returns the row at index.
func (r *Response) Row(index int) (map[string]any, error) {
	if index < 0 || index >= len(r.Rows) {
		return nil, fmt.Errorf("response: row %d out of range (%d rows)", index, len(r.Rows))
	}
	return r.Rows[index], nil
}

// Value returns one column from the first row.
func (r *Response) Value(column string) (any, error) {
	row, err := r.Row(0)
	if err != nil {
		return nil, err
	}
	v, ok := columnValue(row, column)
	if !ok {
		return nil, fmt.Errorf("response: column %q not found", column)
	}
	return v, nil
}

// String returns one column from the first row as a string.
func (r *Response) String(column string) (string, error) {
	v, err := r.Value(column)
	if err != nil {
		return "", err
	}
	switch x := v.(type) {
	case string:
		return x, nil
	case []byte:
		return string(x), nil
	case nil:
		return "", fmt.Errorf("response: column %q is null", column)
	default:
		return fmt.Sprintf("%v", x), nil
	}
}

// Int returns one numeric column from the first row as an int64.
func (r *Response) Int(column string) (int64, error) {
	v, err := r.Value(column)
	if err != nil {
		return 0, err
	}
	n, ok := toInt64(v)
	if !ok {
		return 0, fmt.Errorf("response: column %q: cannot convert %T to int64", column, v)
	}
	return n, nil
}

// Bool returns one column from the first row as a bool.
func (r *Response) Bool(column string) (bool, error) {
	v, err := r.Value(column)
	if err != nil {
		return false, err
	}
	switch x := v.(type) {
	case bool:
		return x, nil
	case int64:
		return x != 0, nil
	case float64:
		return x != 0, nil
	case string:
		return strconv.ParseBool(x)
	case []byte:
		return strconv.ParseBool(string(x))
	default:
		return false, fmt.Errorf("response: column %q: cannot convert %T to bool", column, v)
	}
}

// Decode scans the first row into v, a pointer to a struct or map[string]any.
// Struct fields match columns by their db tag or by name (ignoring case and
// underscores).
func (r *Response) Decode(v any) error {
	row, err := r.Row(0)
	if err != nil {
		return err
	}
	return decodeRow(row, v)
}

// DecodeAll scans every row into v, a pointer to a slice of structs or maps.
func (r *Response) DecodeAll(v any) error {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Ptr || rv.IsNil() || rv.Elem().Kind() != reflect.Slice {
		return fmt.Errorf("response: decode all requires a pointer to a slice")
	}
	slice := rv.Elem()
	slice.Set(reflect.MakeSlice(slice.Type(), len(r.Rows), len(r.Rows)))
	for i, row := range r.Rows {
		if err := assignRow(row, slice.Index(i)); err != nil {
			return fmt.Errorf("response: row %d: %w", i, err)
		}
	}
	return nil
}

func columnValue(row map[string]any, column string) (any, bool) {
	if v, ok := row[column]; ok {
		return v, true
	}
	for key, v := range row {
		if strings.EqualFold(stripUnderscores(key), stripUnderscores(column)) {
			return v, true
		}
	}
	return nil, false
}

func stripUnderscores(s string) string { return strings.ReplaceAll(s, "_", "") }

func toInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case int:
		return int64(x), true
	case int8:
		return int64(x), true
	case int16:
		return int64(x), true
	case int32:
		return int64(x), true
	case int64:
		return x, true
	case uint:
		return int64(x), true
	case uint8:
		return int64(x), true
	case uint16:
		return int64(x), true
	case uint32:
		return int64(x), true
	case uint64:
		return int64(x), true
	case float32:
		return int64(x), true
	case float64:
		return int64(x), true
	case string:
		n, err := strconv.ParseInt(x, 10, 64)
		return n, err == nil
	case []byte:
		n, err := strconv.ParseInt(string(x), 10, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

func decodeRow(row map[string]any, v any) error {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Ptr || rv.IsNil() {
		return fmt.Errorf("response: decode requires a non-nil pointer")
	}
	return assignRow(row, rv.Elem())
}

func assignRow(row map[string]any, dst reflect.Value) error {
	if dst.Kind() == reflect.Ptr {
		if dst.IsNil() {
			dst.Set(reflect.New(dst.Type().Elem()))
		}
		dst = dst.Elem()
	}
	switch dst.Kind() {
	case reflect.Map:
		if dst.Type().Key().Kind() != reflect.String {
			return fmt.Errorf("cannot decode into map with %s keys", dst.Type().Key())
		}
		if dst.IsNil() {
			dst.Set(reflect.MakeMap(dst.Type()))
		}
		for key, val := range row {
			elem := reflect.New(dst.Type().Elem()).Elem()
			if err := assignValue(val, elem); err != nil {
				return fmt.Errorf("column %q: %w", key, err)
			}
			dst.SetMapIndex(reflect.ValueOf(key).Convert(dst.Type().Key()), elem)
		}
		return nil
	case reflect.Struct:
		for i := 0; i < dst.NumField(); i++ {
			field := dst.Type().Field(i)
			if field.PkgPath != "" {
				continue
			}
			col := field.Tag.Get("db")
			if col != "" {
				col = strings.Split(col, ",")[0]
			} else {
				col = field.Name
			}
			val, ok := columnValue(row, col)
			if !ok {
				continue
			}
			if err := assignValue(val, dst.Field(i)); err != nil {
				return fmt.Errorf("column %q: %w", col, err)
			}
		}
		return nil
	default:
		return fmt.Errorf("cannot decode into %s", dst.Type())
	}
}

func assignValue(src any, dst reflect.Value) error {
	if src == nil {
		switch dst.Kind() {
		case reflect.Ptr, reflect.Interface, reflect.Map, reflect.Slice:
			dst.Set(reflect.Zero(dst.Type()))
			return nil
		default:
			return fmt.Errorf("cannot assign null to %s", dst.Type())
		}
	}
	if dst.Kind() == reflect.Ptr {
		elem := reflect.New(dst.Type().Elem())
		if err := assignValue(src, elem.Elem()); err != nil {
			return err
		}
		dst.Set(elem)
		return nil
	}
	if dst.Kind() == reflect.Interface {
		if dst.NumMethod() == 0 || reflect.TypeOf(src).AssignableTo(dst.Type()) {
			dst.Set(reflect.ValueOf(src))
			return nil
		}
		return fmt.Errorf("cannot assign %T to %s", src, dst.Type())
	}
	sv := reflect.ValueOf(src)
	if sv.Type().AssignableTo(dst.Type()) {
		dst.Set(sv)
		return nil
	}
	if b, ok := src.([]byte); ok {
		switch dst.Kind() {
		case reflect.String:
			dst.SetString(string(b))
			return nil
		case reflect.Slice:
			if dst.Type().Elem().Kind() == reflect.Uint8 {
				out := append([]byte(nil), b...)
				dst.SetBytes(out)
				return nil
			}
		}
		src = string(b)
	}
	switch dst.Kind() {
	case reflect.String:
		dst.SetString(fmt.Sprint(src))
		return nil
	case reflect.Bool:
		b, err := toBool(src)
		if err != nil {
			return err
		}
		dst.SetBool(b)
		return nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, ok := toInt64(src)
		if !ok {
			return fmt.Errorf("cannot convert %T to %s", src, dst.Type())
		}
		if dst.OverflowInt(n) {
			return fmt.Errorf("value %d overflows %s", n, dst.Type())
		}
		dst.SetInt(n)
		return nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, ok := toInt64(src)
		if !ok || n < 0 {
			return fmt.Errorf("cannot convert %T to %s", src, dst.Type())
		}
		if dst.OverflowUint(uint64(n)) {
			return fmt.Errorf("value %d overflows %s", n, dst.Type())
		}
		dst.SetUint(uint64(n))
		return nil
	case reflect.Float32, reflect.Float64:
		var f float64
		switch x := src.(type) {
		case float64:
			f = x
		case float32:
			f = float64(x)
		default:
			n, ok := toInt64(src)
			if !ok {
				return fmt.Errorf("cannot convert %T to %s", src, dst.Type())
			}
			f = float64(n)
		}
		if dst.OverflowFloat(f) {
			return fmt.Errorf("value %v overflows %s", f, dst.Type())
		}
		dst.SetFloat(f)
		return nil
	default:
		return fmt.Errorf("cannot convert %T to %s", src, dst.Type())
	}
}

func toBool(v any) (bool, error) {
	switch x := v.(type) {
	case bool:
		return x, nil
	case string:
		return strconv.ParseBool(x)
	default:
		n, ok := toInt64(v)
		if !ok {
			return false, fmt.Errorf("cannot convert %T to bool", v)
		}
		return n != 0, nil
	}
}
