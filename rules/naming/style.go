package main

import (
	"strings"
	"unicode"
)

func (item kind) expected(style string) string {
	if style == "" || style == "any" {
		return item.stem + item.suffix
	}
	stem := item.stem
	prefix := ""
	if strings.HasPrefix(item.role, "Python") || item.role == "test" {
		stem = strings.TrimLeft(stem, "_")
		prefix = strings.TrimSuffix(item.stem, stem)
	}
	parts := []string{stem}
	if item.role == "Swift extension" {
		parts = strings.Split(stem, "+")
	}
	for i, part := range parts {
		parts[i] = spell(part, style)
	}
	return prefix + strings.Join(parts, "+") + item.suffix
}

// Split acronym-to-word transitions in names such as URLSessionID. Keep
// existing initialisms in conforming camelCase and PascalCase names.
func spell(name, style string) string {
	runes := []rune(name)
	var words []string
	start := 0
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			if i > start {
				words = append(words, string(runes[start:i]))
			}
			start = i + 1
			continue
		}
		if i > start && unicode.IsUpper(r) && (unicode.IsLower(runes[i-1]) || unicode.IsDigit(runes[i-1]) || (i+1 < len(runes) && unicode.IsLower(runes[i+1]))) {
			words = append(words, string(runes[start:i]))
			start = i
		}
	}
	if start < len(runes) {
		words = append(words, string(runes[start:]))
	}
	if len(words) == 0 {
		return name
	}
	sep := map[string]string{"kebab-case": "-", "snake_case": "_"}[style]
	for i, w := range words {
		if style == "PascalCase" || (style == "camelCase" && i > 0) {
			chars := []rune(w)
			chars[0] = unicode.ToUpper(chars[0])
			words[i] = string(chars)
		} else {
			words[i] = strings.ToLower(w)
		}
	}
	return strings.Join(words, sep)
}
