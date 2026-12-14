package oxidns

import "testing"

func TestCommonFilterRoundTrip(t *testing.T) {
	p := emptyProfile()
	original, err := PrepareEditor(M("query_recorder", M("enabled", true)), p, "")
	if err != nil {
		t.Fatal(err)
	}
	apply := func(settings, changes *Node) Applied {
		t.Helper()
		a, err := ApplyCommonSettings(settings, changes, p, "")
		if err != nil {
			t.Fatal(err)
		}
		v, err := ValidateSettings(a.Settings, p, "")
		if err != nil || !v.Valid {
			t.Fatalf("invalid %+v: %v", v, err)
		}
		return a
	}
	a := apply(original, M("edns_filter.enabled", true, "edns_filter.args.policy", "strip_unknown", "edns_filter.args.allowlist", L(0, 8, 65535), "edns_filter.args.denylist", L(8), "edns_filter.args.restore_request", false))
	doc, err := NativeDocument(a.Settings, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	plugins := pluginMap(doc)
	main := get(plugins["sequence_main"], "args")
	if !contains(main, M("exec", "$edns_filter")) || !equal(at(plugins[ednsTag], "args", "denylist"), L(8)) {
		t.Fatal(ToJSON(main))
	}
	off := apply(a.Settings, M("edns_filter.enabled", false))
	doc, err = NativeDocument(off.Settings, true, nil)
	if err != nil || pluginMap(doc)[ednsTag] != nil {
		t.Fatal("disabled filter active", err)
	}
	on := apply(off.Settings, M("edns_filter.enabled", true))
	view, err := ReadCommonSettings(on.Settings, p, "")
	if err != nil || !equal(at(view.Values, ednsTag, "args", "restore_request"), B(false)) || !equal(at(view.Values, ednsTag, "args", "allowlist"), L(0, 8, 65535)) {
		t.Fatal(err, ToJSON(get(view.Values, ednsTag)))
	}
	for _, bad := range []*Node{M("edns_filter.enabled", "yes"), M("edns_filter.args.policy", "bogus"), M("edns_filter.args.denylist", L(-1)), M("edns_filter.args.allowlist", L(65536)), M("edns_filter.args.restore_request", 123), M("custom_hosts_format", "unknown")} {
		if _, err := ApplyCommonSettings(original, bad, p, ""); err == nil {
			t.Errorf("accepted %s", ToJSON(bad))
		}
	}
	host := apply(on.Settings, M("custom_hosts_format", "standard"))
	host = apply(host.Settings, M("custom_hosts", "192.0.2.5 router.example router"))
	doc, err = NativeDocument(host.Settings, true, nil)
	if err != nil || !equal(at(pluginMap(doc)["custom_hosts"], "args", "format"), S("standard")) {
		t.Fatal("missing format", err)
	}
	normal := apply(host.Settings, M("custom_hosts_format", "oxidns", "custom_hosts", "full:router.example 192.0.2.5"))
	if _, err := ApplyCommonSettings(normal.Settings, M("custom_hosts_format", "standard"), p, ""); err == nil {
		t.Fatal("accepted invalid standard hosts")
	}
}

func TestCommonFilterPreservesCustomCalls(t *testing.T) {
	p := emptyProfile()
	base, err := PrepareEditor(M(), p, "")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := NativeDocument(base, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	insertAt(get(doc, "plugins"), 0, M("tag", "private_filter", "type", "edns_filter", "args", M("policy", "strip")))
	if err = setNativeConfig(base, doc); err != nil {
		t.Fatal(err)
	}
	if _, err = ApplyCommonSettings(base, M("edns_filter.enabled", true), p, ""); err == nil {
		t.Fatal("duplicate custom filter")
	}
}

func TestCommonFilterLocksInlineHostsFormat(t *testing.T) {
	p := emptyProfile()
	settings, err := PrepareEditor(M(), p, "")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := NativeDocument(settings, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	insertAt(get(doc, "plugins"), 0, M("tag", "custom_hosts", "type", "hosts", "args", M("entries", L("full:router.example 192.0.2.5"))))
	if err = setNativeConfig(settings, doc); err != nil {
		t.Fatal(err)
	}
	view, err := ReadCommonSettings(settings, p, "")
	if err != nil {
		t.Fatal(err)
	}
	if lock := view.Capabilities["custom_hosts_format"]; lock.Editable || lock.Target != "custom_hosts" || lock.Reason != messageHostsInlineFormat {
		t.Fatalf("unexpected hosts format lock: %+v", lock)
	}
	if _, err = ApplyCommonSettings(settings, M("custom_hosts_format", "standard"), p, ""); err == nil {
		t.Fatal("changed format of inline hosts")
	}
}
