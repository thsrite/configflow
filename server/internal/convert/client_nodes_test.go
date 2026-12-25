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
