// Package out renders any slice of structs (or strings) as table, json, ndjson or csv.
package out

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"text/tabwriter"
	"time"
)

func DefaultFormat(f *os.File) string {
	if st, err := f.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
		return "table"
	}
	return "ndjson"
}

// Write renders rows (a slice) in the named format.
func Write(w io.Writer, format string, rows any) error {
	v := reflect.ValueOf(rows)
	if v.Kind() != reflect.Slice {
		return fmt.Errorf("out: want slice, got %T", rows)
	}
	switch format {
	case "json":
		if v.IsNil() || v.Len() == 0 {
			_, err := io.WriteString(w, "[]\n")
			return err
		}
		b, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "%s\n", b)
		return err
	case "ndjson":
		enc := json.NewEncoder(w)
		for i := 0; i < v.Len(); i++ {
			if err := enc.Encode(v.Index(i).Interface()); err != nil {
				return err
			}
		}
		return nil
	case "csv", "table":
		head, body := columns(v)
		if format == "csv" {
			cw := csv.NewWriter(w)
			cw.Write(head)
			cw.WriteAll(body)
			cw.Flush()
			return cw.Error()
		}
		tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, strings.ToUpper(strings.Join(head, "\t")))
		for _, r := range body {
			fmt.Fprintln(tw, strings.Join(r, "\t"))
		}
		return tw.Flush()
	}
	return fmt.Errorf("unknown format %q (want table|json|ndjson|csv)", format)
}

// columns uses json tag names/order of the element struct; non-structs get one "value" column.
func columns(v reflect.Value) ([]string, [][]string) {
	et := v.Type().Elem()
	for et.Kind() == reflect.Ptr {
		et = et.Elem()
	}
	if et.Kind() != reflect.Struct {
		var body [][]string
		for i := 0; i < v.Len(); i++ {
			body = append(body, []string{cell(v.Index(i))})
		}
		return []string{"value"}, body
	}
	var head []string
	var idx []int
	for i := 0; i < et.NumField(); i++ {
		name := strings.Split(et.Field(i).Tag.Get("json"), ",")[0]
		if name == "-" || !et.Field(i).IsExported() {
			continue
		}
		if name == "" {
			name = strings.ToLower(et.Field(i).Name)
		}
		head, idx = append(head, name), append(idx, i)
	}
	var body [][]string
	for i := 0; i < v.Len(); i++ {
		e := v.Index(i)
		for e.Kind() == reflect.Ptr {
			e = e.Elem()
		}
		row := make([]string, len(idx))
		for j, fi := range idx {
			row[j] = cell(e.Field(fi))
		}
		body = append(body, row)
	}
	return head, body
}

func cell(v reflect.Value) string {
	switch x := v.Interface().(type) {
	case time.Time:
		if x.IsZero() {
			return ""
		}
		return x.UTC().Format(time.RFC3339)
	}
	switch v.Kind() {
	case reflect.Ptr, reflect.Interface:
		if v.IsNil() {
			return ""
		}
		return cell(v.Elem())
	case reflect.Slice:
		parts := make([]string, v.Len())
		for i := range parts {
			parts[i] = cell(v.Index(i))
		}
		return strings.Join(parts, " ")
	case reflect.Struct, reflect.Map:
		b, _ := json.Marshal(v.Interface())
		return string(b)
	}
	return fmt.Sprint(v.Interface())
}
