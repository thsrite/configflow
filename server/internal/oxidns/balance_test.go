package oxidns

import (
	"strings"
	"testing"
)

const balancedUpstreams = `- addr: https://example.com/dns-query
  dial_addr: 192.0.2.1
  enable_http3: true
  tag: encrypted
- addr: udp://192.0.2.2:53
  so_mark: 7
`

func applyBalance(t *testing.T, settings, changes *Node) Applied {
	t.Helper()
	applied, err := ApplyCommonSettings(settings, changes, emptyProfile(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := generate(applied.Settings, emptyProfile(), ""); err != nil {
		t.Fatal(err)
	}
	return applied
}

func TestCommonBalanceGroups(t *testing.T) {
	initial := M("local_dns", balancedUpstreams, "local_concurrent", 7,
		"remote_dns", balancedUpstreams, "fallback_dns", balancedUpstreams)
	prior, err := PrepareEditor(initial, emptyProfile(), "")
	if err != nil {
		t.Fatal(err)
	}
	changes := M("local_strategy", "weighted_random", "local_weights", L(2, 5),
		"remote_strategy", "random", "fallback_strategy", "round_robin")
	applied := applyBalance(t, prior, changes)
	document, err := NativeDocument(applied.Settings, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	plugins := pluginMap(document)
	if err := checkMain(document, plugins); err != nil {
		t.Fatal(err)
	}
	reloaded, err := ReadCommonSettings(applied.Settings, emptyProfile(), "")
	if err != nil {
		t.Fatal(err)
	}
	revert := M()
	for _, source := range UpstreamSources {
		tag := sourceTags[source]
		strategy := get(changes, source+"_strategy")
		group := plugins[tag]
		if !isOneOf(get(group, "type"), "load_balance") || !equal(at(group, "args", "strategy"), strategy) ||
			!equal(get(reloaded.Values, source+"_strategy"), strategy) || !reloaded.Capabilities[source+"_dns"].Editable {
			t.Fatalf("invalid %s: %s", tag, ToJSON(group))
		}
		list, err := ForwardUpstreams(str(get(reloaded.Values, source+"_dns")), nil)
		if err != nil || len(items(list)) != 2 {
			t.Fatalf("unexpected %s list: %s (%v)", tag, ToJSON(list), err)
		}
		executors := items(at(group, "args", "executors"))
		if len(executors) != 2 {
			t.Fatalf("unexpected %s targets: %s", tag, ToJSON(group))
		}
		for i, target := range executors {
			child := plugins[str(get(target, "exec"))]
			if !isOneOf(get(child, "type"), "forward") || !equal(get(child, "args"), M("upstreams", L(list.Content[i]))) {
				t.Fatalf("invalid child: %s", ToJSON(child))
			}
			if source == "local" {
				if !equal(get(target, "weight"), get(changes, "local_weights").Content[i]) {
					t.Fatalf("unexpected weight: %s", ToJSON(target))
				}
			} else if has(target, "weight") {
				t.Fatalf("unexpected weight: %s", ToJSON(target))
			}
		}
		set(revert, source+"_strategy", S("concurrent"))
	}
	if !equal(get(reloaded.Values, "local_concurrent"), I(7)) || !equal(get(reloaded.Values, "local_weights"), L(2, 5)) {
		t.Fatal("lost original concurrency or weights")
	}
	catalog, err := UpstreamCatalog(applied.Settings, nil, []DNSBinding{{"forward_local", 1}})
	if err != nil || len(catalog) != 6 || !catalog[1].Linked || catalog[1].Source != "local" {
		t.Fatalf("catalog: %+v, %v", catalog, err)
	}
	restored := applyBalance(t, applied.Settings, revert)
	if !equal(get(restored.Settings, "native_config"), get(prior, "native_config")) {
		t.Fatalf("switching back changed the original YAML: %s", str(get(restored.Settings, "native_config")))
	}
}

func TestCommonBalanceEdit(t *testing.T) {
	first := applyBalance(t, DefaultSettings(), M("fallback_dns", balancedUpstreams,
		"fallback_strategy", "weighted_random", "fallback_weights", L(4294967295, 3)))
	edited := applyBalance(t, first.Settings, M("fallback_threshold", 0, "local_strategy", "random"))
	if !equal(get(edited.View.Values, "fallback_weights"), L(4294967295, 3)) {
		t.Fatal("editing fallback threshold dropped the weights")
	}
	changed := applyBalance(t, edited.Settings, M("fallback_dns", "- {addr: 'udp://192.0.2.2:53', so_mark: 7}\n- {addr: '192.0.2.3'}"))
	if !equal(get(changed.View.Values, "fallback_weights"), L(3, 1)) {
		t.Fatalf("weights not attached to the correct upstreams: %s", ToJSON(get(changed.View.Values, "fallback_weights")))
	}
	off := applyBalance(t, changed.Settings, M("fallback_dns", ""))
	if has(off.View.Values, "fallback_strategy") || strings.Contains(str(get(off.Settings, "native_config")), "cf_lb_fallback_") {
		t.Fatal("clearing the fallback list left active helpers")
	}
	on := applyBalance(t, off.Settings, M("fallback_dns", balancedUpstreams, "fallback_strategy", "round_robin",
		"local_strategy", "concurrent", "local_concurrent", 3))
	if !isOneOf(get(on.View.Values, "fallback_strategy"), "round_robin") || !equal(get(on.View.Values, "local_concurrent"), I(3)) {
		t.Fatal("switching groups lost the new mode or concurrency")
	}
}

func TestCommonBalanceValidation(t *testing.T) {
	initial := M("local_dns", balancedUpstreams, "fallback_dns", "")
	for _, test := range []struct {
		name    string
		changes *Node
		message string
	}{
		{"unknown", M("local_strategy", "rr"), messageBalanceStrategy},
		{"null", M("local_strategy", nil), messageBalanceStrategy},
		{"both", M("local_strategy", "random", "local_concurrent", 2), messageBalanceConcurrent},
		{"empty", M("fallback_strategy", "round_robin"), messageBalanceUpstreams},
		{"unused", M("local_strategy", "random", "local_weights", L(1, 2)), messageBalanceWeightMode},
		{"zero", M("local_strategy", "weighted_random", "local_weights", L(0, 1)), messageBalanceWeights},
		{"overflow", M("local_strategy", "weighted_random", "local_weights", L(1, 4294967296)), messageBalanceWeights},
		{"short", M("local_strategy", "weighted_random", "local_weights", L(2)), messageBalanceWeights},
		{"float", M("local_strategy", "weighted_random", "local_weights", L(1.5, 2)), messageBalanceWeights},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := ApplyCommonSettings(initial, test.changes, emptyProfile(), ""); err == nil || err.Error() != test.message {
				t.Fatalf("got %v, want %q", err, test.message)
			}
		})
	}
}

func TestCommonBalanceProtectsCustomPlugins(t *testing.T) {
	initial := M("local_dns", balancedUpstreams)
	enabled := applyBalance(t, initial, M("local_strategy", "random"))
	for _, test := range []struct {
		name string
		edit func(*Node)
	}{
		{"custom option", func(doc *Node) { set(get(pluginMap(doc)["cf_lb_local_1"], "args"), "short_circuit", B(true)) }},
		{"shared branch", func(doc *Node) {
			insertAt(get(pluginMap(doc)["sequence_main"], "args"), 0, M("exec", "$cf_lb_local_2"))
		}},
		{"custom target", func(doc *Node) {
			set(at(pluginMap(doc)["forward_local"], "args", "executors").Content[0], "exec", S("forward_remote"))
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := clone(enabled.Settings)
			doc, err := NativeDocument(s, false, nil)
			if err != nil {
				t.Fatal(err)
			}
			test.edit(doc)
			if err := setNativeConfig(s, doc); err != nil {
				t.Fatal(err)
			}
			view, err := ReadCommonSettings(s, emptyProfile(), "")
			if err != nil || view.Capabilities["local_dns"].Editable {
				t.Fatalf("custom plugin editable: %v", err)
			}
			if _, err := ApplyCommonSettings(s, M("local_strategy", "concurrent"), emptyProfile(), ""); err == nil {
				t.Fatal("replaced a custom graph")
			}
		})
	}
}

func TestCommonBalanceResizesWithRouting(t *testing.T) {
	prior := applyBalance(t, DefaultSettings(), M("local_concurrent", 6))
	first := applyBalance(t, prior.Settings, M("local_strategy", "round_robin", "edns_filter.enabled", true))
	resized := applyBalance(t, first.Settings, M("local_dns", "- addr: 192.0.2.1\n- addr: 192.0.2.2\n- addr: 192.0.2.3\n",
		"default_forward", "forward_local", "remote_strategy", "random"))
	shrunk := applyBalance(t, resized.Settings, M("local_dns", "- addr: 192.0.2.4\n", "local_strategy", "weighted_random"))
	if !equal(get(shrunk.View.Values, "local_weights"), L(1)) || strings.Contains(str(get(shrunk.Settings, "native_config")), "cf_lb_local_2") {
		t.Fatal("unexpected weights or leftover branch after reducing the group")
	}
	restored := applyBalance(t, shrunk.Settings, M("local_strategy", "concurrent"))
	if !equal(get(restored.View.Values, "local_concurrent"), I(6)) || !isTrue(at(restored.View.Values, "edns_filter", "enabled")) ||
		!isOneOf(get(restored.View.Values, "default_forward"), "forward_local") || !isOneOf(get(restored.View.Values, "remote_strategy"), "random") {
		t.Fatal("switching back lost concurrency or unrelated controls")
	}
}

func TestCommonBalanceRefusesTagCollision(t *testing.T) {
	p := emptyProfile()
	settings, err := PrepareEditor(DefaultSettings(), p, "")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := NativeDocument(settings, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	insertAt(get(doc, "plugins"), 0, M("tag", "cf_lb_local_1", "type", "sequence", "args", L(M("exec", "return"))))
	if err := setNativeConfig(settings, doc); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyCommonSettings(settings, M("local_strategy", "random"), p, ""); err == nil || err.Error() != messageBalanceCustom {
		t.Fatalf("unexpected collision handling: %v", err)
	}
}

func TestCommonBalanceNested(t *testing.T) {
	layout := L(M("size", 2, "concurrent", 2), M("size", 2, "concurrent", 1))
	addrs := balancedUpstreams + "- addr: 192.0.2.3\n- addr: 192.0.2.4\n"
	for _, source := range UpstreamSources {
		t.Run(source, func(t *testing.T) {
			base := M(source+"_dns", addrs, source+"_concurrent", 4)
			applied := applyBalance(t, base, M(source+"_strategy", "weighted_random",
				source+"_groups", layout, source+"_weights", L(2, 7)))
			doc, err := NativeDocument(applied.Settings, true, nil)
			if err != nil {
				t.Fatal(err)
			}
			plugins := pluginMap(doc)
			targets := items(at(plugins[sourceTags[source]], "args", "executors"))
			if len(targets) != 2 || !equal(get(targets[1], "weight"), I(7)) {
				t.Fatalf("unexpected targets: %s", ToJSON(plugins[sourceTags[source]]))
			}
			for i, target := range targets {
				args := get(plugins[str(get(target, "exec"))], "args")
				if len(items(get(args, "upstreams"))) != 2 || !equal(get(args, "concurrent"), get(layout.Content[i], "concurrent")) {
					t.Fatalf("invalid group: %s", ToJSON(args))
				}
			}
			view, err := ReadCommonSettings(applied.Settings, emptyProfile(), "")
			if err != nil || !equal(get(view.Values, source+"_groups"), layout) || !equal(get(view.Values, source+"_weights"), L(2, 7)) {
				t.Fatalf("failed to read groups: %v", err)
			}
			more := L(M("size", 1, "concurrent", 1), M("size", 1, "concurrent", 1), M("size", 2, "concurrent", 2))
			split := applyBalance(t, applied.Settings, M(source+"_groups", more))
			if !equal(get(split.View.Values, source+"_weights"), L(1, 1, 7)) {
				t.Fatal("did not retain the unaffected group's weight")
			}
			flat := applyBalance(t, split.Settings, M(source+"_groups", L(), source+"_strategy", "round_robin"))
			if has(flat.View.Values, source+"_groups") || !strings.Contains(str(get(flat.Settings, "native_config")), balanceBranch(source, 3)) {
				t.Fatal("clear layout did not restore address-based balancing")
			}
			restored := applyBalance(t, applied.Settings, M(source+"_strategy", "concurrent"))
			if has(restored.View.Values, source+"_groups") || !equal(get(restored.View.Values, source+"_concurrent"), I(4)) {
				t.Fatal("did not restore the original single forward")
			}
			if source == "fallback" {
				off := applyBalance(t, applied.Settings, M("fallback_dns", ""))
				if strings.Contains(str(get(off.Settings, "native_config")), "cf_lb_fallback_") {
					t.Fatal("disabled fallback leaked nested groups")
				}
			}
		})
	}
}

func TestCommonBalanceInvalidGroups(t *testing.T) {
	for _, layout := range []*Node{
		Null(), S("invalid"), L(M("size", 2)), L(M("size", 2, "concurrent", 0)),
		L(M("size", 3, "concurrent", 2)), L(M("size", 1, "concurrent", 2)),
		L(M("size", 2, "concurrent", 1.5)), L(M("size", 2, "concurrent", 2147483648)),
	} {
		_, err := ApplyCommonSettings(M("local_dns", balancedUpstreams),
			M("local_strategy", "random", "local_groups", layout), emptyProfile(), "")
		if err == nil || err.Error() != messageBalanceGroups {
			t.Errorf("invalid layout %s: %v", ToJSON(layout), err)
		}
	}
}
