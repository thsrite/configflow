package monitor

// Text boundaries retain the monitoring protocol's whitespace, line separators
// and character limits. Numeric tokens are validated separately as ASCII.
import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// textSpace recognizes Unicode whitespace and the legacy record separators.
func textSpace(r rune) bool { return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) }

// trimText removes surrounding protocol whitespace.
func trimText(s string) string { return strings.TrimFunc(s, textSpace) }

// splitMetricLines separates metrics records, treating CRLF as one separator.
func splitMetricLines(s string) []string {
	var lines []string
	start := 0
	for i, r := range s {
		switch r {
		case '\n':
			if i < start {
				continue
			}
		case '\r', '\x0b', '\x0c', '\x1c', '\x1d', '\x1e', '\x85', '\u2028', '\u2029':
		case utf8.RuneError:
			if _, size := utf8.DecodeRuneInString(s[i:]); size == 1 {
				s = string([]rune(s))
				return splitMetricLines(s)
			}
			continue
		default:
			continue
		}
		lines = append(lines, s[start:i])
		start = i + utf8.RuneLen(r)
		if r == '\r' && start < len(s) && s[start] == '\n' {
			start++
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

// runeLen measures user-visible limits in code points.
func runeLen(s string) int { return len([]rune(s)) }

// truncateText bounds display text by code points.
func truncateText(s string, limit int) string {
	n := 0
	for i := range s {
		if n == limit {
			return s[:i]
		}
		n++
	}
	return s
}
