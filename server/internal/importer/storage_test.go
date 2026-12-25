package importer_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"configflow/internal/convert"
	"configflow/internal/importer"
	"configflow/internal/model"
	"configflow/internal/repo"
	"configflow/internal/testjson"
)

func TestSnellShadowTLSRoundTripThroughSurgeExporter(t *testing.T) {
	line := "Node = snell, example.com, 443, psk=p, version=5, reuse=true, shadow-tls-password=shadow, shadow-tls-sni=tls.example.com, shadow-tls-version=3"
	plan, err := importer.Parse("surge", "[Proxy]\n"+line+"\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Proxies) != 1 {
		t.Fatal("node missing")
	}
	proxy := plan.Proxies[0]
	fields := map[string]json.RawMessage{}
	for key, value := range proxy.Options {
		fields[key] = value
	}
	fields["name"], _ = json.Marshal(proxy.Name)
	fields["type"], _ = json.Marshal(proxy.Type)
	fields["server"] = proxy.Server
	fields["port"] = proxy.Port
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	proxyString := string(raw)
	actual, _, err := convert.SurgeNode(model.Node{Name: proxy.Name, ProxyString: &proxyString})
	if err != nil {
		t.Fatal(err)
	}
	if actual != line {
		t.Fatalf("round trip: %s", actual)
	}
}

func TestShadowsocksPluginRoundTripThroughSurgeExporter(t *testing.T) {
	tests := []struct {
		name string
		line string
	}{
		{
			name: "obfs http",
			line: "Node = ss, example.com, 10012, encrypt-method=aes-128-gcm, password=secret, obfs=http, obfs-host=cdn.example.com",
		},
		{
			name: "obfs tls with udp",
			line: "Node = ss, example.com, 443, encrypt-method=aes-256-gcm, password=secret, udp-relay=true, obfs=tls, obfs-host=tls.example.com",
		},
		{
			name: "shadow-tls",
			line: "Node = ss, example.com, 443, encrypt-method=aes-128-gcm, password=secret, shadow-tls-password=shadow, shadow-tls-sni=tls.example.com, shadow-tls-version=3",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan, err := importer.Parse("surge", "[Proxy]\n"+tt.line+"\n")
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.Proxies) != 1 {
				t.Fatal("node missing")
			}
			proxy := plan.Proxies[0]
			fields := map[string]json.RawMessage{}
			for key, value := range proxy.Options {
				fields[key] = value
			}
			fields["name"], _ = json.Marshal(proxy.Name)
			fields["type"], _ = json.Marshal(proxy.Type)
			fields["server"] = proxy.Server
			fields["port"] = proxy.Port
			raw, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			proxyString := string(raw)
			actual, _, err := convert.SurgeNode(model.Node{Name: proxy.Name, ProxyString: &proxyString})
			if err != nil {
				t.Fatal(err)
			}
			if actual != tt.line {
				t.Fatalf("round trip\n got  %s\n want %s", actual, tt.line)
			}
		})
	}
}

func TestVMessRoundTripThroughSurgeExporter(t *testing.T) {
	tests := []struct {
		name string
		line string
	}{
		{
			name: "ws without tls",
			line: "Node = vmess, vmess.example.com, 37373, username=95539ccd-07c2-4a5c-91ef-a4d9f5cd69d9, ws=true, ws-path=/speedtest, ws-headers=Host:speedtest.cn, vmess-aead=true",
		},
		{
			name: "ws with tls sni skip-cert-verify and cipher",
			line: "Node = vmess, vmess.example.com, 8443, username=c00d2b9b-5681-4905-975f-a3e1218b73a9, encrypt-method=aes-128-gcm, tls=true, sni=vmess.example.com, skip-cert-verify=true, ws=true, ws-path=/home, ws-headers=Host:vmess.example.com, udp-relay=true, vmess-aead=true",
		},
		{
			name: "chacha20-ietf-poly1305 round trip",
			line: "Node = vmess, vmess.example.com, 443, username=c00d2b9b-5681-4905-975f-a3e1218b73a9, encrypt-method=chacha20-ietf-poly1305, tls=true, sni=vmess.example.com, vmess-aead=true",
		},
		{
			name: "trojan ws round trip",
			line: "Node = trojan, tj.example.com, 443, password=pw, sni=tj.example.com, skip-cert-verify=true, ws=true, ws-path=/ws, ws-headers=Host:cdn.example.com, udp-relay=true",
		},
		{
			name: "hysteria2 bandwidth port-hopping and salamander round trip",
			line: "Node = hysteria2, hy.example.com, 443, password=pw, sni=hy.example.com, skip-cert-verify=true, download-bandwidth=200, port-hopping=1000-2000;3000, salamander-password=obfspw, udp-relay=true",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan, err := importer.Parse("surge", "[Proxy]\n"+tt.line+"\n")
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.Proxies) != 1 {
				t.Fatal("node missing")
			}
			proxy := plan.Proxies[0]
			fields := map[string]json.RawMessage{}
			for key, value := range proxy.Options {
				fields[key] = value
			}
			fields["name"], _ = json.Marshal(proxy.Name)
			fields["type"], _ = json.Marshal(proxy.Type)
			fields["server"] = proxy.Server
			fields["port"] = proxy.Port
			raw, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			proxyString := string(raw)
			actual, _, err := convert.SurgeNode(model.Node{Name: proxy.Name, ProxyString: &proxyString})
			if err != nil {
				t.Fatal(err)
			}
			if actual != tt.line {
				t.Fatalf("round trip\n got  %s\n want %s", actual, tt.line)
			}
		})
	}
}
func TestNativeImportsCommitThroughRepositoryAndPreserveExistingFields(t *testing.T) {
	file, err := os.Open("testdata/corpus.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scan := bufio.NewScanner(file)
	scan.Buffer(make([]byte, 65536), 4<<20)
	for scan.Scan() {
		var row corpusRow
		if json.Unmarshal(scan.Bytes(), &row) != nil || !strings.HasPrefix(row.Name, "original-") {
			continue
		}
		t.Run(row.Client, func(t *testing.T) {
			r, err := repo.Open(t.TempDir(), repo.Options{})
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			rawShared, err := json.Marshal(row.Shared)
			if err != nil {
				t.Fatal(err)
			}
			var sharedMap map[string]any
			if err := json.Unmarshal(rawShared, &sharedMap); err != nil {
				t.Fatal(err)
			}
			if nodes, ok := sharedMap["nodes"].([]any); ok {
				for _, item := range nodes {
					item.(map[string]any)["future_field"] = map[string]any{"keep": true}
				}
			}
			shared := testjson.Decode[model.Shared](t, sharedMap)
			if _, err := r.SaveSharedRecord(ctx, &shared, nil); err != nil {
				t.Fatal(err)
			}
			plan, err := importer.Parse(row.Client, row.Content)
			if err != nil {
				t.Fatal(err)
			}
			counter := 0
			_, err = r.ImportClientProfileRecord(ctx, repo.ProfileCreation{ID: "imported", Name: "Imported"}, func(_ context.Context, current *model.Shared) (*repo.ClientProfileImport, error) {
				data, err := json.Marshal(current)
				if err != nil {
					return nil, err
				}
				var existing importer.Shared
				if err := json.Unmarshal(data, &existing); err != nil {
					return nil, err
				}
				built, err := importer.Build(plan, existing, importer.BuildOptions{DefaultSubscriptionIDs: row.Defaults, NewID: func(prefix string) (string, error) { counter++; return fmt.Sprintf("%s_%012x", prefix, counter), nil }})
				if err != nil {
					return nil, err
				}
				decoded := testjson.Decode[repo.ClientProfileImport](t, built)
				return &decoded, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			after, err := r.Shared(ctx)
			if err != nil {
				t.Fatal(err)
			}
			nodeRaw, err := json.Marshal(after.Nodes[0])
			if err != nil {
				t.Fatal(err)
			}
			parsedNode, err := testjson.Parse(nodeRaw)
			if err != nil {
				t.Fatal(err)
			}
			if keep, _ := testjson.Path(parsedNode, "future_field", "keep"); keep != true {
				t.Fatal("existing node fields lost")
			}
			profile, err := r.Profile(ctx, "imported")
			if err != nil {
				t.Fatal(err)
			}
			if len(profile.ProxyGroups) == 0 {
				t.Fatal("profile groups not committed")
			}
			before, err := r.ExportAllJSON(ctx, false)
			if err != nil {
				t.Fatal(err)
			}
			_, err = r.ImportClientProfileRecord(ctx, repo.ProfileCreation{ID: "broken", Name: "Broken"}, func(_ context.Context, _ *model.Shared) (*repo.ClientProfileImport, error) {
				decoded := testjson.Decode[repo.ClientProfileImport](t, map[string]any{
					"shared":  map[string]any{"nodes": []any{map[string]any{"id": "bad", "name": "bad", "type": "http", "enabled": true}}},
					"profile": map[string]any{"proxy_groups": []any{map[string]any{"id": "bad-group", "name": "DIRECT", "type": "select"}}},
				})
				return &decoded, nil
			})
			if err == nil {
				t.Fatal("invalid import committed")
			}
			afterDocument, err := r.ExportAllJSON(ctx, false)
			if err != nil {
				t.Fatal(err)
			}
			if !testjson.Equal(before, afterDocument) {
				t.Fatal("failed validation partially wrote resources")
			}
		})
	}
	if err := scan.Err(); err != nil {
		t.Fatal(err)
	}
}
