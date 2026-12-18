package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	yaml "go.yaml.in/yaml/v4"
)

func formatConfigText(tool string, data []byte) (string, error) {
	switch tool {
	case "goose":
		var buf bytes.Buffer
		if err := json.Indent(&buf, data, "", "  "); err != nil {
			return "", fmt.Errorf("invalid JSON: %w", err)
		}
		return buf.String() + "\n", nil
	case "opencode":
		return formatJSONC(string(data)), nil
	case "dsh":
		return formatYAML(data)
	default:
		return string(data), nil
	}
}

func skipWS(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r' || s[i] == '\n') {
		i++
	}
	return i
}

func formatJSONC(s string) string {
	var b strings.Builder
	depth := 0
	lineStart := true
	i, n := 0, len(s)
	indent := func() { b.WriteString(strings.Repeat("  ", depth)) }

	for i < n {
		c := s[i]
		switch {
		case c == '"' || c == '\'':
			q := c
			j := i + 1
			for j < n {
				if s[j] == '\\' {
					j += 2
					continue
				}
				if s[j] == q {
					j++
					break
				}
				j++
			}
			if j > n {
				j = n
			}
			if lineStart {
				indent()
				lineStart = false
			}
			b.WriteString(s[i:j])
			i = j
		case c == '/' && i+1 < n && s[i+1] == '/':
			j := i
			for j < n && s[j] != '\n' {
				j++
			}
			if lineStart {
				indent()
			}
			b.WriteString(strings.TrimRight(s[i:j], " \t\r"))
			b.WriteByte('\n')
			lineStart = true
			i = j
		case c == '/' && i+1 < n && s[i+1] == '*':
			j := i + 2
			for j+1 < n && (s[j] != '*' || s[j+1] != '/') {
				j++
			}
			j += 2
			if j > n {
				j = n
			}
			if lineStart {
				indent()
				lineStart = false
			}
			b.WriteString(s[i:j])
			i = j
		case c == '{' || c == '[':
			if lineStart {
				indent()
				lineStart = false
			}
			b.WriteByte(c)
			depth++
			k := skipWS(s, i+1)
			if k < n && ((c == '{' && s[k] == '}') || (c == '[' && s[k] == ']')) {

				b.WriteByte(s[k])
				depth--
				i = k + 1
			} else {
				b.WriteByte('\n')
				lineStart = true
				i++
			}
		case c == '}' || c == ']':
			depth--
			if depth < 0 {
				depth = 0
			}
			b.WriteByte('\n')
			indent()
			b.WriteByte(c)
			lineStart = false
			i++
		case c == ',':
			b.WriteByte(c)
			k := skipWS(s, i+1)
			if k < n && (s[k] == '}' || s[k] == ']') {

				i++
			} else {
				b.WriteByte('\n')
				lineStart = true
				i++
			}
		case c == ':':
			if lineStart {
				indent()
				lineStart = false
			}
			b.WriteString(": ")
			i++
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		default:
			if lineStart {
				indent()
				lineStart = false
			}
			b.WriteByte(c)
			i++
		}
	}
	out := b.String()
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return out
}

func formatYAML(yamlBytes []byte) (string, error) {
	var node yaml.Node
	if err := yaml.Load(yamlBytes, &node); err != nil {
		return "", fmt.Errorf("yaml format: %w", err)
	}
	out, err := yaml.Dump(&node, yaml.WithIndent(2), yaml.WithLineWidth(-1))
	if err != nil {
		return "", fmt.Errorf("yaml format: %w", err)
	}
	return string(out), nil
}
