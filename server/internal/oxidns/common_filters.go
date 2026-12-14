package oxidns

import "strings"

const ednsTag = "edns_filter"

var ednsFields = []string{"policy", "restore_request", "allowlist", "denylist"}

// Only claim a simple, unconditional call in the main sequence. An instance
// placed elsewhere may intentionally filter only part of the traffic.
func (c *commonContext) readFilters(values *Node, caps map[string]Capability) {
	if entries := get(c.storedArgs("custom_hosts"), "entries"); !isNone(entries) && !equal(entries, L()) {
		caps["custom_hosts_format"] = capability(false, messageHostsInlineFormat, "custom_hosts")
	}
	enabled, cap := c.callState(ednsTag, []string{"sequence_main"})
	for _, p := range items(c.plugins) {
		if equal(get(p, "type"), S(ednsTag)) && !equal(get(p, "tag"), S(ednsTag)) {
			cap = capability(false, messageEDNSCustom, str(get(p, "tag")))
			break
		}
	}
	if !enabled && c.plugin(ednsTag) != nil {
		cap = capability(false, messageEDNSCustom, ednsTag)
	}
	if !cap.Editable {
		caps["edns_filter.enabled"] = cap
	}
	if c.plugin(ednsTag) == nil && !has(c.parked, ednsTag) {
		return
	}
	args := c.storedArgs(ednsTag)
	defaults := M("policy", "preserve", "restore_request", true, "allowlist", L(), "denylist", L())
	for _, k := range ednsFields {
		if has(args, k) {
			set(defaults, k, clone(get(args, k)))
		}
	}
	set(values, ednsTag, M("enabled", enabled, "args", defaults))
}

func (c *commonContext) patchEDNS(changes *Node) error {
	if !has(changes, "edns_filter.enabled") && !hasEDNSArgs(changes) {
		return nil
	}
	enabled := c.plugin(ednsTag) != nil
	if value := get(changes, "edns_filter.enabled"); has(changes, "edns_filter.enabled") {
		if !isBool(value) {
			return fail(messageEDNSFlag)
		}
		enabled = isTrue(value)
	}
	if enabled || hasEDNSArgs(changes) {
		plugin, err := c.ensure(ednsTag, M(), "")
		if err != nil {
			return err
		}
		args := get(plugin, "args")
		_, plugins := schemas()
		for _, k := range ednsFields {
			field := "edns_filter.args." + k
			if !has(changes, field) {
				continue
			}
			v := get(changes, field)
			if issues := ValidateSchema(v, plugins[ednsTag].Properties[k], nil); len(issues) != 0 {
				return fail(field + "：" + issues[0].Message)
			}
			set(args, k, clone(v))
		}
		// A newly created executor must precede its caller in the YAML.
		list := get(c.doc, "plugins")
		if i, j := indexOf(list, plugin), indexOf(list, c.plugin("sequence_main")); i > j && j >= 0 {
			copy(list.Content[j+1:i+1], list.Content[j:i])
			list.Content[j] = plugin
		}
	}
	if err := c.toggleCall(ednsTag, []string{"sequence_main"}, enabled, M()); err != nil {
		return err
	}
	if !enabled {
		c.parkPlugin(ednsTag)
	}
	return nil
}

func hasEDNSArgs(changes *Node) bool {
	for _, k := range ednsFields {
		if has(changes, "edns_filter.args."+k) {
			return true
		}
	}
	return false
}

func (c *commonContext) patchHostsFormat(changes *Node) error {
	if !has(changes, "custom_hosts_format") {
		return nil
	}
	format := get(changes, "custom_hosts_format")
	if !isOneOf(format, "standard", "oxidns") {
		return fail(messageHostsFormat)
	}
	standard := equal(format, S("standard"))
	if !has(changes, "custom_hosts") && c.plugin("custom_hosts") != nil {
		if _, err := hostsFileContent(str(get(c.settings, "custom_hosts")), standard); err != nil {
			return err
		}
	}
	// Selecting a format before entering the first line only updates the
	// parked template. Do not add an empty hosts file or activate the chain.
	parked := c.plugin("custom_hosts") == nil
	if parked && !standard && !has(c.parked, "custom_hosts") {
		return nil
	}
	plugin, err := c.ensure("custom_hosts", M("files", L("./rules/custom_hosts.txt")), "")
	if err != nil {
		return err
	}
	args := get(plugin, "args")
	if standard {
		set(args, "format", S("standard"))
	} else {
		del(args, "format")
	}
	if parked {
		c.parkPlugin("custom_hosts")
	}
	return nil
}

func filterCapability(field string, caps map[string]Capability) (Capability, bool) {
	if field == "custom_hosts_format" {
		if cap, ok := caps[field]; ok {
			return cap, true
		}
		cap, ok := caps["custom_hosts"]
		return cap, ok
	}
	if strings.HasPrefix(field, "edns_filter.") {
		if cap, ok := caps["edns_filter.enabled"]; ok {
			return cap, true
		}
		return Capability{Editable: true, Target: ednsTag}, true
	}
	cap, ok := caps[field]
	return cap, ok
}
