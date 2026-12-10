package monitor

import (
	"bytes"
	"testing"

	"configflow/internal/agents"
	"configflow/internal/jsondecode"
	"configflow/internal/jsonresp"
	"configflow/internal/model"
)

func referencePanelJSON(body []byte) ([]byte, bool) {
	text, valid := agents.DecodeJSONBytes(body)
	normalized, _ := jsonresp.NormalizeNonFinite([]byte(text))
	var parsed model.Dynamic
	return normalized, valid && jsondecode.Unmarshal(normalized, &parsed) == nil
}

func FuzzPanelJSON(f *testing.F) {
	for _, s := range []string{`{"a":1,"\u0061":2}`, `[NaN,"NaN",-Infinity]`, "{", "\xff\xfe1\x00", `"\ud800"`, "null", "\xef\xbb\xbf{}"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		want, valid := referencePanelJSON(raw)
		got, accepted := panelJSON(raw)
		if valid != accepted || valid && !bytes.Equal(want, got) {
			t.Fatalf("%x got %q %v want %q %v", raw, got, accepted, want, valid)
		}
	})
}

func BenchmarkPanelJSON(b *testing.B) {
	row := []byte(`{"metadata":{"host":"example.com","destinationIP":"192.0.2.1"}}`)
	rows := bytes.Repeat(append(row, ','), 307200/(len(row)+1))
	raw := append(append([]byte{'['}, rows[:len(rows)-1]...), ']')

	for _, tc := range []struct {
		name  string
		parse func([]byte) ([]byte, bool)
	}{{"baseline", referencePanelJSON}, {"current", panelJSON}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, ok := tc.parse(raw); !ok {
					b.Fatal("invalid response")
				}
			}
		})
	}
}
