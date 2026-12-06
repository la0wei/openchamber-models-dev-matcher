// Package jsonvalue provides a small ordered-JSON value model.
//
// opencode.json must round-trip losslessly: unknown fields, provider
// settings, headers/body and key order all have to survive a load
// followed by a save. encoding/json into a plain map loses key order,
// so objects here keep an explicit insertion order — mirroring the
// Dictionary<string,object> behaviour of the original C# tool.
package jsonvalue

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Object is a JSON object with insertion-ordered keys.
// Values are one of: *Object, []any, string, bool, nil, json.Number,
// int64, int, float64.
type Object struct {
	Keys   []string
	Values map[string]any
}

func NewObject() *Object {
	return &Object{Values: make(map[string]any)}
}

func (o *Object) Get(key string) (any, bool) {
	v, ok := o.Values[key]
	return v, ok
}

func (o *Object) Has(key string) bool {
	_, ok := o.Values[key]
	return ok
}

// Set inserts or replaces a key. Replacing keeps the original position,
// matching Dictionary<string,object> assignment in C#.
func (o *Object) Set(key string, value any) {
	if _, ok := o.Values[key]; !ok {
		o.Keys = append(o.Keys, key)
	}
	o.Values[key] = value
}

func (o *Object) Delete(key string) {
	if _, ok := o.Values[key]; !ok {
		return
	}
	delete(o.Values, key)
	for i, k := range o.Keys {
		if k == key {
			o.Keys = append(o.Keys[:i], o.Keys[i+1:]...)
			return
		}
	}
}

// SetOrRemove sets value, or removes the key when value is nil.
func (o *Object) SetOrRemove(key string, value any) {
	if value == nil {
		o.Delete(key)
		return
	}
	o.Set(key, value)
}

// ChildObject returns the child object at key, or nil.
func ChildObject(parent *Object, key string) *Object {
	if parent == nil {
		return nil
	}
	if v, ok := parent.Values[key]; ok {
		if child, ok := v.(*Object); ok {
			return child
		}
	}
	return nil
}

// EnsureObject returns the child object at key, creating it if absent.
// It returns an error if the key exists but is not an object.
func EnsureObject(parent *Object, key string) (*Object, error) {
	if v, ok := parent.Values[key]; ok {
		if child, ok := v.(*Object); ok {
			return child, nil
		}
		return nil, fmt.Errorf("字段 “%s” 应为 JSON 对象。", key)
	}
	child := NewObject()
	parent.Set(key, child)
	return child, nil
}

// StringField mirrors the C# Json.String helper (Convert.ToString).
func StringField(parent *Object, key string) (string, bool) {
	if parent == nil {
		return "", false
	}
	v, ok := parent.Values[key]
	if !ok || v == nil {
		return "", false
	}
	return ToString(v), true
}

func ToString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case bool:
		if t {
			return "True"
		}
		return "False"
	case int64:
		return strconv.FormatInt(t, 10)
	case int:
		return strconv.Itoa(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprintf("%v", v)
	}
}

// BoolField mirrors Json.Boolean with a default value.
func BoolField(parent *Object, key string, defaultValue bool) bool {
	if parent == nil {
		return defaultValue
	}
	v, ok := parent.Values[key]
	if !ok || v == nil {
		return defaultValue
	}
	if b, ok := v.(bool); ok {
		return b
	}
	b, err := strconv.ParseBool(strings.TrimSpace(ToString(v)))
	if err != nil {
		return defaultValue
	}
	return b
}

// IntField mirrors Json.Integer with a default value.
func IntField(parent *Object, key string, defaultValue int64) int64 {
	if parent == nil {
		return defaultValue
	}
	v, ok := parent.Values[key]
	if !ok || v == nil {
		return defaultValue
	}
	switch t := v.(type) {
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return n
		}
		if f, err := t.Float64(); err == nil {
			return int64(f)
		}
	case int64:
		return t
	case int:
		return int64(t)
	case float64:
		return int64(t)
	case string:
		if n, err := strconv.ParseInt(strings.TrimSpace(t), 10, 64); err == nil {
			return n
		}
	}
	return defaultValue
}

// StringList mirrors Json.StringList: a JSON array become []string.
func StringList(value any) []string {
	result := []string{}
	if value == nil {
		return result
	}
	switch t := value.(type) {
	case []any:
		for _, item := range t {
			if item != nil {
				result = append(result, ToString(item))
			}
		}
	case []string:
		result = append(result, t...)
	}
	return result
}

// ParseObject parses UTF-8 JSON whose root must be an object.
// A UTF-8 BOM is stripped, like the C# byte[] overload.
func ParseObject(data []byte) (*Object, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := parseValue(dec)
	if err != nil {
		return nil, err
	}
	obj, ok := v.(*Object)
	if !ok {
		return nil, fmt.Errorf("JSON 根节点必须是对象。")
	}
	// Reject trailing garbage after the root value.
	if _, err := dec.Token(); err == nil {
		return nil, fmt.Errorf("JSON 根节点之后存在多余内容。")
	}
	return obj, nil
}

func parseValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			obj := NewObject()
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, ok := keyTok.(string)
				if !ok {
					return nil, fmt.Errorf("JSON 对象键必须是字符串。")
				}
				val, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				obj.Set(key, val)
			}
			if _, err := dec.Token(); err != nil { // consume '}'
				return nil, err
			}
			return obj, nil
		case '[':
			arr := []any{}
			for dec.More() {
				val, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, val)
			}
			if _, err := dec.Token(); err != nil { // consume ']'
				return nil, err
			}
			return arr, nil
		}
		return nil, fmt.Errorf("意外的 JSON 定界符 %q。", string(t))
	case nil, bool, string, json.Number, float64:
		return tok, nil
	default:
		return tok, nil
	}
}

// Format renders value as 2-space-indented JSON with LF line endings,
// preserving object key order and without HTML-escaping non-ASCII text.
func Format(value any) string {
	var sb strings.Builder
	writeValue(&sb, value, 0)
	return sb.String()
}

func indent(sb *strings.Builder, depth int) {
	for i := 0; i < depth*2; i++ {
		sb.WriteByte(' ')
	}
}

func writeString(sb *strings.Builder, s string) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	sb.WriteString(strings.TrimRight(buf.String(), "\n"))
}

func writeValue(sb *strings.Builder, value any, depth int) {
	switch t := value.(type) {
	case nil:
		sb.WriteString("null")
	case *Object:
		if len(t.Keys) == 0 {
			sb.WriteString("{}")
			return
		}
		sb.WriteString("{\n")
		for i, k := range t.Keys {
			indent(sb, depth+1)
			writeString(sb, k)
			sb.WriteString(": ")
			writeValue(sb, t.Values[k], depth+1)
			if i+1 < len(t.Keys) {
				sb.WriteByte(',')
			}
			sb.WriteByte('\n')
		}
		indent(sb, depth)
		sb.WriteByte('}')
	case []any:
		writeArray(sb, t, depth)
	case []string:
		writeArray(sb, func() []any {
			out := make([]any, len(t))
			for i, s := range t {
				out[i] = s
			}
			return out
		}(), depth)
	case string:
		writeString(sb, t)
	case bool:
		if t {
			sb.WriteString("true")
		} else {
			sb.WriteString("false")
		}
	case json.Number:
		sb.WriteString(t.String())
	case int64:
		sb.WriteString(strconv.FormatInt(t, 10))
	case int:
		sb.WriteString(strconv.Itoa(t))
	case float64:
		sb.WriteString(strconv.FormatFloat(t, 'f', -1, 64))
	default:
		b, _ := json.Marshal(t)
		sb.Write(b)
	}
}

func writeArray(sb *strings.Builder, items []any, depth int) {
	if len(items) == 0 {
		sb.WriteString("[]")
		return
	}
	sb.WriteString("[\n")
	for i, item := range items {
		indent(sb, depth+1)
		writeValue(sb, item, depth+1)
		if i+1 < len(items) {
			sb.WriteByte(',')
		}
		sb.WriteByte('\n')
	}
	indent(sb, depth)
	sb.WriteByte(']')
}
