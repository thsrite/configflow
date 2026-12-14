package monitor

import (
	"reflect"
	"strings"
	"testing"
)

func referenceMetricLines(s string) []string {
	var lines []string
	start := 0
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		switch runes[i] {
		case '\n', '\x0b', '\x0c', '\x1c', '\x1d', '\x1e', '\x85', ' ', ' ':
		case '\r':
			lines = append(lines, string(runes[start:i]))
			if i+1 < len(runes) && runes[i+1] == '\n' {
				i++
			}
			start = i + 1
			continue
		default:
			continue
		}
		lines = append(lines, string(runes[start:i]))
		start = i + 1
	}
	if start < len(runes) {
		lines = append(lines, string(runes[start:]))
	}
	return lines
}

func FuzzMetricLines(f *testing.F) {
	for _, s := range []string{"", "a\r\nb\u2028c", "a\xff\xffb", "\n\r\r\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !reflect.DeepEqual(splitMetricLines(s), referenceMetricLines(s)) {
			t.Fatalf("lines differ for %q", s)
		}
	})
}
func BenchmarkMetrics400KB(b *testing.B) {
	line := "other_metric{host=\"example.com\",plugin_tag=\"synthetic\"} 1\n"
	block := strings.Repeat(line, 4) + "oxidns_server_request_total{plugin_tag=\"synthetic\",protocol=\"udp\"} 1\n"
	text := strings.Repeat(block, 409600/len(block))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := ReadMetrics(text); err != nil {
			b.Fatal(err)
		}
	}
}
