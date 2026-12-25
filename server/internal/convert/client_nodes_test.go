package convert

import (
	"encoding/json"
	"strings"
	"testing"

	"configflow/internal/model"
)

func TestTypedClientNodeLines(t *testing.T) {
	tests := []struct{ source, surge, loon string }{
		{`{"name":"N","type":"ss","server":"example.com","port":443,"params":{"cipher":"aes-128-gcm","password":123,"udp":true}}`, "N = ss, example.com, 443, encrypt-method=aes-128-gcm, password=123, udp-relay=true", `N = Shadowsocks,example.com,443,aes-128-gcm,"123",fast-open=false,udp=true`},
		{`{"name":"N","type":"http","server":"example.com","port":443,"params":{"username":"user","password":"p"}}`, "N = http, example.com, 443, user, p", `N = http,example.com,443,user,"p"`},
		{`{"name":"N","type":"trojan","server":"example.com","port":443,"params":{"password":"p","sni":"s.example.com"}}`, "N = trojan, example.com, 443, password=p, sni=s.example.com", `N = Trojan,example.com,443,"p",transport=tcp,sni=s.example.com,skip-cert-verify=false,fast-open=false,udp=false`},
	}
	for _, tt := range tests {
		t.Run(tt.source, func(t *testing.T) {
			var node model.Node
			if err := json.Unmarshal([]byte(tt.source), &node); err != nil {
				t.Fatal(err)
			}
			before, _ := model.Marshal(node)
			surge, section, err := SurgeNode(node)
			if err != nil || section != "" || surge != tt.surge {
				t.Fatal(surge, section, err)
			}
			loon, err := LoonNode(node)
			if err != nil || loon != tt.loon {
				t.Fatal(loon, err)
			}
			after, _ := model.Marshal(node)
			if string(before) != string(after) {
				t.Fatal("input modified")
			}
		})
	}
}
func TestTypedClientFlagDefaults(t *testing.T) {
	var node model.Node
	if err := json.Unmarshal([]byte(`{"name":"N","type":"http","server":"example.com","port":443,"params":{"tls":"true"}}`), &node); err != nil {
		t.Fatal(err)
	}
	output, err := LoonNode(node)
	if err != nil || strings.Contains(output, "https") || output != "N = http,example.com,443" {
		t.Fatal(output, err)
	}
}

func TestSurgeShadowsocksPluginExport(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "obfs http with host",
			source: `{"name":"HK IEPL","type":"ss","server":"edge.example.com","port":10012,"params":{"cipher":"aes-128-gcm","password":"secret","plugin":"obfs","plugin-opts":{"mode":"http","host":"cdn.example.com"}}}`,
			want:   "HK IEPL = ss, edge.example.com, 10012, encrypt-method=aes-128-gcm, password=secret, obfs=http, obfs-host=cdn.example.com",
		},
		{
			name:   "simple-obfs tls with udp",
			source: `{"name":"JP","type":"ss","server":"jp.example.com","port":443,"params":{"cipher":"aes-256-gcm","password":"pw","udp":true,"plugin":"simple-obfs","plugin-opts":{"mode":"tls","host":"tls.example.com"}}}`,
			want:   "JP = ss, jp.example.com, 443, encrypt-method=aes-256-gcm, password=pw, udp-relay=true, obfs=tls, obfs-host=tls.example.com",
		},
		{
			name:   "obfs-local defaults mode to http without host",
			source: `{"name":"SG","type":"ss","server":"sg.example.com","port":8388,"params":{"cipher":"aes-128-gcm","password":"pw","plugin":"obfs-local","plugin-opts":{}}}`,
			want:   "SG = ss, sg.example.com, 8388, encrypt-method=aes-128-gcm, password=pw, obfs=http",
		},
		{
			name:   "obfs uppercase mode normalized",
			source: `{"name":"US","type":"ss","server":"us.example.com","port":8388,"params":{"cipher":"aes-128-gcm","password":"pw","plugin":"OBFS","plugin-opts":{"mode":"TLS","host":"www.bing.com"}}}`,
			want:   "US = ss, us.example.com, 8388, encrypt-method=aes-128-gcm, password=pw, obfs=tls, obfs-host=www.bing.com",
		},
		{
			name:   "shadow-tls with version and sni",
			source: `{"name":"STLS","type":"ss","server":"st.example.com","port":443,"params":{"cipher":"2022-blake3-aes-128-gcm","password":"pw","udp":true,"plugin":"shadow-tls","plugin-opts":{"password":"stpw","host":"www.apple.com","version":3}}}`,
			want:   "STLS = ss, st.example.com, 443, encrypt-method=2022-blake3-aes-128-gcm, password=pw, udp-relay=true, shadow-tls-password=stpw, shadow-tls-sni=www.apple.com, shadow-tls-version=3",
		},
		{
			name:   "shadow-tls without version omits version",
			source: `{"name":"STLS2","type":"ss","server":"st.example.com","port":443,"params":{"cipher":"aes-128-gcm","password":"pw","plugin":"shadow-tls","plugin-opts":{"password":"stpw","host":"www.apple.com"}}}`,
			want:   "STLS2 = ss, st.example.com, 443, encrypt-method=aes-128-gcm, password=pw, shadow-tls-password=stpw, shadow-tls-sni=www.apple.com",
		},
		{
			name:   "shadow-tls version zero omits version",
			source: `{"name":"STLS0","type":"ss","server":"st.example.com","port":443,"params":{"cipher":"aes-128-gcm","password":"pw","plugin":"shadow-tls","plugin-opts":{"password":"stpw","host":"www.apple.com","version":0}}}`,
			want:   "STLS0 = ss, st.example.com, 443, encrypt-method=aes-128-gcm, password=pw, shadow-tls-password=stpw, shadow-tls-sni=www.apple.com",
		},
		{
			name:   "obfs without plugin-opts defaults to http",
			source: `{"name":"NilOpts","type":"ss","server":"edge.example.com","port":443,"params":{"cipher":"aes-128-gcm","password":"pw","plugin":"obfs"}}`,
			want:   "NilOpts = ss, edge.example.com, 443, encrypt-method=aes-128-gcm, password=pw, obfs=http",
		},
		{
			name:   "obfs host with comma is quoted",
			source: `{"name":"Comma","type":"ss","server":"edge.example.com","port":443,"params":{"cipher":"aes-128-gcm","password":"pw","plugin":"obfs","plugin-opts":{"mode":"http","host":"a,b.example.com"}}}`,
			want:   `Comma = ss, edge.example.com, 443, encrypt-method=aes-128-gcm, password=pw, obfs=http, obfs-host="a,b.example.com"`,
		},
		{
			name:   "invalid obfs mode omitted",
			source: `{"name":"BadMode","type":"ss","server":"edge.example.com","port":443,"params":{"cipher":"aes-128-gcm","password":"pw","plugin":"obfs","plugin-opts":{"mode":"websocket","host":"ws.example.com"}}}`,
			want:   "BadMode = ss, edge.example.com, 443, encrypt-method=aes-128-gcm, password=pw",
		},
		{
			name:   "unsupported plugin omitted",
			source: `{"name":"V2Ray","type":"ss","server":"edge.example.com","port":443,"params":{"cipher":"aes-128-gcm","password":"pw","plugin":"v2ray-plugin","plugin-opts":{"mode":"websocket","host":"ws.example.com"}}}`,
			want:   "V2Ray = ss, edge.example.com, 443, encrypt-method=aes-128-gcm, password=pw",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var node model.Node
			if err := json.Unmarshal([]byte(tt.source), &node); err != nil {
				t.Fatal(err)
			}
			got, section, err := SurgeNode(node)
			if err != nil || section != "" {
				t.Fatalf("SurgeNode() = (%q, %q, %v)", got, section, err)
			}
			if got != tt.want {
				t.Fatalf("SurgeNode()\n got  %q\n want %q", got, tt.want)
			}
		})
	}
}

func TestSurgeVMessExport(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "ws without tls defaults to aead when alterId is 0",
			source: `{"name":"Home|vmess","type":"vmess","server":"vmess.example.com","port":37373,"params":{"uuid":"95539ccd-07c2-4a5c-91ef-a4d9f5cd69d9","alterId":0,"cipher":"auto","network":"ws","tls":false,"ws-opts":{"path":"/speedtest","headers":{"Host":"speedtest.cn"}}}}`,
			want:   "Home|vmess = vmess, vmess.example.com, 37373, username=95539ccd-07c2-4a5c-91ef-a4d9f5cd69d9, ws=true, ws-path=/speedtest, ws-headers=Host:speedtest.cn, vmess-aead=true",
		},
		{
			name:   "ws with tls emits sni skip-cert-verify and vmess-aead",
			source: `{"name":"Home|vmess-tls","type":"vmess","server":"vmess.example.com","port":8443,"params":{"uuid":"c00d2b9b-5681-4905-975f-a3e1218b73a9","alterId":0,"cipher":"auto","network":"ws","tls":true,"servername":"vmess.example.com","skip-cert-verify":true,"ws-opts":{"path":"/home","headers":{"Host":"vmess.example.com"}}}}`,
			want:   "Home|vmess-tls = vmess, vmess.example.com, 8443, username=c00d2b9b-5681-4905-975f-a3e1218b73a9, tls=true, sni=vmess.example.com, skip-cert-verify=true, ws=true, ws-path=/home, ws-headers=Host:vmess.example.com, vmess-aead=true",
		},
		{
			name:   "omitted alterId defaults to vmess-aead",
			source: `{"name":"DefaultAEAD","type":"vmess","server":"vm.example.com","port":443,"params":{"uuid":"uuid-1","tls":true,"sni":"sni.example.com","udp":true}}`,
			want:   "DefaultAEAD = vmess, vm.example.com, 443, username=uuid-1, tls=true, sni=sni.example.com, udp-relay=true, vmess-aead=true",
		},
		{
			name:   "nonzero alterId omits vmess-aead for legacy handshake",
			source: `{"name":"Legacy","type":"vmess","server":"vm.example.com","port":443,"params":{"uuid":"uuid-2","alterId":64,"cipher":"aes-128-gcm"}}`,
			want:   "Legacy = vmess, vm.example.com, 443, username=uuid-2, encrypt-method=aes-128-gcm",
		},
		{
			name:   "chacha20-poly1305 mapped to Surge chacha20-ietf-poly1305",
			source: `{"name":"ChaCha","type":"vmess","server":"vm.example.com","port":443,"params":{"uuid":"uuid-3","cipher":"chacha20-poly1305","alterId":0}}`,
			want:   "ChaCha = vmess, vm.example.com, 443, username=uuid-3, encrypt-method=chacha20-ietf-poly1305, vmess-aead=true",
		},
		{
			name:   "chacha20-ietf-poly1305 preserved case-insensitively",
			source: `{"name":"ChaChaIETF","type":"vmess","server":"vm.example.com","port":443,"params":{"uuid":"uuid-3b","cipher":"ChaCha20-IETF-Poly1305","alterId":" 0 "}}`,
			want:   "ChaChaIETF = vmess, vm.example.com, 443, username=uuid-3b, encrypt-method=chacha20-ietf-poly1305, vmess-aead=true",
		},
		{
			name:   "unsupported cipher such as none or zero omitted",
			source: `{"name":"NoneCipher","type":"vmess","server":"vm.example.com","port":443,"params":{"uuid":"uuid-3c","cipher":"none","alterId":0}}`,
			want:   "NoneCipher = vmess, vm.example.com, 443, username=uuid-3c, vmess-aead=true",
		},
		{
			name:   "invalid or negative alterId omits vmess-aead",
			source: `{"name":"BadAid","type":"vmess","server":"vm.example.com","port":443,"params":{"uuid":"uuid-3d","alterId":"abc"}}`,
			want:   "BadAid = vmess, vm.example.com, 443, username=uuid-3d",
		},
		{
			name:   "comma in ws-path and ws-headers quoted",
			source: `{"name":"WSComma","type":"vmess","server":"vm.example.com","port":443,"params":{"uuid":"uuid-3e","network":"ws","ws-opts":{"path":"/a,b","headers":{"Host":"a,b.example.com"}}}}`,
			want:   `WSComma = vmess, vm.example.com, 443, username=uuid-3e, ws=true, ws-path="/a,b", ws-headers="Host:a,b.example.com", vmess-aead=true`,
		},
		{
			name:   "non-tls ignores sni and skip-cert-verify",
			source: `{"name":"Plain","type":"vmess","server":"vm.example.com","port":80,"params":{"uuid":"uuid-4","tls":false,"servername":"ignored.example.com","skip-cert-verify":true,"alterId":0}}`,
			want:   "Plain = vmess, vm.example.com, 80, username=uuid-4, vmess-aead=true",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var node model.Node
			if err := json.Unmarshal([]byte(tt.source), &node); err != nil {
				t.Fatal(err)
			}
			got, section, err := SurgeNode(node)
			if err != nil || section != "" {
				t.Fatalf("SurgeNode() = (%q, %q, %v)", got, section, err)
			}
			if got != tt.want {
				t.Fatalf("SurgeNode()\n got  %q\n want %q", got, tt.want)
			}
		})
	}
}

func TestClientNodeCompatibilityFixes(t *testing.T) {
	t.Run("surge trojan ws and servername fallback", func(t *testing.T) {
		var node model.Node
		raw := `{"name":"TJ","type":"trojan","server":"tj.example.com","port":443,"params":{"password":"pw","servername":"sni.example.com","skip-cert-verify":true,"network":"ws","ws-opts":{"path":"/ws","headers":{"Host":"cdn.example.com"}},"udp":true}}`
		if err := json.Unmarshal([]byte(raw), &node); err != nil {
			t.Fatal(err)
		}
		got, _, err := SurgeNode(node)
		want := "TJ = trojan, tj.example.com, 443, password=pw, sni=sni.example.com, skip-cert-verify=true, ws=true, ws-path=/ws, ws-headers=Host:cdn.example.com, udp-relay=true"
		if err != nil || got != want {
			t.Fatalf("got %q (err=%v), want %q", got, err, want)
		}
	})

	t.Run("surge hysteria2 bandwidth port-hopping salamander and servername", func(t *testing.T) {
		var node model.Node
		raw := `{"name":"HY2","type":"hysteria2","server":"hy.example.com","port":443,"params":{"password":"pw","servername":"sni.example.com","skip-cert-verify":true,"down":"200 Mbps","ports":"1000-2000, 3000","hop-interval":30,"obfs":"salamander","obfs-password":"obfs,pw","udp":true}}`
		if err := json.Unmarshal([]byte(raw), &node); err != nil {
			t.Fatal(err)
		}
		got, _, err := SurgeNode(node)
		want := `HY2 = hysteria2, hy.example.com, 443, password=pw, sni=sni.example.com, skip-cert-verify=true, download-bandwidth=200, port-hopping=1000-2000;3000, port-hopping-interval=30, salamander-password="obfs,pw", udp-relay=true`
		if err != nil || got != want {
			t.Fatalf("got %q (err=%v), want %q", got, err, want)
		}
	})

	t.Run("surge trojan without ws omits ws options", func(t *testing.T) {
		var node model.Node
		raw := `{"name":"TJ2","type":"trojan","server":"tj.example.com","port":443,"params":{"password":"pw"}}`
		if err := json.Unmarshal([]byte(raw), &node); err != nil {
			t.Fatal(err)
		}
		got, _, err := SurgeNode(node)
		want := "TJ2 = trojan, tj.example.com, 443, password=pw"
		if err != nil || got != want {
			t.Fatalf("got %q (err=%v), want %q", got, err, want)
		}
	})

	t.Run("surge hysteria2 bandwidth units port-hopping slash range-interval gecko and negative cases", func(t *testing.T) {
		cases := []struct {
			name string
			raw  string
			want string
		}{
			{
				name: "slash ports and Gbps bandwidth and gecko obfs",
				raw:  `{"name":"HYG","type":"hysteria2","server":"hy.example.com","port":443,"params":{"password":"pw","down":"1.5 Gbps","ports":"443/8443,20000-20100","hop-interval":"2m","obfs":"gecko","obfs-password":"gp"}}`,
				want: `HYG = hysteria2, hy.example.com, 443, password=pw, download-bandwidth=1500, port-hopping=443;8443;20000-20100, port-hopping-interval=120, gecko-password=gp`,
			},
			{
				name: "Kbps clamped to 1 Mbps and range hop-interval omitted",
				raw:  `{"name":"HYK","type":"hysteria2","server":"hy.example.com","port":443,"params":{"password":"pw","down":"500 Kbps","ports":"1000-2000","hop-interval":"15-30","obfs":"unknown","obfs-password":"ignored"}}`,
				want: `HYK = hysteria2, hy.example.com, 443, password=pw, download-bandwidth=1, port-hopping=1000-2000`,
			},
			{
				name: "MBps converted to Mbps and hop-interval ignored without ports",
				raw:  `{"name":"HYB","type":"hysteria2","server":"hy.example.com","port":443,"params":{"password":"pw","down":"100 MBps","hop-interval":30}}`,
				want: `HYB = hysteria2, hy.example.com, 443, password=pw, download-bandwidth=800`,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var node model.Node
				if err := json.Unmarshal([]byte(tc.raw), &node); err != nil {
					t.Fatal(err)
				}
				got, _, err := SurgeNode(node)
				if err != nil || got != tc.want {
					t.Fatalf("got %q (err=%v), want %q", got, err, tc.want)
				}
			})
		}
	})

	t.Run("surge anytls servername fallback", func(t *testing.T) {
		var node model.Node
		raw := `{"name":"AT","type":"anytls","server":"at.example.com","port":443,"params":{"password":"pw","servername":"sni.example.com"}}`
		if err := json.Unmarshal([]byte(raw), &node); err != nil {
			t.Fatal(err)
		}
		got, _, err := SurgeNode(node)
		want := "AT = anytls, at.example.com, 443, password=pw, sni=sni.example.com"
		if err != nil || got != want {
			t.Fatalf("got %q (err=%v), want %q", got, err, want)
		}
	})

	t.Run("surge snell quotes comma values", func(t *testing.T) {
		var node model.Node
		raw := `{"name":"SN","type":"snell","server":"sn.example.com","port":443,"params":{"psk":"p","version":4,"obfs-opts":{"mode":"shadow-tls","password":"a,b","host":"c,d.example.com","version":3}}}`
		if err := json.Unmarshal([]byte(raw), &node); err != nil {
			t.Fatal(err)
		}
		got, _, err := SurgeNode(node)
		want := `SN = snell, sn.example.com, 443, psk=p, version=4, shadow-tls-password="a,b", shadow-tls-sni="c,d.example.com", shadow-tls-version=3`
		if err != nil || got != want {
			t.Fatalf("got %q (err=%v), want %q", got, err, want)
		}
	})

	t.Run("loon ss accepts obfs-local and uppercase plugin/mode", func(t *testing.T) {
		var node model.Node
		raw := `{"name":"SS","type":"ss","server":"ss.example.com","port":443,"params":{"cipher":"aes-128-gcm","password":"pw","plugin":"OBFS-LOCAL","plugin-opts":{"mode":"TLS","host":"cdn.example.com"}}}`
		if err := json.Unmarshal([]byte(raw), &node); err != nil {
			t.Fatal(err)
		}
		got, err := LoonNode(node)
		want := `SS = Shadowsocks,ss.example.com,443,aes-128-gcm,"pw",obfs-name=tls,obfs-host=cdn.example.com,fast-open=false,udp=false`
		if err != nil || got != want {
			t.Fatalf("got %q (err=%v), want %q", got, err, want)
		}
	})
}

func TestClientRulesAutoAdaptFormat(t *testing.T) {
	raw := `{
		"profile_id": "default",
		"rule_library": [
			{"id": "lib_dom", "name": "google_domain", "url": "https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@meta/geo/geosite/google.list", "behavior": "domain", "source_type": "url", "enabled": true},
			{"id": "lib_ip", "name": "cn_ip", "url": "https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@meta/geo/geoip/cn.list", "behavior": "ipcidr", "source_type": "url", "enabled": true},
			{"id": "lib_yaml", "name": "yaml_set", "url": "https://example.com/set.yaml", "behavior": "classical", "format": "yaml", "source_type": "url", "enabled": true},
			{"id": "lib_cls", "name": "Custom_Direct", "content": "DOMAIN-SUFFIX,example.com", "behavior": "classical", "source_type": "content", "enabled": true}
		],
		"rule_configs": [
			{"id": "r1", "itemType": "ruleset", "library_rule_id": "lib_dom", "name": "google_domain", "url": "https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@meta/geo/geosite/google.list", "policy": "Proxy", "enabled": true},
			{"id": "r2", "itemType": "ruleset", "library_rule_id": "lib_ip", "name": "cn_ip", "url": "https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@meta/geo/geoip/cn.list", "policy": "DIRECT", "no_resolve": true, "enabled": true},
			{"id": "r3", "itemType": "ruleset", "library_rule_id": "lib_yaml", "name": "yaml_set", "url": "https://example.com/set.yaml", "policy": "Proxy", "enabled": true},
			{"id": "r4", "itemType": "ruleset", "library_rule_id": "lib_cls", "name": "Custom_Direct", "url": "/api/profiles/default/rule-library/content/lib_cls", "policy": "DIRECT", "enabled": true},
			{"id": "r5", "itemType": "ruleset", "library_rule_id": "lib_dom", "name": "google_domain_override", "behavior": "ipcidr", "policy": "Proxy", "enabled": true}
		]
	}`
	var doc struct {
		ProfileID   string                  `json:"profile_id"`
		RuleLibrary []model.RuleLibraryItem `json:"rule_library"`
		RuleConfigs []model.RuleConfig      `json:"rule_configs"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	cfg := &model.Config{
		ProfileID:   doc.ProfileID,
		RuleLibrary: doc.RuleLibrary,
		Profile:     &model.Profile{RuleConfigs: doc.RuleConfigs},
	}

	surge, err := SurgeRules(cfg, "https://panel.example.com")
	if err != nil {
		t.Fatal(err)
	}
	wantSurge := strings.Join([]string{
		"[Rule]",
		"RULE-SET,https://panel.example.com/api/profiles/default/rules/local/google_domain?target=surge,Proxy",
		"RULE-SET,https://panel.example.com/api/profiles/default/rules/local/cn_ip?target=surge,DIRECT,no-resolve",
		"RULE-SET,https://panel.example.com/api/profiles/default/rules/local/yaml_set?target=surge,Proxy",
		"RULE-SET,https://panel.example.com/api/profiles/default/rule-library/content/lib_cls,DIRECT",
		"RULE-SET,https://panel.example.com/api/profiles/default/rules/local/google_domain?target=surge&behavior=ipcidr,Proxy",
	}, "\n")
	if got := strings.Join(surge, "\n"); got != wantSurge {
		t.Fatalf("SurgeRules:\n got:\n%s\nwant:\n%s", got, wantSurge)
	}

	_, loonRemote, err := LoonRules(cfg, "https://panel.example.com")
	if err != nil {
		t.Fatal(err)
	}
	wantLoon := strings.Join([]string{
		"[Remote Rule]",
		"https://panel.example.com/api/profiles/default/rules/local/google_domain?target=loon,policy=Proxy,tag=google_domain,enabled=true",
		"https://panel.example.com/api/profiles/default/rules/local/cn_ip?target=loon,policy=DIRECT,tag=cn_ip,enabled=true",
		"https://panel.example.com/api/profiles/default/rules/local/yaml_set?target=loon,policy=Proxy,tag=yaml_set,enabled=true",
		"https://panel.example.com/api/profiles/default/rule-library/content/lib_cls,policy=DIRECT,tag=Custom_Direct,enabled=true",
		"https://panel.example.com/api/profiles/default/rules/local/google_domain?target=loon&behavior=ipcidr,policy=Proxy,tag=google_domain_override,enabled=true",
	}, "\n")
	if got := strings.Join(loonRemote, "\n"); got != wantLoon {
		t.Fatalf("LoonRules:\n got:\n%s\nwant:\n%s", got, wantLoon)
	}
}
