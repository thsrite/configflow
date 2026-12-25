package rulefetch

import "testing"

func TestConvertRulesetForClientDomain(t *testing.T) {
	input := "\uFEFF# MetaCubeX geosite sample\n+.google.com\n.youtube.com\nexample.com\n*.msftconnecttest.com\nfoo.*.example.org\nDOMAIN,already.example.com\nDOMAIN-SUFFIX,keep.example.com\nDOMAIN-WILDCARD,ads*.example.com\n"

	gotSurge, err := ConvertRulesetForClient(input, "domain", "text", "surge")
	if err != nil {
		t.Fatal(err)
	}
	wantSurge := "DOMAIN-SUFFIX,google.com\nDOMAIN-SUFFIX,youtube.com\nDOMAIN,example.com\nDOMAIN-WILDCARD,*.msftconnecttest.com\nDOMAIN-WILDCARD,foo.*.example.org\nDOMAIN,already.example.com\nDOMAIN-SUFFIX,keep.example.com\nDOMAIN-WILDCARD,ads*.example.com\n"
	if gotSurge != wantSurge {
		t.Fatalf("surge domain:\n got:\n%s\nwant:\n%s", gotSurge, wantSurge)
	}

	gotLoon, err := ConvertRulesetForClient(input, "domain", "text", "loon")
	if err != nil {
		t.Fatal(err)
	}
	wantLoon := "DOMAIN-SUFFIX,google.com\nDOMAIN-SUFFIX,youtube.com\nDOMAIN,example.com\nDOMAIN-SUFFIX,msftconnecttest.com\nDOMAIN,already.example.com\nDOMAIN-SUFFIX,keep.example.com\n"
	if gotLoon != wantLoon {
		t.Fatalf("loon domain:\n got:\n%s\nwant:\n%s", gotLoon, wantLoon)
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

	yamlClassical := "payload:\n  - DOMAIN-SUFFIX,example.com\n  - DST-PORT,443\n  - SRC-IP-CIDR,192.168.1.0/24\n  - PROCESS-NAME,curl\n"
	gotSurge, err := ConvertRulesetForClient(yamlClassical, "classical", "yaml", "surge")
	if err != nil {
		t.Fatal(err)
	}
	wantSurge := "DOMAIN-SUFFIX,example.com\nDEST-PORT,443\nSRC-IP,192.168.1.0/24\nPROCESS-NAME,curl\n"
	if gotSurge != wantSurge {
		t.Fatalf("surge classical:\n got:\n%s\nwant:\n%s", gotSurge, wantSurge)
	}

	gotLoon, err := ConvertRulesetForClient(yamlClassical, "classical", "yaml", "loon")
	if err != nil {
		t.Fatal(err)
	}
	wantLoon := "DOMAIN-SUFFIX,example.com\nDEST-PORT,443\n"
	if gotLoon != wantLoon {
		t.Fatalf("loon classical:\n got:\n%s\nwant:\n%s", gotLoon, wantLoon)
	}
}
