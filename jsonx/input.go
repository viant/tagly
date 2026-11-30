// Package jsonx compiles opt-in native JSON input conversion metadata.
// Consumers must explicitly own decoding; these tags do not change encoding/json.
package jsonx

import (
	"bytes"
	"encoding"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// InputDomain describes additional admitted input representations. A true String
// or Integer denotes an unrestricted branch, subject to any exact bounds.
// Arrays retain the destination's item schema; Object uses that same record
// schema for objectToSlice. Null is always decoder-owned.
type InputDomain struct {
	Boolean, String, Integer, Number, Array, Object, Null bool
	// Wrapper admits an object whose required, nonnull named member contains
	// the destination array. It is distinct from an objectToSlice record.
	Wrapper               string
	WrapperIgnoresUnknown bool
	IntegerValues         []json.Number
	StringValues          []string
	Minimum, Maximum      *json.Number
}

// Policy is immutable after compilation and safe for concurrent use.
type Policy struct {
	conversion           string
	omitNull             bool
	lastDuplicate        bool
	wrapper              string
	ignoreWrapperUnknown bool
	arrayType            reflect.Type
}

// Compile preserves unknown jsonx options for compatibility with other owners.
// It rejects incompatible known conversions and unsupported destination kinds.
func Compile(tag reflect.StructTag, typ reflect.Type) (*Policy, error) {
	p := &Policy{}
	for _, option := range strings.Split(tag.Get("jsonx"), ",") {
		option = strings.TrimSpace(option)
		if strings.HasPrefix(option, "wrapper=") {
			name := strings.TrimPrefix(option, "wrapper=")
			if name == "" || strings.TrimSpace(name) != name || p.wrapper != "" && p.wrapper != name {
				return nil, fmt.Errorf("invalid or conflicting jsonx wrapper member %q", name)
			}
			p.wrapper = name
			option = "wrapper"
		}
		switch option {
		case "wrapperUnknown=ignore":
			p.ignoreWrapperUnknown = true
		case "duplicate=last":
			p.lastDuplicate = true
		case "null=omit":
			p.omitNull = true
		case "boolToInt", "intToBool", "ynToBool", "numberToString", "commaStringToSlice", "boolIntToYN", "objectToSlice", "wrapper", "numberToInt":
			if p.conversion != "" && p.conversion != option {
				return nil, fmt.Errorf("incompatible jsonx conversions %s and %s", p.conversion, option)
			}
			p.conversion = option
		}
	}
	if p.ignoreWrapperUnknown && p.wrapper == "" {
		return nil, fmt.Errorf("jsonx wrapperUnknown requires a named wrapper")
	}
	if !p.Active() {
		return p, nil
	}
	if typ == nil {
		return nil, fmt.Errorf("jsonx requires destination type")
	}
	if p.conversion == "ynToBool" && typ.Kind() == reflect.Pointer && typ.Elem().Kind() != reflect.Bool {
		return nil, fmt.Errorf("jsonx ynToBool requires bool or *bool, got %v", typ)
	}
	if p.conversion == "numberToInt" && (typ != reflect.TypeOf((*int)(nil)) || p.omitNull) {
		return nil, fmt.Errorf("jsonx numberToInt requires *int and explicit null presence")
	}
	if p.conversion == "wrapper" && p.wrapper == "" {
		return nil, fmt.Errorf("jsonx wrapper requires a declared member name")
	}
	if p.conversion == "objectToSlice" || p.conversion == "wrapper" {
		if p.conversion == "objectToSlice" && (typ.Kind() != reflect.Slice || typ.Elem().Kind() != reflect.Struct) {
			return nil, fmt.Errorf("jsonx objectToSlice requires a direct slice of records, got %v", typ)
		}
		if p.conversion == "wrapper" && (typ.Kind() != reflect.Slice || typ.Elem().Kind() != reflect.Int) {
			return nil, fmt.Errorf("jsonx wrapper requires a direct slice of native integers, got %v", typ)
		}
		p.arrayType = typ
		// The policy admits a record shape; a custom JSON/Text owner could
		// instead represent either the collection or element as a scalar.
		for _, candidate := range []reflect.Type{typ, typ.Elem()} {
			for _, owner := range []reflect.Type{
				reflect.TypeOf((*json.Unmarshaler)(nil)).Elem(),
				reflect.TypeOf((*json.Marshaler)(nil)).Elem(),
				reflect.TypeOf((*encoding.TextUnmarshaler)(nil)).Elem(),
				reflect.TypeOf((*encoding.TextMarshaler)(nil)).Elem(),
			} {
				if candidate.Implements(owner) || reflect.PointerTo(candidate).Implements(owner) {
					return nil, fmt.Errorf("jsonx %s cannot override custom JSON/Text ownership on %v", p.conversion, candidate)
				}
			}
		}
	}
	jsonOwner := reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()
	textOwner := reflect.TypeOf((*encoding.TextUnmarshaler)(nil)).Elem()
	for {
		if typ.Implements(jsonOwner) || typ.Implements(textOwner) {
			return nil, fmt.Errorf("jsonx cannot override custom JSON/Text ownership on %v", typ)
		}
		if typ.Kind() != reflect.Pointer {
			break
		}
		typ = typ.Elem()
	}
	if reflect.PointerTo(typ).Implements(jsonOwner) || reflect.PointerTo(typ).Implements(textOwner) {
		return nil, fmt.Errorf("jsonx cannot override custom JSON/Text ownership on %v", typ)
	}
	valid := true
	switch p.conversion {
	case "boolToInt":
		valid = typ.Kind() == reflect.Int
	case "intToBool", "ynToBool":
		valid = typ.Kind() == reflect.Bool
	case "numberToString", "boolIntToYN":
		valid = typ.Kind() == reflect.String
	case "commaStringToSlice":
		valid = typ.Kind() == reflect.Slice && typ.Elem().Kind() == reflect.String
	}
	if !valid {
		return nil, fmt.Errorf("jsonx %s unsupported destination %v", p.conversion, typ)
	}
	return p, nil
}

// LastDuplicateWins selects the final occurrence of each identical decoded key.
func (p *Policy) LastDuplicateWins() bool { return p != nil && p.lastDuplicate }
func (p *Policy) Active() bool {
	return p != nil && (p.omitNull || p.lastDuplicate || p.conversion != "")
}

// Apply converts one admitted field value, before typed assignment/presence.
// An omitted null never reaches the destination; a conversion-produced null does.
func (p *Policy) Apply(raw []byte) ([]byte, bool, error) {
	return p.apply(raw, false)
}

// ApplyStrict rejects unknown wrapper members even when a tag allows them.
// It lets a transport enforce its existing unknown-field policy before the
// wrapper is reduced to its typed array.
func (p *Policy) ApplyStrict(raw []byte) ([]byte, bool, error) {
	return p.apply(raw, true)
}

func (p *Policy) apply(raw []byte, strict bool) ([]byte, bool, error) {
	if !p.Active() {
		return raw, false, nil
	}
	token := bytes.TrimSpace(raw)
	if bytes.Equal(token, []byte("null")) {
		return raw, p.omitNull, nil
	}
	fail := func() ([]byte, bool, error) {
		return nil, false, fmt.Errorf("invalid JSON input for jsonx %s", p.conversion)
	}
	switch p.conversion {
	case "numberToInt":
		if len(token) == 0 || (token[0] != '-' && (token[0] < '0' || token[0] > '9')) || !json.Valid(token) {
			return fail()
		}
		id, err := numberAsInt64(string(token))
		if err != nil {
			return fail()
		}
		return strconv.AppendInt(nil, int64(id), 10), false, nil
	case "wrapper":
		return p.unwrapArray(raw, strict)
	case "objectToSlice":
		if len(token) == 0 || !json.Valid(token) {
			return fail()
		}
		switch token[0] {
		case '[':
			// Element decoding, visibility and presence remain native decoder
			// responsibilities, including ordinary null record elements.
			return raw, false, nil
		case '{':
			result := make([]byte, 0, len(raw)+2)
			result = append(result, '[')
			result = append(result, raw...)
			return append(result, ']'), false, nil
		default:
			return fail()
		}
	case "boolToInt":
		if bytes.Equal(token, []byte("true")) {
			return []byte("1"), false, nil
		}
		if bytes.Equal(token, []byte("false")) {
			return []byte("0"), false, nil
		}
	case "ynToBool":
		if bytes.Equal(token, []byte("true")) || bytes.Equal(token, []byte("false")) {
			return raw, false, nil
		}
		var letter string
		if json.Unmarshal(token, &letter) == nil {
			switch letter {
			case "Y", "y":
				return []byte("true"), false, nil
			case "N", "n":
				return []byte("false"), false, nil
			}
		}
		return fail()
	case "intToBool":
		if bytes.Equal(token, []byte("true")) || bytes.Equal(token, []byte("false")) {
			return raw, false, nil
		}
		n, err := nativeInteger(token)
		if err != nil || n != 0 && n != 1 {
			return fail()
		}
		return []byte(strconv.FormatBool(n == 1)), false, nil
	case "numberToString":
		var text string
		if json.Unmarshal(token, &text) == nil {
			return raw, false, nil
		}
		if !json.Valid(token) || len(token) == 0 || token[0] != '-' && (token[0] < '0' || token[0] > '9') {
			return fail()
		}
		encoded, _ := json.Marshal(string(token))
		return encoded, false, nil
	case "commaStringToSlice":
		if len(token) > 0 && token[0] == '[' {
			var values []string
			if json.Unmarshal(token, &values) != nil {
				return fail()
			}
			return raw, false, nil
		}
		var text string
		if json.Unmarshal(token, &text) != nil {
			return fail()
		}
		var values []string
		for _, cell := range strings.Split(text, ",") {
			if cell = strings.TrimSpace(cell); cell != "" {
				values = append(values, cell)
			}
		}
		encoded, _ := json.Marshal(values)
		return encoded, false, nil
	case "boolIntToYN":
		value := ""
		switch string(token) {
		case "true":
			value = "Y"
		case "false":
			value = "N"
		default:
			if n, err := nativeInteger(token); err == nil {
				if n == 0 {
					value = "N"
				} else {
					value = "Y"
				}
			} else {
				var text string
				if json.Unmarshal(token, &text) != nil {
					return fail()
				}
				switch strings.ToUpper(text) {
				case "Y", "1":
					value = "Y"
				case "N", "0":
					value = "N"
				case "":
				default:
					return fail()
				}
			}
		}
		encoded, _ := json.Marshal(value)
		return encoded, false, nil
	}
	return raw, false, nil
}

// unwrapArray normalizes the explicit envelope before native decoding and
// presence. Sequential decoding into one destination preserves Go JSON struct
// semantics, including slice reuse and null integer elements in duplicate keys.
func (p *Policy) unwrapArray(raw []byte, strict bool) ([]byte, bool, error) {
	token := bytes.TrimSpace(raw)
	if len(token) == 0 || !json.Valid(token) {
		return nil, false, fmt.Errorf("invalid JSON input for jsonx wrapper=%s", p.wrapper)
	}
	if token[0] == '[' {
		return raw, false, nil
	}
	if token[0] != '{' {
		return nil, false, fmt.Errorf("jsonx wrapper=%s requires an array or object", p.wrapper)
	}
	decoder := json.NewDecoder(bytes.NewReader(token))
	if _, err := decoder.Token(); err != nil {
		return nil, false, err
	}
	selected := reflect.New(p.arrayType)
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, false, err
		}
		matches := strings.EqualFold(key.(string), p.wrapper)
		if !matches && (strict || !p.ignoreWrapperUnknown) {
			return nil, false, &WrapperError{kind: wrapperUnknownMember, member: key.(string)}
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, false, err
		}
		if !matches {
			continue
		}
		// Validate each occurrence, not only the last: an overwritten invalid
		// member must not become accepted. Record/custom decoders are excluded
		// at compilation, so this cannot bypass native record input policies.
		if err := json.Unmarshal(value, selected.Interface()); err != nil {
			return nil, false, err
		}
	}
	if selected.Elem().IsNil() {
		return nil, false, &WrapperError{kind: wrapperRequiredMember, member: p.wrapper, openEnvelope: p.ignoreWrapperUnknown}
	}
	result, err := json.Marshal(selected.Elem().Interface())
	return result, false, err
}
func nativeInteger(token []byte) (int64, error) {
	if !json.Valid(token) || bytes.ContainsAny(token, ".eE") {
		return 0, fmt.Errorf("integer token required")
	}
	return strconv.ParseInt(string(token), 10, strconv.IntSize)
}

// InputDomain returns independent metadata; callers may safely modify it.
// A policy with only null=omit leaves the destination's ordinary domain intact.
func (p *Policy) InputDomain() InputDomain {
	d := InputDomain{Null: true}
	if p == nil {
		return d
	}
	switch p.conversion {
	case "numberToInt":
		d.Number = true
	case "wrapper":
		d.Wrapper = p.wrapper
		d.WrapperIgnoresUnknown = p.ignoreWrapperUnknown
		d.Array = true
	case "objectToSlice":
		d.Object = true
		d.Array = true
	case "boolToInt":
		d.Boolean = true
		d.Integer = true
		d.Minimum, d.Maximum = nativeBounds()
	case "ynToBool":
		d.Boolean = true
		d.StringValues = []string{"Y", "y", "N", "n"}
	case "intToBool":
		d.Boolean = true
		d.IntegerValues = []json.Number{"0", "1"}
	case "numberToString":
		d.String = true
		d.Number = true
	case "commaStringToSlice":
		d.String = true
		d.Array = true
	case "boolIntToYN":
		d.Boolean = true
		d.Integer = true
		d.StringValues = []string{"Y", "y", "N", "n", "0", "1", ""}
		d.Minimum, d.Maximum = nativeBounds()
	}
	return d
}
func nativeBounds() (*json.Number, *json.Number) {
	min, max := json.Number("-2147483648"), json.Number("2147483647")
	if strconv.IntSize == 64 {
		min, max = "-9223372036854775808", "9223372036854775807"
	}
	return &min, &max
}
