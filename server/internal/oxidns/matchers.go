package oxidns

import (
	"fmt"
	"strings"
)

// MatcherInfo describes a recorded condition without exposing the deployment
// YAML, inline domain lists or arbitrary executor arguments.
type MatcherInfo struct {
	Kind      string   `json:"kind"`
	Negated   bool     `json:"negated,omitempty"`
	RuleNames []string `json:"rule_names,omitempty"`
	Values    []string `json:"values,omitempty"`
	Inline    int      `json:"inline,omitempty"`
	Files     int      `json:"files,omitempty"`
	Action    string   `json:"action,omitempty"`
}

// MatcherDetails reconstructs OxiDNS quick matcher tags from the delivered
// sequence positions. Even steps without matches occupy a rule index.
func MatcherDetails(document *Node, wanted map[string]bool, names map[string]string) map[string]MatcherInfo {
	plugins := map[string]*Node{}
	for _, plugin := range items(get(document, "plugins")) {
		if tag, ok := tagOf(plugin); ok {
			plugins[tag] = plugin
		}
	}
	result := map[string]MatcherInfo{}
	for sequence, plugin := range plugins {
		if str(get(plugin, "type")) != "sequence" {
			continue
		}
		for i, rule := range items(get(plugin, "args")) {
			matches := get(rule, "matches")
			conditions := items(matches)
			if isStr(matches) {
				conditions = []*Node{matches}
			}
			for j, condition := range conditions {
				expr, negated := strings.CutPrefix(strings.TrimSpace(str(condition)), "!")
				kind, args, _ := splitFirst(expr)
				tag, named := strings.CutPrefix(kind, "$")
				if !named {
					tag = fmt.Sprintf("qs.match.%s.%d.%d.%s", sequence, i, j, kind)
				}
				if !wanted[tag] {
					continue
				}
				values := splitTokens(args)
				if named {
					kind = str(get(plugins[tag], "type"))
					values = argTokens(get(plugins[tag], "args"))
				}
				info := MatcherInfo{Kind: kind, Negated: negated, Action: matcherAction(get(rule, "exec"), plugins)}
				// Named matchers aggregate all references. Only describe an
				// inverted condition or a single action if all uses agree.
				if prior, ok := result[tag]; ok {
					if prior.Action != info.Action || prior.Negated != info.Negated {
						info.Action = ""
					}
					info.Negated = prior.Negated && info.Negated
				}
				switch kind {
				case "qtype", "qclass", "rcode", "mark", "random":
					info.Values = values
				case "qname", "cname", "ptr_ip", "resp_ip", "client_ip", "question":
					info.describeLists(values, plugins, names)
				}
				result[tag] = info
			}
		}
	}
	return result
}

func (m *MatcherInfo) describeLists(values []string, plugins map[string]*Node, names map[string]string) {
	addFile := func(file string) {
		path := strings.TrimPrefix(file, "./")
		if name := names[path]; name != "" {
			m.RuleNames = append(m.RuleNames, name)
		} else if !ruleFileRE.MatchString(path) {
			m.Files++
		}
	}
	for _, value := range values {
		switch {
		case strings.HasPrefix(value, "$"):
			provider := plugins[value[1:]]
			args := get(provider, "args")
			for _, file := range items(get(args, "files")) {
				addFile(str(file))
			}
			m.Inline += len(items(get(args, "exps"))) + len(items(get(args, "ips")))
			switch kind := str(get(provider, "type")); kind {
			case "adguard_rule", "dynamic_domain_set", "geosite", "geoip":
				m.Values = append(m.Values, kind)
			}
		case strings.HasPrefix(value, "&"):
			addFile(value[1:])
		case m.Kind == "qname" && value == "full:"+WatchdogName:
			m.Values = append(m.Values, "watchdog")
		case m.Kind == "qname" || m.Kind == "cname":
			m.Inline++
		default:
			m.Values = append(m.Values, value)
		}
	}
}

func matcherAction(exec *Node, plugins map[string]*Node) string {
	for _, part := range []string{"domain", "ip"} {
		if route := parseExec(exec, part, plugins); route != "" && !isInvalid(route) {
			return route
		}
	}
	op, param, _ := splitFirst(str(exec))
	switch op {
	case "jump", "goto", "reject":
		return op + " " + strings.TrimSpace(param)
	case "black_hole":
		mode, _, _ := splitFirst(param)
		return "black_hole " + mode
	}
	if tag, ok := strings.CutPrefix(op, "$"); ok && str(get(plugins[tag], "type")) == "black_hole" {
		return "black_hole " + str(at(plugins[tag], "args", "mode"))
	}
	return op
}
