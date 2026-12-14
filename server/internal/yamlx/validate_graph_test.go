package yamlx

import (
	"fmt"
	"gopkg.in/yaml.v3"
	"testing"
)

func TestValidateGraphMatchesEncode(t *testing.T) {
	cycle := Seq()
	cycle.Content = append(cycle.Content, cycle)
	for _, n := range []*Node{nil, Map(), Seq(nil), cycle, {Kind: yaml.DocumentNode}, {Kind: yaml.MappingNode, Content: []*Node{Str("key")}}, {Kind: yaml.AliasNode}, {Kind: yaml.ScalarNode, Tag: "!!int", Style: yaml.TaggedStyle, Value: "x"}} {
		_, want := Encode(n)
		if got := ValidateGraph(n); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func BenchmarkValidateProviderGraph(b *testing.B) {
	proxies := Seq()
	for range 300 {
		proxies.Content = append(proxies.Content, Map(Str("name"), Str("Synthetic"), Str("server"), Str("example.com"), Str("port"), Int(80)))
	}
	doc := Map(Str("proxies"), proxies)
	b.Run("encode", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := Encode(doc); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("validate", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := ValidateGraph(doc); err != nil {
				b.Fatal(err)
			}
		}
	})
}
