package oxidns

import "strconv"

// A managed group keeps its public tag. Only the common editor treats it
// like a single forward. The saved native YAML always runs the real graph.
type balanceGroup struct {
	strategy string
	weights  *Node
	layout   *Node
	batches  []*Node
	count    int
}

func balanceBranch(source string, index int) string {
	return "cf_lb_" + source + "_" + strconv.Itoa(index+1)
}

func balanceField(field string) string {
	for _, source := range UpstreamSources {
		if field == source+"_strategy" || field == source+"_weights" || field == source+"_groups" {
			return source + "_dns"
		}
	}
	return field
}

func balanceTouched(source string, changes *Node) bool {
	return changes == nil || touches(changes, []string{source + "_strategy", source + "_weights", source + "_groups", source + "_dns", source + "_concurrent"}) ||
		source == "fallback" && touches(changes, fallbackFields)
}

func validWeight(value *Node) bool {
	n, ok := intOf(value)
	return ok && n.Sign() > 0 && n.Cmp(u32) <= 0
}

// foldBalance accepts only the exact executor layout generated below.
// Per-branch customizations, shared helpers and dynamic references stay
// in the complete editor. Upstream nodes stay shared for DNS follow edits.
func foldBalance(document, settings *Node, source string) (*Node, *balanceGroup) {
	tag := sourceTags[source]
	plugins := pluginMap(document)
	group := plugins[tag]
	args := get(group, "args")
	strategy := get(args, "strategy")
	executors := items(get(args, "executors"))
	if !isOneOf(get(group, "type"), "load_balance") || mapSize(args) != 2 || len(executors) == 0 ||
		!isOneOf(strategy, "round_robin", "random", "weighted_random") {
		return document, nil
	}
	result := &balanceGroup{strategy: str(strategy)}
	if result.strategy == "weighted_random" {
		result.weights = L()
	}
	branches := make([]string, len(executors))
	remove := make(map[*Node]bool, len(executors))
	var shared *Node
	var entries []*Node
	for i, executor := range executors {
		branch := balanceBranch(source, i)
		branches[i] = branch
		child := plugins[branch]
		fields := 1
		if result.weights != nil {
			fields++
			weight := get(executor, "weight")
			if !validWeight(weight) {
				return document, nil
			}
			result.weights.Content = append(result.weights.Content, weight)
		}
		if mapSize(executor) != fields || !isOneOf(get(executor, "exec"), branch) ||
			mapSize(child) != 3 || !isOneOf(get(child, "type"), "forward") {
			return document, nil
		}
		opts := get(child, "args")
		batch := get(opts, "upstreams")
		list := items(batch)
		if len(list) == 0 || len(filter(list, isMap)) != len(list) {
			return document, nil
		}
		concurrent := get(opts, "concurrent")
		if i == 0 && concurrent != nil {
			result.layout = L()
		}
		if result.layout != nil {
			if !validGroupConcurrency(concurrent) {
				return document, nil
			}
			result.layout.Content = append(result.layout.Content, M("size", len(list), "concurrent", concurrent))
		} else if concurrent != nil || len(list) != 1 {
			return document, nil
		}
		opts = shallow(opts)
		del(opts, "upstreams")
		del(opts, "concurrent")
		if shared != nil && !equal(shared, opts) {
			return document, nil
		}
		shared = opts
		remove[child] = true
		result.batches = append(result.batches, batch)
		entries = append(entries, list...)
	}
	result.count = len(entries)
	forward := shallow(group)
	restored := M()
	if concurrent := at(settings, "_common_disabled", source+"_concurrent"); concurrent != nil {
		set(restored, "concurrent", concurrent)
	}
	pairs(shared, func(key string, value *Node) bool {
		set(restored, key, value)
		return true
	})
	set(restored, "upstreams", seqOf(entries))
	set(forward, "type", S("forward"))
	set(forward, "args", restored)
	projected := shallow(document)
	list := L()
	for _, item := range items(get(document, "plugins")) {
		if item == group {
			item = forward
		}
		if !remove[item] {
			list.Content = append(list.Content, item)
		}
	}
	set(projected, "plugins", list)
	if len(ReferenceLocations(projected, branches, true)) > 0 {
		return document, nil
	}
	return projected, result
}

func projectBalances(document, settings, changes *Node) (*Node, map[string]*balanceGroup) {
	var groups map[string]*balanceGroup
	if !isMap(document) || externalIncludes(document) {
		return document, nil
	}
	for _, plugin := range items(get(document, "plugins")) {
		if !isOneOf(get(plugin, "type"), "load_balance") {
			continue
		}
		for _, source := range UpstreamSources {
			if !isOneOf(get(plugin, "tag"), sourceTags[source]) || !balanceTouched(source, changes) {
				continue
			}
			if projected, group := foldBalance(document, settings, source); group != nil {
				if groups == nil {
					groups = make(map[string]*balanceGroup)
				}
				groups[source] = group
				document = projected
			}
		}
	}
	return document, groups
}

// ForwardGroupView exposes managed load balancers as ordinary forward lists
// for consumers that identify upstreams by their original tag and index.
// Entry nodes refer to the original document. Never serialize this projection.
func ForwardGroupView(document *Node) *Node {
	projected, _ := projectBalances(document, nil, nil)
	return projected
}

// Retain weights by identity across list edits from clients that only know
// about addresses. New entries get the core's default weight.
func (g *balanceGroup) weightsFor(source string, entries []*Node) *Node {
	weights := L()
	previous := map[string][]*Node{}
	if g != nil && g.weights != nil {
		for i, item := range g.batches {
			key := EntryKey(item, source)
			previous[key] = append(previous[key], g.weights.Content[i])
		}
	}
	for _, item := range entries {
		key := EntryKey(item, source)
		weight := I(1)
		if values := previous[key]; len(values) > 0 {
			weight, previous[key] = values[0], values[1:]
		}
		weights.Content = append(weights.Content, weight)
	}
	return weights
}

func validGroupConcurrency(value *Node) bool {
	n, ok := intOf(value)
	return ok && n.IsInt64() && n.Sign() > 0 && n.Int64() <= maxInt32
}

// splitBalance partitions the flat list used by DNS follow and rule choices.
// Each explicit partition is a concurrent forward. No layout means one
// address per executor, without a concurrent setting.
func splitBalance(entries []*Node, layout *Node) ([]*Node, error) {
	if layout != nil && !isSeq(layout) {
		return nil, fail(messageBalanceGroups)
	}
	if len(items(layout)) == 0 {
		batches := make([]*Node, len(entries))
		for i, item := range entries {
			batches[i] = L(item)
		}
		return batches, nil
	}
	batches := make([]*Node, 0, len(layout.Content))
	for _, part := range items(layout) {
		size, ok := intOf(get(part, "size"))
		if !ok || !size.IsInt64() || size.Sign() <= 0 || size.Int64() > int64(len(entries)) ||
			mapSize(part) != 2 || !validGroupConcurrency(get(part, "concurrent")) {
			return nil, fail(messageBalanceGroups)
		}
		n := int(size.Int64())
		batches = append(batches, seqOf(entries[:n:n]))
		entries = entries[n:]
	}
	if len(entries) != 0 {
		return nil, fail(messageBalanceGroups)
	}
	return batches, nil
}

func (c *commonContext) applyBalances(changes *Node, groups map[string]*balanceGroup) error {
	for _, source := range UpstreamSources {
		group := groups[source]
		mode, weights := get(changes, source+"_strategy"), get(changes, source+"_weights")
		layout := get(changes, source+"_groups")
		if group == nil && mode == nil && weights == nil && layout == nil {
			continue
		}
		strategy := "concurrent"
		if group != nil {
			strategy = group.strategy
		}
		if mode != nil {
			if !isOneOf(mode, "concurrent", "round_robin", "random", "weighted_random") {
				return fail(messageBalanceStrategy)
			}
			strategy = str(mode)
		}
		if weights != nil && strategy != "weighted_random" {
			return fail(messageBalanceWeightMode)
		}
		concurrent := source + "_concurrent"
		disabled := source == "fallback" && c.plugin(sourceTags[source]) == nil && mode == nil && weights == nil
		if strategy == "concurrent" || disabled {
			if layout != nil && (!isSeq(layout) || len(layout.Content) > 0) {
				return fail(messageBalanceGroups)
			}
			if group != nil {
				del(c.parked, concurrent)
			}
			continue
		}
		if has(changes, concurrent) {
			return fail(messageBalanceConcurrent)
		}
		if err := c.expandBalance(source, strategy, weights, layout, group); err != nil {
			return err
		}
	}
	return nil
}

func (c *commonContext) expandBalance(source, strategy string, weights, layout *Node, group *balanceGroup) error {
	tag := sourceTags[source]
	plugin := c.plugin(tag)
	args := get(plugin, "args")
	list := get(args, "upstreams")
	if !isOneOf(get(plugin, "type"), "forward") || upstreamFormState(list) != "ready" {
		return fail(messageBalanceUpstreams)
	}
	entries := items(list)
	// Legacy clients such as gateway onboarding can replace all addresses
	// without providing group boundaries. Never apply stale offsets.
	if layout == nil && group != nil && group.count == len(entries) {
		layout = group.layout
	}
	batches, err := splitBalance(entries, layout)
	if err != nil {
		return err
	}
	if strategy == "weighted_random" {
		if weights == nil {
			weights = group.weightsFor(source, batches)
		}
		if !isSeq(weights) || len(weights.Content) != len(batches) {
			return fail(messageBalanceWeights)
		}
	}
	plugins := get(c.doc, "plugins")
	index := indexOf(plugins, plugin)
	if index < 0 || externalIncludes(c.doc) || len(pluginMap(c.doc)) == 0 ||
		has(c.settings, "_common_disabled") && !isMap(get(c.settings, "_common_disabled")) {
		return fail(messageBalanceCustom)
	}
	targets := L()
	branches := make([]string, len(batches))
	children := make([]*Node, len(batches))
	parts := items(layout)
	for i, batch := range batches {
		branch := balanceBranch(source, i)
		if c.plugin(branch) != nil || c.aliasCapability(branch) != nil {
			return fail(messageBalanceCustom)
		}
		branches[i] = branch
		opts := shallow(args)
		del(opts, "concurrent")
		if len(parts) > 0 {
			set(opts, "concurrent", get(parts[i], "concurrent"))
		}
		set(opts, "upstreams", batch)
		children[i] = M("tag", branch, "type", "forward", "args", opts)
		executor := M("exec", branch)
		if weights != nil {
			weight := weights.Content[i]
			if !validWeight(weight) {
				return fail(messageBalanceWeights)
			}
			set(executor, "weight", weight)
		}
		targets.Content = append(targets.Content, executor)
	}
	if len(ReferenceLocations(c.doc, branches, true)) > 0 {
		return fail(messageBalanceCustom)
	}
	if concurrent := get(args, "concurrent"); concurrent != nil {
		c.park(source+"_concurrent", concurrent)
	} else {
		del(c.parked, source+"_concurrent")
	}
	set(plugin, "type", S("load_balance"))
	set(plugin, "args", M("strategy", strategy, "executors", targets))
	insertAt(plugins, index, children...)
	return nil
}
