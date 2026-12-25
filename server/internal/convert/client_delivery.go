package convert

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"configflow/internal/model"
	"configflow/internal/yamlx"
)

// ClientNodeDecoder is the temporary N8-9 substore projection, not a second parser.
type ClientNodeDecoder func([]*yamlx.Node) ([]model.Node, error)

// ClientNodeRenderer batch-renders ClashMeta proxy YAML nodes into Surge or
// Loon proxy lines (for example via Sub-Store with per-node caching).
//
// For each input index i:
//   - ok[i] == true && lines[i] != "": emit lines[i] directly.
//   - ok[i] == true && lines[i] == "": target client does not support proxy i (omit).
//   - ok[i] == false: renderer unavailable or failed; caller falls back to Go rendering.
type ClientNodeRenderer interface {
	RenderClientNodes(ctx context.Context, proxies []*yamlx.Node, target string) (lines []string, ok []bool)
}

// FormatClientProxyLine combines a sanitized node name and a Sub-Store rendered
// right-hand proxy specification into one Surge or Loon proxy line.
func FormatClientProxyLine(name, rhs, _ string) string {
	rhs = strings.TrimSpace(sanitizeClientField(rhs))
	if rhs == "" {
		return ""
	}
	cleanName := clientSanitizeName(name)
	if cleanName == "" {
		cleanName = "Unnamed"
	}
	return cleanName + " = " + rhs
}

// ClientProxyText renders subscription responses for Surge or Loon using Go renderers.
func ClientProxyText(proxies []*yamlx.Node, decode ClientNodeDecoder, target string) (string, error) {
	return ClientProxyTextWithRenderer(context.Background(), proxies, decode, target, nil)
}

// ClientProxyTextWithRenderer renders subscription or aggregation responses for
// Surge or Loon, preferring renderer (e.g. Sub-Store cached output) and falling
// back seamlessly to Go SurgeNode/LoonNode on unavailability or error.
func ClientProxyTextWithRenderer(ctx context.Context, proxies []*yamlx.Node, decode ClientNodeDecoder, target string, renderer ClientNodeRenderer) (string, error) {
	for _, proxy := range proxies {
		if proxy == nil {
			return "", fmt.Errorf("%s", msgClientProxyObject)
		}
		if proxy.Kind == yaml.AliasNode {
			data, err := yamlx.ToJSON(proxy)
			if err != nil {
				return "", err
			}
			if data = bytes.TrimSpace(data); len(data) == 0 || data[0] != '{' {
				return "", fmt.Errorf("%s", msgClientProxyObject)
			}
		} else if proxy.Kind != yaml.MappingNode {
			return "", fmt.Errorf("%s", msgClientProxyObject)
		}
		if dialer := yamlx.Get(proxy, "dialer-proxy"); dialer != nil && !nullNode(dialer) {
			if target == "surge" {
				return "", dialerError(msgSurgeDeliveryDialer)
			}
			return "", dialerError(msgLoonDeliveryDialer)
		}
	}
	if decode == nil {
		return "", &HookMissingError{Hook: "proxies_to_nodes", Provider: "substore"}
	}
	// A proxy whose type or server is not text is skipped like any failing
	// node (Python failed on it); the typed node would read it as empty.
	valid := make([]*yamlx.Node, 0, len(proxies))
	for _, proxy := range proxies {
		name := ""
		if value := yamlx.Get(proxy, "name"); value != nil {
			name = value.Value
		}
		if err := parsedNodeText(proxy, name, "type", "server"); err != nil {
			if target == "surge" {
				surgeLog.Warningf(msgSurgeNodeFailure, name, err)
			} else {
				loonLog.Warningf(msgLoonNodeFailure, name, err)
			}
			continue
		}
		valid = append(valid, proxy)
	}
	nodes, err := decode(valid)
	if err != nil {
		return "", err
	}
	var subLines []string
	var subOK []bool
	if renderer != nil && len(valid) > 0 {
		subLines, subOK = renderer.RenderClientNodes(ctx, valid, target)
	}
	var lines []string
	for i, node := range nodes {
		if i < len(subOK) && subOK[i] {
			if i < len(subLines) && subLines[i] != "" {
				lines = append(lines, subLines[i])
			}
			continue
		}
		var line, section string
		if target == "surge" {
			line, section, err = SurgeNode(node)
		} else {
			line, err = LoonNode(node)
		}
		if err != nil {
			if target == "surge" {
				surgeLog.Warningf(msgSurgeNodeFailure, node.Name, err)
			} else {
				loonLog.Warningf(msgLoonNodeFailure, node.Name, err)
			}
			continue
		}
		if line != "" && section == "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n"), nil
}
