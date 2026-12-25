package rulefetch

import "testing"

func TestConvertRulesetForClientDomain(t *testing.T) {
	input := "\uFEFF# MetaCubeX geosite sample\n+.google.com\n.youtube.com\nexample.com\n*.msftconnecttest.com\nfoo.*.example.org\nDOMAIN,already.example.com\nDOMAIN-SUFFIX,keep.example.com\nDOMAIN-WILDCARD,ads*.example.com\nDOMAIN-REGEX,^ads\\..*\\.example\\.com$\n"

	want := "DOMAIN-SUFFIX,google.com\nDOMAIN-WILDCARD,*.youtube.com\nDOMAIN,example.com\nDOMAIN-WILDCARD,*.msftconnecttest.com\nDOMAIN-WILDCARD,foo.*.example.org\nDOMAIN,already.example.com\nDOMAIN-SUFFIX,keep.example.com\nDOMAIN-WILDCARD,ads*.example.com\n"

	gotSurge, err := ConvertRulesetForClient(input, "domain", "text", "surge")
	if err != nil {
		t.Fatal(err)
	}
	if gotSurge != want {
		t.Fatalf("surge domain:\n got:\n%s\nwant:\n%s", gotSurge, want)
	}

	gotLoon, err := ConvertRulesetForClient(input, "domain", "text", "loon")
	if err != nil {
		t.Fatal(err)
	}
	if gotLoon != want {
		t.Fatalf("loon domain:\n got:\n%s\nwant:\n%s", gotLoon, want)
	}
}

func TestConvertRulesetForClientIPCIDR(t *testing.T) {
	input := "# geoip\n1.1.8.0/24\n2001:db8::/32\n8.8.8.8\nIP-CIDR,10.0.0.0/8\nnot-an-ip\n"

	gotSurge, err := ConvertRulesetForClient(input, "ipcidr", "text", "surge")
	if err != nil {
		t.Fatal(err)
	}
	wantSurge := "IP-CIDR,1.1.8.0/24\nIP-CIDR6,2001:db8::/32\nIP-CIDR,8.8.8.8/32\nIP-CIDR,10.0.0.0/8\n"
	if gotSurge != wantSurge {
		t.Fatalf("surge ipcidr:\n got:\n%s\nwant:\n%s", gotSurge, wantSurge)
	}

	gotLoon, err := ConvertRulesetForClient(input, "ipcidr", "text", "loon")
	if err != nil {
		t.Fatal(err)
	}
	wantLoon := "IP-CIDR,1.1.8.0/24,no-resolve\nIP-CIDR6,2001:db8::/32,no-resolve\nIP-CIDR,8.8.8.8/32,no-resolve\nIP-CIDR,10.0.0.0/8,no-resolve\n"
	if gotLoon != wantLoon {
		t.Fatalf("loon ipcidr:\n got:\n%s\nwant:\n%s", gotLoon, wantLoon)
	}
}

func TestConvertRulesetForClientYAMLAndClassical(t *testing.T) {
	yamlDomain := "payload:\n  - '+.openai.com'\n  - 'chatgpt.com'\n"
	got, err := ConvertRulesetForClient(yamlDomain, "domain", "yaml", "loon")
	if err != nil {
		t.Fatal(err)
	}
	if want := "DOMAIN-SUFFIX,openai.com\nDOMAIN,chatgpt.com\n"; got != want {
		t.Fatalf("yaml domain:\n got:\n%s\nwant:\n%s", got, want)
	}

	yamlClassical := `payload:
  - DOMAIN-SUFFIX,example.com
  - DOMAIN-WILDCARD,ads*.example.com
  - DOMAIN-REGEX,^ad\.example\.com$
  - bare.example.com
  - +.suffix.example.com
  - 192.0.2.1
  - 192.0.2.0/24
  - NETWORK,tcp
  - DST-PORT,443
  - SRC-IP-CIDR,192.168.1.0/24
  - PROCESS-NAME,curl
  - AND,((DOMAIN,api.example.com),(NETWORK,udp),(DST-PORT,443))
  - AND,((SRC-IP-CIDR,10.0.0.0/8),(DOMAIN,internal.example.com))
`
	gotSurge, err := ConvertRulesetForClient(yamlClassical, "classical", "yaml", "surge")
	if err != nil {
		t.Fatal(err)
	}
	wantSurge := "DOMAIN-SUFFIX,example.com\n" +
		"DOMAIN-WILDCARD,ads*.example.com\n" +
		"DOMAIN,bare.example.com\n" +
		"DOMAIN-SUFFIX,suffix.example.com\n" +
		"IP-CIDR,192.0.2.1/32,no-resolve\n" +
		"IP-CIDR,192.0.2.0/24,no-resolve\n" +
		"PROTOCOL,TCP\n" +
		"DEST-PORT,443\n" +
		"SRC-IP,192.168.1.0/24\n" +
		"PROCESS-NAME,curl\n" +
		"AND,((DOMAIN,api.example.com), (PROTOCOL,UDP), (DEST-PORT,443))\n" +
		"AND,((SRC-IP,10.0.0.0/8), (DOMAIN,internal.example.com))\n"
	if gotSurge != wantSurge {
		t.Fatalf("surge classical:\n got:\n%s\nwant:\n%s", gotSurge, wantSurge)
	}

	gotLoon, err := ConvertRulesetForClient(yamlClassical, "classical", "yaml", "loon")
	if err != nil {
		t.Fatal(err)
	}
	wantLoon := "DOMAIN-SUFFIX,example.com\n" +
		"DOMAIN-WILDCARD,ads*.example.com\n" +
		"DOMAIN,bare.example.com\n" +
		"DOMAIN-SUFFIX,suffix.example.com\n" +
		"IP-CIDR,192.0.2.1/32,no-resolve\n" +
		"IP-CIDR,192.0.2.0/24,no-resolve\n" +
		"PROTOCOL,TCP\n" +
		"DEST-PORT,443\n" +
		"AND,((DOMAIN,api.example.com),(PROTOCOL,UDP),(DEST-PORT,443))\n"
	if gotLoon != wantLoon {
		t.Fatalf("loon classical:\n got:\n%s\nwant:\n%s", gotLoon, wantLoon)
	}
}
