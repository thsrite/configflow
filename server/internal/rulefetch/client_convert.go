package rulefetch

import (
	"fmt"
	"net/netip"
	"strings"

	"gopkg.in/yaml.v3"

	"configflow/internal/rulesetfmt"
	"configflow/internal/yamlx"
)

// ConvertRulesetForClient converts a cached/inline Mihomo rule-set (domain,
// ipcidr, or classical; text or YAML) into Surge or Loon compatible line
// syntax. Binary MRS sources are returned unchanged.
func ConvertRulesetForClient(content, behavior, ruleFormat, target string) (string, error) {
	target = strings.ToLower(strings.TrimSpace(target))
	if target != "surge" && target != "loon" {
		return content, nil
	}
	if ruleFormat == "mrs" {
		return content, nil
	}
	if behavior == "" {
		behavior = "domain"
	}
	key := dataDigest([]byte(content)) + "\x00" + behavior + "\x00" + ruleFormat + "\x00client:" + target
	if cached, ok := normalizedCache.Get(key); ok {
		return cached.(normalized).content, nil
	}
	converted, err := convertRulesetForClient(content, behavior, ruleFormat, target)
	if err != nil {
		return "", err
	}
	if len(converted) <= normalizedCacheMaxItemLen {
		normalizedCache.Put(key, normalized{content: converted}, len(converted))
	}
	return converted, nil
}

func convertRulesetForClient(content, behavior, ruleFormat, target string) (string, error) {
	content = strings.TrimPrefix(content, "\uFEFF")
	isYAML := ruleFormat == "yaml" || (ruleFormat != "text" && rulesetfmt.HasYAMLPayload(content))
	var rawEntries []string
	if isYAML {
		var err error
		rawEntries, err = extractYAMLPayloadEntries(content)
		if err != nil {
			return "", err
		}
	} else {
		content = replaceLoneCR(content, textLineBreaks)
		rawEntries = RuleLines(content)
	}

	var out []string
	for _, raw := range rawEntries {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "//") {
			continue
		}
		var emitted string
		switch behavior {
		case "domain":
			emitted = convertDomainEntryForClient(line, target)
		case "ipcidr":
			emitted = convertIPCIDREntryForClient(line, target)
		case "classical":
			emitted = convertClassicalEntryForClient(line, target)
		default:
			emitted = convertDomainEntryForClient(line, target)
		}
		if emitted != "" {
			out = append(out, emitted)
		}
	}
	if len(out) == 0 {
		return "", nil
	}
	return strings.Join(out, "\n") + "\n", nil
}

func extractYAMLPayloadEntries(content string) ([]string, error) {
	content = replaceLoneCR(content, crOnly)
	root, err := yamlx.Parse([]byte(content))
	if err != nil {
		return nil, fmt.Errorf("parse yaml ruleset: %w", err)
	}
	pairs := payloadPairs(root)
	if len(pairs) == 0 {
		return nil, nil
	}
	seq := yamlx.Resolve(pairs[0][1])
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return nil, nil
	}
	entries := make([]string, 0, len(seq.Content))
	for _, item := range seq.Content {
		resolved := yamlx.Resolve(item)
		if resolved != nil && resolved.Kind == yaml.ScalarNode && resolved.ShortTag() != "!!null" {
			entries = append(entries, resolved.Value)
		}
	}
	return entries, nil
}

func stripOptionalQuotes(s string) string {
	if len(s) >= 2 && ((s[0] == '\'' && s[len(s)-1] == '\'') || (s[0] == '"' && s[len(s)-1] == '"')) {
		return strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

func convertDomainEntryForClient(line, target string) string {
	line = stripOptionalQuotes(line)
	if line == "" {
		return ""
	}
	if head, _, ok := strings.Cut(line, ","); ok {
		ruleType := strings.ToUpper(strings.TrimSpace(head))
		switch ruleType {
		case "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD":
			return line
		case "DOMAIN-WILDCARD", "DOMAIN-REGEX":
			if target == "surge" {
				return line
			}
			return ""
		}
	}
	if strings.HasPrefix(line, "+.") || strings.HasPrefix(line, ".") {
		suffix := strings.TrimPrefix(strings.TrimPrefix(line, "+."), ".")
		if suffix == "" {
			return ""
		}
		if strings.ContainsAny(suffix, "*?") {
			if target == "surge" {
				return "DOMAIN-WILDCARD,*." + suffix
			}
			return ""
		}
		return "DOMAIN-SUFFIX," + suffix
	}
	if strings.HasPrefix(line, "*.") {
		rest := strings.TrimPrefix(line, "*.")
		if rest == "" {
			return ""
		}
		if target == "surge" {
			return "DOMAIN-WILDCARD," + line
		}
		// Loon [Remote Rule] has no DOMAIN-WILDCARD; map single-level *.domain
		// patterns (such as fakeip-filter entries) to DOMAIN-SUFFIX.
		if !strings.ContainsAny(rest, "*?") {
			return "DOMAIN-SUFFIX," + rest
		}
		return ""
	}
	if strings.ContainsAny(line, "*?") {
		if target == "surge" {
			return "DOMAIN-WILDCARD," + line
		}
		return ""
	}
	return "DOMAIN," + line
}

func convertIPCIDREntryForClient(line, target string) string {
	line = stripOptionalQuotes(line)
	if line == "" {
		return ""
	}
	if head, _, ok := strings.Cut(line, ","); ok {
		ruleType := strings.ToUpper(strings.TrimSpace(head))
		if ruleType == "IP-CIDR" || ruleType == "IP-CIDR6" {
			if target == "loon" && !strings.Contains(strings.ToLower(line), "no-resolve") {
				return line + ",no-resolve"
			}
			return line
		}
		return ""
	}
	var kind, cidr string
	if prefix, err := netip.ParsePrefix(line); err == nil {
		if prefix.Addr().Is6() {
			kind = "IP-CIDR6"
		} else {
			kind = "IP-CIDR"
		}
		cidr = prefix.String()
	} else if addr, err := netip.ParseAddr(line); err == nil {
		if addr.Is6() {
			kind = "IP-CIDR6"
			cidr = addr.String() + "/128"
		} else {
			kind = "IP-CIDR"
			cidr = addr.String() + "/32"
		}
	} else {
		return ""
	}
	if target == "loon" {
		return kind + "," + cidr + ",no-resolve"
	}
	return kind + "," + cidr
}

var loonClassicalRuleTypes = map[string]bool{
	"DOMAIN":         true,
	"DOMAIN-SUFFIX":  true,
	"DOMAIN-KEYWORD": true,
	"IP-CIDR":        true,
	"IP-CIDR6":       true,
	"GEOIP":          true,
	"IP-ASN":         true,
	"SRC-PORT":       true,
	"DEST-PORT":      true,
	"URL-REGEX":      true,
	"USER-AGENT":     true,
	"PROTOCOL":       true,
	"AND":            true,
	"OR":             true,
	"NOT":            true,
}

func convertClassicalEntryForClient(line, target string) string {
	line = stripOptionalQuotes(line)
	head, rest, ok := strings.Cut(line, ",")
	if !ok {
		return ""
	}
	ruleType := strings.ToUpper(strings.TrimSpace(head))
	switch ruleType {
	case "DST-PORT":
		ruleType = "DEST-PORT"
	case "SRC-IP-CIDR":
		if target == "surge" {
			ruleType = "SRC-IP"
		} else {
			return ""
		}
	}
	if target == "loon" && !loonClassicalRuleTypes[ruleType] {
		return ""
	}
	return ruleType + "," + rest
}
