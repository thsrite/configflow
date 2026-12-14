package oxidns

import (
	"strings"
	"testing"
)

func TestV17PluginValidation(t *testing.T) {
	tests := []struct {
		name, plugin, code, path string
	}{
		{"roundRobin", "type: load_balance, args: {executors: [{exec: branch}]}", "", ""},
		{"weighted", "type: load_balance, args: {strategy: weighted_random, executors: [{exec: branch, weight: 4294967295}]}", "", ""},
		{"random", "type: load_balance, args: {strategy: random, executors: [{exec: branch}]}", "", ""},
		{"empty", "type: load_balance, args: {executors: []}", "required", "executors"},
		{"badStrategy", "type: load_balance, args: {strategy: weighted, executors: [{exec: branch}]}", "enum", "strategy"},
		{"zero", "type: load_balance, args: {executors: [{exec: branch, weight: 0}]}", "range", "executors[0].weight"},
		{"overflow", "type: load_balance, args: {executors: [{exec: branch, weight: 4294967296}]}", "range", "executors[0].weight"},
		{"duplicate", "type: load_balance, args: {executors: [{exec: branch}, {exec: branch}]}", "duplicate-executor", "executors[1].exec"},
		{"missing", "type: load_balance, args: {executors: [{exec: missing}]}", "reference", "executors[0].exec"},
		{"expression", "type: load_balance, args: {executors: [{exec: $branch}]}", "format", "executors[0].exec"},
		{"matcher", "type: load_balance, args: {executors: [{exec: cnameCheck}]}", "reference-kind", "executors[0].exec"},
		{"cycle", "type: load_balance, args: {executors: [{exec: test}]}", "dependency-cycle", "executors[0].exec"},
		{"preserve", "type: edns_filter", "", ""},
		{"strip", "type: edns_filter, args: {policy: strip, allowlist: [0, 8, 65535], denylist: [15], restore_request: false}", "", ""},
		{"unknown", "type: edns_filter, args: {policy: strip_unknown}", "", ""},
		{"policy", "type: edns_filter, args: {policy: drop}", "enum", "policy"},
		{"allowlist", "type: edns_filter, args: {allowlist: [-1]}", "range", "allowlist[0]"},
		{"denylist", "type: edns_filter, args: {denylist: [65536]}", "range", "denylist[0]"},
		{"restore", "type: edns_filter, args: {restore_request: 1}", "type", "restore_request"},
		{"standard", "type: hosts, args: {format: standard, entries: ['# note', '::1 local alias # note', '192.0.2.1 local']}", "", ""},
		{"standardMissingName", "type: hosts, args: {format: standard, entries: ['::1 # note']}", "rule", "entries[0]"},
		{"standardMismatch", "type: hosts, args: {format: standard, entries: ['example.org 192.0.2.1']}", "rule", "entries[0]"},
		{"legacy", "type: hosts, args: {entries: ['domain:example.org 192.0.2.1 ::1']}", "", ""},
		{"legacyMismatch", "type: hosts, args: {format: oxidns, entries: ['::1 example.org']}", "ip", "entries[0]"},
		{"cnameAndECS", "type: sequence, args: [{matches: [has_cname, '!has_cname', $cnameCheck], exec: ecs_handler}, {exec: ecs_handler 192.0.2.1/ignored}, {exec: 'ecs_handler 2001:db8::1/56'}]", "", ""},
		{"cnameParam", "type: sequence, args: [{matches: has_cname a, exec: accept}]", "quick-setup", "[0].matches"},
		{"invalidECS", "type: sequence, args: [{exec: ecs_handler bad/24}]", "quick-setup", "[0].exec"},
		{"emptyECS", "type: sequence, args: [{exec: ecs_handler /24}]", "quick-setup", "[0].exec"},
		{"zoneECS", "type: sequence, args: [{exec: 'ecs_handler fe80::1%eth0'}]", "quick-setup", "[0].exec"},
		{"inlineFilter", "type: sequence, args: [{exec: edns_filter}]", "quick-setup", "[0].exec"},
		{"inlineBalance", "type: sequence, args: [{exec: load_balance}]", "quick-setup", "[0].exec"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text := "plugins: [{tag: branch, type: sequence, args: [{exec: return}]}, {tag: cnameCheck, type: has_cname}, {tag: test, " + tt.plugin + "}]"
			doc, err := LoadNativeYAML(text, NativeLabel)
			if err != nil {
				t.Fatal(err)
			}
			issues := ValidateNativeConfig(doc)
			if tt.code == "" && len(issues) == 0 {
				return
			}
			path := "plugins[2].args." + tt.path
			if strings.HasPrefix(tt.path, "[") {
				path = "plugins[2].args" + tt.path
			}
			if len(issues) != 1 || issues[0].Code != tt.code || issues[0].Path.dotted() != path || issues[0].Severity != "error" {
				t.Fatalf("want %s at %s, got %+v", tt.code, path, issues)
			}
		})
	}
}

func TestV17TemplateAndCommonSettings(t *testing.T) {
	settings := M("fallback_dns", "udp://192.0.2.1",
		"dynamic_domain_set", M("enabled", true, "learn", true, "learn_args", M("rule_kind", "registrable_domain")),
		"ros_route", M("enabled", true, "args", M("address", "192.0.2.2:8728", "username", "test", "password", "example",
			"routing_table", "test", "gateway4", "192.0.2.3", "scope", 255, "target_scope", 0)))
	p := emptyProfile()
	prior, err := PrepareEditor(settings, p, "")
	if err != nil {
		t.Fatal(err)
	}
	view, err := ReadCommonSettings(prior, p, "")
	if err != nil || !equal(get(view.Values, "fallback_threshold"), I(500)) {
		t.Fatalf("default threshold: %v %v", err, get(view.Values, "fallback_threshold"))
	}
	set(settings, "fallback_threshold", I(0))
	v, err := ValidateSettings(settings, p, "")
	if err != nil || !v.Valid || v.SchemaVersion != "1.7.1" {
		t.Fatalf("validation: %+v %v", v, err)
	}
	view, err = ReadCommonSettings(settings, p, "")
	if err != nil || !equal(get(view.Values, "fallback_threshold"), I(0)) ||
		!equal(at(view.Values, "dynamic_domain_set", "learn_args", "rule_kind"), S("registrable_domain")) ||
		!equal(at(view.Values, "ros_route", "args", "scope"), I(255)) || !equal(at(view.Values, "ros_route", "args", "target_scope"), I(0)) {
		t.Fatalf("read: %v %s", err, ToJSON(view.Values))
	}
	applied, err := ApplyCommonSettings(prior, M("ros_route.args.scope", nil, "ros_route.args.target_scope", 255, "fallback_threshold", 0), p, "")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := NativeDocument(applied.Settings, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	plugins := pluginMap(doc)
	args := get(plugins["ros_route"], "args")
	if has(args, "scope") || !equal(get(args, "target_scope"), I(255)) || !equal(at(plugins["fallback"], "args", "threshold"), I(0)) {
		t.Fatalf("write: %s", ToJSON(doc))
	}
	for _, test := range []struct {
		key   string
		value int
	}{{"scope", 0}, {"scope", 256}, {"target_scope", -1}, {"target_scope", 256}} {
		bad := clone(settings)
		set(at(bad, "ros_route", "args"), test.key, I(int64(test.value)))
		if _, err := NormalizeSettings(bad, false); err == nil {
			t.Errorf("template accepted %s=%d", test.key, test.value)
		}
		if _, err := ApplyCommonSettings(prior, M("ros_route.args."+test.key, test.value), p, ""); err == nil {
			t.Errorf("common settings accepted %s=%d", test.key, test.value)
		}
	}
}

func TestV17LoadBalanceRename(t *testing.T) {
	const yaml = `plugins:
  - {tag: branch, type: edns_filter}
  - {tag: pool, type: load_balance, args: {executors: [{exec: branch, weight: 7}]}}
  - {tag: sequence_main, type: sequence, args: [{exec: $pool}]}
`
	settings := M("config_mode", "native", "native_config", yaml)
	draft, err := PrepareNativeDraft(settings, strings.Replace(yaml, "tag: branch", "tag: renamed", 1), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	applied, err := draft.Apply(NativeApplyOptions{Renames: []NativeRename{{From: "branch", To: "renamed"}}})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := NativeDocument(applied.Settings, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if targets := at(pluginMap(doc)["pool"], "args", "executors"); !equal(targets, L(M("exec", "renamed", "weight", 7))) {
		t.Fatalf("unexpected targets %s", ToJSON(targets))
	}
}

func TestV17StandardHostsFiles(t *testing.T) {
	const yaml = `plugins:
  - {tag: custom_hosts, type: hosts, args: {format: standard, files: [./rules/custom_hosts.txt]}}
  - {tag: sequence_main, type: sequence, args: [{exec: $custom_hosts}, {matches: [has_resp], exec: accept}]}
`
	const text = "192.0.2.1 local alias # note\r\n::1 local\r\n"
	p := emptyProfile()
	settings := M("config_mode", "native", "native_config", yaml)
	applied, err := ApplyCommonSettings(settings, M("custom_hosts", text), p, "")
	if err != nil || !equal(get(applied.View.Values, "custom_hosts_format"), S("standard")) {
		t.Fatalf("common format: %v", err)
	}
	p.settings = applied.Settings
	files, err := CustomFiles(p)
	if err != nil || len(files) != 1 || string(files[0].Content) != text {
		t.Fatalf("standard: %v %v", files, err)
	}
	if _, err := ApplyCommonSettings(settings, M("custom_hosts", "local ::1"), p, ""); err == nil {
		t.Error("accepted native rule as standard")
	}
	p.settings = M("custom_hosts", "192.0.2.1 local alias")
	files, err = CustomFiles(p)
	if err != nil || len(files) != 1 || string(files[0].Content) != "local 192.0.2.1\nalias 192.0.2.1" {
		t.Fatalf("legacy: %v %v", files, err)
	}
}

func TestV17RecorderDraftRequiresPositiveMemoryTailAtPublication(t *testing.T) {
	p := emptyProfile()
	p.settings = M("query_recorder", M("enabled", true, "args", M("memory_tail", 0)))
	draft, err := PrepareEditor(p.settings, p, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Generate(p, ""); err == nil || !strings.Contains(err.Error(), "memory_tail") {
		t.Fatalf("template publication: %v", err)
	}
	p.settings = draft
	if _, err := Generate(p, ""); err == nil || !strings.Contains(err.Error(), "memory_tail") {
		t.Fatalf("native publication: %v", err)
	}
}
