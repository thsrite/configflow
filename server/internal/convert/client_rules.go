package convert

import (
	"net/url"
	"slices"
	"strings"

	"configflow/internal/model"
	"configflow/internal/rulesetfmt"
)

func clientAdaptedRuleURL(rule model.RuleConfig, config *model.Config, base, address, format, target string) (string, bool) {
	if base == "" || format == "mrs" || config == nil {
		return "", false
	}
	index, err := rulesetfmt.LibraryIndex(rule, config.RuleLibrary)
	if err != nil || index < 0 {
		return "", false
	}
	lib := config.RuleLibrary[index]
	if !enabled(lib.Enabled) || strings.TrimSpace(lib.Name) == "" {
		return "", false
	}
	libBehavior := strings.ToLower(strings.TrimSpace(stringValue(lib.Behavior)))
	if libBehavior == "" {
		libBehavior = "domain"
	}
	ruleBehavior := strings.ToLower(strings.TrimSpace(stringValue(rule.Behavior)))
	behavior := libBehavior
	if ruleBehavior != "" {
		behavior = ruleBehavior
	}
	if behavior != "domain" && behavior != "ipcidr" && format != "yaml" {
		return "", false
	}
	query := "target=" + target
	if ruleBehavior != "" && ruleBehavior != libBehavior {
		query += "&behavior=" + url.QueryEscape(ruleBehavior)
	}
	if strings.EqualFold(strings.TrimSpace(stringValue(lib.SourceType)), "content") && strings.Contains(address, "/rule-library/content/") {
		sep := "?"
		if strings.Contains(address, "?") {
			sep = "&"
		}
		return address + sep + query, true
	}
	key := lib.Name
	if strings.Contains(key, "/") && strings.TrimSpace(lib.ID) != "" {
		key = lib.ID
	}
	prefix := strings.TrimRight(base, "/")
	if config.ProfileID != "" {
		return prefix + "/api/profiles/" + url.PathEscape(config.ProfileID) + "/rules/local/" + url.PathEscape(key) + "?" + query, true
	}
	return prefix + "/api/rules/local/" + url.PathEscape(key) + "?" + query, true
}

func clientRuleURL(rule model.RuleConfig, config *model.Config, base string) (address, original string) {
	address = stringValue(rule.URL)
	original = address
	for _, lib := range config.RuleLibrary {
		if enabled(lib.Enabled) && lib.Name == rule.Name {
			original = stringValue(lib.URL)
		}
	}
	if address == "" {
		address = original
	}
	if strings.HasPrefix(address, "/") && base != "" {
		address = base + address
	}
	return
}

// SurgeRules renders local and remotely hosted rules in stored order.
func SurgeRules(config *model.Config, base string) ([]string, error) {
	lines := []string{"[Rule]"}
	afterMatch := false
	for _, rule := range RulesForOutput(config) {
		if !enabled(rule.Enabled) || !libraryEnabled(rule.LibraryEnabled) {
			continue
		}
		if afterMatch {
			lines = append(lines, RuleComment(rule))
			continue
		}
		policy := stringValue(rule.Policy)
		switch rule.ItemType {
		case "rule":
			typ, value := rule.RuleType, stringValue(rule.Value)
			switch {
			case typ == "MATCH":
				lines = append(lines, "FINAL,"+policy)
				afterMatch = true
			case typ == "RULE-SET":
				lines = append(lines, "RULE-SET,"+value+","+policy)
			case HasPortList(typ, value):
				lines = append(lines, msgSurgePortList+typ+","+value+","+policy)
			case slices.Contains(LogicTypes, typ):
				value = strings.ReplaceAll(value, "),(", "), (")
				for _, pair := range surgeRuleTypeMap {
					value = strings.ReplaceAll(value, pair[0], pair[1])
				}
				_, value = NetworkAsProtocol(typ, value)
				lines = append(lines, typ+","+value+","+policy)
			default:
				typ, value = NetworkAsProtocol(typ, value)
				for _, pair := range surgeRuleTypeMap {
					if typ == pair[0] {
						typ = pair[1]
						break
					}
				}
				line := typ + "," + value + "," + policy
				if clientFlag(rule.NoResolve) {
					line += ",no-resolve"
				}
				lines = append(lines, line)
			}
		case "ruleset":
			if rule.Policy == nil {
				policy = "Proxy"
			}
			address, original := clientRuleURL(rule, config, base)
			var options []string
			if clientFlag(rule.NoResolve) {
				options = append(options, "no-resolve")
			}
			format, err := RuleFormat(rule, config, original)
			if err != nil {
				return nil, err
			}
			if adaptedURL, ok := clientAdaptedRuleURL(rule, config, base, address, format, "surge"); ok {
				address = adaptedURL
			} else if format == "yaml" {
				options = append(options, "rule-set-format=yaml")
			}
			line := "RULE-SET," + address + "," + policy
			if len(options) > 0 {
				line += "," + strings.Join(options, ",")
			}
			lines = append(lines, line)
		}
	}
	return lines, nil
}

// LoonRules renders local rules and remote rule subscriptions separately.
func LoonRules(config *model.Config, base string) ([]string, []string, error) {
	lines, remote := []string{"[Rule]"}, []string{"[Remote Rule]"}
	final := ""
	for _, rule := range RulesForOutput(config) {
		if !enabled(rule.Enabled) || !libraryEnabled(rule.LibraryEnabled) {
			continue
		}
		if final != "" {
			if rule.ItemType == "ruleset" {
				remote = append(remote, RuleComment(rule))
			} else {
				lines = append(lines, RuleComment(rule))
			}
			continue
		}
		policy := stringValue(rule.Policy)
		switch rule.ItemType {
		case "rule":
			typ, value := rule.RuleType, stringValue(rule.Value)
			if typ == "MATCH" {
				final = "FINAL," + policy
				continue
			}
			if HasPortList(typ, value) {
				lines = append(lines, msgLoonPortList+typ+","+value+","+policy)
				continue
			}
			typ, value = NetworkAsProtocol(typ, value)
			if slices.Contains(LogicTypes, typ) {
				for _, pair := range loonRuleTypeMap {
					value = strings.ReplaceAll(value, pair[0], pair[1])
				}
				line := typ + "," + value + "," + policy
				unsupported := false
				for _, sub := range loonSubTypeRe.FindAllStringSubmatch(value, -1) {
					if !slices.Contains(LoonRuleTypes, sub[1]) {
						unsupported = true
					}
				}
				if unsupported {
					line = msgLoonRuleType + line
				}
				lines = append(lines, line)
				continue
			}
			for _, pair := range loonRuleTypeMap {
				if typ == pair[0] {
					typ = pair[1]
					break
				}
			}
			line := typ + "," + value + "," + policy
			if clientFlag(rule.NoResolve) {
				line += ",no-resolve"
			}
			if !slices.Contains(LoonRuleTypes, typ) {
				line = msgLoonRuleType + line
			}
			lines = append(lines, line)
		case "ruleset":
			if rule.Policy == nil {
				policy = "Proxy"
			}
			address, original := clientRuleURL(rule, config, base)
			if original == "" {
				original = address
			}
			format, err := RuleFormat(rule, config, original)
			if err != nil {
				return nil, nil, err
			}
			if adaptedURL, ok := clientAdaptedRuleURL(rule, config, base, address, format, "loon"); ok {
				address = adaptedURL
			} else if address == "" {
				continue
			} else if format == "yaml" || format == "mrs" {
				remote = append(remote, msgLoonRuleFormat+rule.Name+" "+address)
				continue
			} else {
				address = loonRulesetURL(address)
			}
			tag := clientSanitizeName(rule.Name)
			if tag == "" {
				tag = "rule"
			}
			remote = append(remote, address+",policy="+policy+",tag="+tag+",enabled=true")
		}
	}
	if final != "" {
		lines = append(lines, final)
	}
	return lines, remote, nil
}
