package main

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
)

var (
	secretField     = regexp.MustCompile(`(?i)(password|passwd|passphrase|secret|token|api[_-]?key|private[_-]?key|access[_-]?key|app[_-]?key|authorization|cookie|database[_-]?url|dsn)$`)
	secretLine      = regexp.MustCompile(`(?i)(password|passwd|passphrase|secret|token|api[_-]?key|private[_-]?key|access[_-]?key|app[_-]?key|authorization|cookie|database[_-]?url|dsn|--password|--key|--user|mysql +-[^ ]*p)["']?\s*[:= ]|[a-z][a-z0-9+.-]*://[^/\s]*@|\b(bearer|basic)\s+\S+|\b(gh[pousr]_|github_pat_|sk-|xox[baprs]-|AKIA|eyJ)[a-zA-Z0-9._-]{8,}|(?-i:\b[A-Z_][A-Z_0-9]*=\S+)`)
	privateMaterial = regexp.MustCompile(`(?i)-----\s*(BEGIN|END) [^-]*PRIVATE KEY|\b[A-Za-z0-9+/]{96,}={0,2}`)
)

// Keep line boundaries for diagnostics. Withhold the entire value when it may
// contain a multiline key, terminal escapes or undecodable command bytes.
func filteredText(value string) string {
	if privateMaterial.MatchString(value) || strings.ContainsFunc(value, func(r rune) bool { return r == '\uFFFD' || unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' }) {
		return "[withheld]"
	}
	lines := strings.Split(value, "\n")
	for i, line := range lines {
		if secretLine.MatchString(line) {
			lines[i] = "[redacted]"
		}
	}
	return strings.Join(lines, "\n")
}

func filterFields(v any) any {
	switch x := v.(type) {
	case string:
		return filteredText(x)
	case []any:
		for i, item := range x {
			x[i] = filterFields(item)
		}
	case object:
		for k, item := range x {
			if secretField.MatchString(k) {
				x[k] = "[redacted]"
			} else {
				x[k] = filterFields(item)
			}
		}
	}
	return v
}

// Normalize typed script versions, log entries and resource details before
// producing both MCP representations, preserving integer IDs exactly.
func filteredResult(result object) object {
	data, err := json.Marshal(result)
	var out object
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err != nil || decoder.Decode(&out) != nil {
		return object{"status": "withheld", "retrySafe": false}
	}
	filterFields(out)
	return out
}
