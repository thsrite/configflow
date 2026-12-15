package oxidns

import (
	"reflect"
	"testing"

	"configflow/internal/yamlx"
)

func TestMatcherDetails(t *testing.T) {
	document, err := yamlx.Parse([]byte(`plugins:
  - tag: main
    type: sequence
    args:
      - matches: qtype 65 255
        exec: black_hole nodata short_circuit=true
      - matches: [qtype PTR, ptr_ip $nets]
        exec: goto reverse
      - matches: [qname full:one.invalid full:two.invalid full:three.invalid]
        exec: reject
      - matches: ['!has_resp']
        exec: $forward_local
      - matches: [qname $combined, qclass 1]
        exec: goto proxy_dns_seq
      - matches: $named
        exec: reject 0
      - matches: $shared
        exec: return
      - matches: ['!$shared']
        exec: reject
  - tag: shared
    type: has_resp
  - tag: nets
    type: ip_set
    args: {ips: ['2001:db8::/32']}
  - tag: combined
    type: domain_set
    args: {files: [./rules/rule_0123456789abcdef_domain.txt, rules/rule_0000000000000001_domain.txt]}
  - tag: named
    type: resp_ip
    args: [$addresses]
  - tag: addresses
    type: ip_set
    args: {files: [./rules/rule_0123456789abcdef_ip.txt]}
`))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]RuleRef{
		"rules/rule_0123456789abcdef_domain.txt": {Name: "甲"},
		"rules/rule_0000000000000001_domain.txt": {Name: "乙"},
		"rules/rule_0123456789abcdef_ip.txt":     {Name: "甲"},
	}
	tests := []struct {
		tag  string
		want MatcherInfo
	}{
		{"qs.match.main.0.0.qtype", MatcherInfo{Kind: "qtype", Values: []string{"65", "255"}, Action: "black_hole nodata"}},
		{"qs.match.main.1.1.ptr_ip", MatcherInfo{Kind: "ptr_ip", Inline: 1, Action: "goto reverse"}},
		{"qs.match.main.2.0.qname", MatcherInfo{Kind: "qname", Inline: 3, Action: "refused"}},
		{"qs.match.main.3.0.has_resp", MatcherInfo{Kind: "has_resp", Negated: true, Action: "$forward_local"}},
		{"qs.match.main.4.0.qname", MatcherInfo{Kind: "qname", Rules: []RuleRef{{Name: "甲"}, {Name: "乙"}}, Action: "proxy"}},
		{"qs.match.main.4.1.qclass", MatcherInfo{Kind: "qclass", Values: []string{"1"}, Action: "proxy"}},
		{"shared", MatcherInfo{Kind: "has_resp"}},
		{"named", MatcherInfo{Kind: "resp_ip", Rules: []RuleRef{{Name: "甲"}}, Action: "nodata"}},
		{"qs.match.main.9.1.qname", MatcherInfo{}},
		{"qs.match.main.0.0.qname", MatcherInfo{}},
	}
	for _, tc := range tests {
		t.Run(tc.tag, func(t *testing.T) {
			got := MatcherDetails(document, map[string]bool{tc.tag: true}, names)
			if !reflect.DeepEqual(got[tc.tag], tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
