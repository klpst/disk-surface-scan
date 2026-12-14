package diskutil

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Value is one property-list node. diskutil -plist emits XML, not the binary
// format, so a small decoder is enough and the tool stays in the standard library.
type Value struct {
	Kind   string
	String string
	Int    int64
	Bool   bool
	Dict   map[string]*Value
	Array  []*Value
}

// Parse decodes a diskutil XML property list.
func Parse(data []byte) (*Value, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil, fmt.Errorf("plist has no root element")
		}
		if err != nil {
			return nil, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if se.Name.Local == "plist" {
			return nextValue(dec)
		}
		// Some fixtures are a bare dict.
		if se.Name.Local == "dict" || se.Name.Local == "array" {
			return parseStart(dec, se)
		}
	}
}

func nextValue(dec *xml.Decoder) (*Value, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			return parseStart(dec, t)
		case xml.EndElement:
			return nil, fmt.Errorf("unexpected </%s>", t.Name.Local)
		case xml.CharData, xml.Comment, xml.ProcInst, xml.Directive:
			continue
		}
	}
}

func parseStart(dec *xml.Decoder, start xml.StartElement) (*Value, error) {
	switch start.Name.Local {
	case "dict":
		m := map[string]*Value{}
		for {
			tok, err := skipToStartOrEnd(dec)
			if err != nil {
				return nil, err
			}
			if end, ok := tok.(xml.EndElement); ok {
				if end.Name.Local != "dict" {
					return nil, fmt.Errorf("dict ended by </%s>", end.Name.Local)
				}
				return &Value{Kind: "dict", Dict: m}, nil
			}
			se := tok.(xml.StartElement)
			if se.Name.Local != "key" {
				return nil, fmt.Errorf("dict expected <key>, found <%s>", se.Name.Local)
			}
			key, err := textUntilEnd(dec)
			if err != nil {
				return nil, err
			}
			val, err := nextValue(dec)
			if err != nil {
				return nil, fmt.Errorf("key %s: %w", key, err)
			}
			m[key] = val
		}
	case "array":
		var arr []*Value
		for {
			tok, err := skipToStartOrEnd(dec)
			if err != nil {
				return nil, err
			}
			if end, ok := tok.(xml.EndElement); ok {
				if end.Name.Local != "array" {
					return nil, fmt.Errorf("array ended by </%s>", end.Name.Local)
				}
				return &Value{Kind: "array", Array: arr}, nil
			}
			val, err := parseStart(dec, tok.(xml.StartElement))
			if err != nil {
				return nil, err
			}
			arr = append(arr, val)
		}
	case "string", "data", "date":
		text, err := textUntilEnd(dec)
		if err != nil {
			return nil, err
		}
		return &Value{Kind: "string", String: text}, nil
	case "integer":
		text, err := textUntilEnd(dec)
		if err != nil {
			return nil, err
		}
		n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("integer %q: %w", text, err)
		}
		return &Value{Kind: "integer", Int: n, String: strings.TrimSpace(text)}, nil
	case "real":
		text, err := textUntilEnd(dec)
		if err != nil {
			return nil, err
		}
		return &Value{Kind: "string", String: strings.TrimSpace(text)}, nil
	case "true", "false":
		if err := dec.Skip(); err != nil {
			return nil, err
		}
		return &Value{Kind: "bool", Bool: start.Name.Local == "true"}, nil
	default:
		if err := dec.Skip(); err != nil {
			return nil, err
		}
		return &Value{Kind: "string"}, nil
	}
}

func skipToStartOrEnd(dec *xml.Decoder) (xml.Token, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch tok.(type) {
		case xml.StartElement, xml.EndElement:
			return tok, nil
		}
	}
}

func textUntilEnd(dec *xml.Decoder) (string, error) {
	var b strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.CharData:
			b.Write([]byte(t))
		case xml.EndElement:
			return b.String(), nil
		case xml.StartElement:
			return "", fmt.Errorf("unexpected <%s> inside text", t.Name.Local)
		}
	}
}

func (v *Value) DictGet(key string) *Value {
	if v == nil || v.Dict == nil {
		return nil
	}
	return v.Dict[key]
}

func (v *Value) DictString(key string) string {
	c := v.DictGet(key)
	if c == nil {
		return ""
	}
	if c.Kind == "string" || c.Kind == "integer" {
		return c.String
	}
	return ""
}

func (v *Value) DictInt(key string) int64 {
	c := v.DictGet(key)
	if c == nil || c.Kind != "integer" {
		return 0
	}
	return c.Int
}

func (v *Value) DictBool(key string) bool {
	c := v.DictGet(key)
	return c != nil && c.Kind == "bool" && c.Bool
}

func (v *Value) HasKey(key string) bool {
	return v.DictGet(key) != nil
}

func (v *Value) StringList(key string) []string {
	c := v.DictGet(key)
	if c == nil || c.Kind != "array" {
		return nil
	}
	out := make([]string, 0, len(c.Array))
	for _, item := range c.Array {
		if item != nil && item.Kind == "string" && item.String != "" {
			out = append(out, item.String)
		}
	}
	return out
}
