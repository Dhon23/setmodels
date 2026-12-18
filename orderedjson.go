package main

import (
	"bytes"
	"encoding/json"
	"fmt"
)

func orderedRewrite(data []byte, replacements map[string]json.RawMessage) (out []byte, rewriteErr error) {
	defer func() {
		if rewriteErr == nil {
			out = bytes.ReplaceAll(out, []byte(" : "), []byte(": "))
		}
	}()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("ordered rewrite: %w", err)
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		return nil, fmt.Errorf("expected JSON object")
	}

	var buf bytes.Buffer
	buf.WriteString("{\n")
	first := true
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("ordered rewrite: %w", err)
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, fmt.Errorf("ordered rewrite: expected object key, got %T", keyTok)
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, fmt.Errorf("ordered rewrite: %w", err)
		}
		if !first {
			buf.WriteString(",\n")
		}
		first = false

		if repl, managed := replacements[key]; managed {
			buf.WriteString(indentRaw(key, repl, "  "))
		} else {
			buf.WriteString("  " + mustMarshalString(key) + ": ")
			buf.Write(compact(raw))
		}
	}

	for key, repl := range replacements {
		if keyExisted(data, key) {
			continue
		}
		if !first {
			buf.WriteString(",\n")
		}
		first = false
		buf.WriteString(indentRaw(key, repl, "  "))
	}
	buf.WriteString("\n}\n")
	return buf.Bytes(), nil
}

func keyExisted(data []byte, key string) bool {
	return bytes.Contains(data, []byte("\""+key+"\":"))
}

func mustMarshalString(s string) string {
	return string(mustMarshal(s))
}

func compact(raw json.RawMessage) []byte {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return raw
	}
	return buf.Bytes()
}

func indentRaw(key string, raw json.RawMessage, indent string) string {
	var indented bytes.Buffer
	if err := json.Indent(&indented, compact(raw), indent, "  "); err != nil {

		return indent + mustMarshalString(key) + ": " + string(compact(raw))
	}
	return indent + mustMarshalString(key) + ": " + indented.String()
}
