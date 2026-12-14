package dnsfollow

import (
	"testing"

	"configflow/internal/oxidns"
	"configflow/internal/yamlx"
)

func TestBalancePreservesBoundEntry(t *testing.T) {
	p, err := oxidns.ProfileFromJSON([]byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	applied, err := oxidns.ApplyCommonSettings(oxidns.DefaultSettings(), oxidns.M(
		"remote_dns", "- addr: 192.0.2.1\n- addr: 192.0.2.2\n- addr: 192.0.2.5\n", "remote_strategy", "round_robin",
		"remote_groups", oxidns.L(oxidns.M("size", 2, "concurrent", 2), oxidns.M("size", 1, "concurrent", 1)),
	), p, "")
	if err != nil {
		t.Fatal(err)
	}
	document, err := oxidns.NativeDocument(applied.Settings, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries(document) {
		if entry.tag == "forward_remote" && entry.index == 2 {
			yamlx.Set(entry.entry, "addr", yamlx.Str("192.0.2.3"))
			for _, plugin := range elements(yamlx.Get(document, "plugins")) {
				if text(yamlx.Get(plugin, "tag")) == "cf_lb_remote_2" {
					list := elements(yamlx.Get(yamlx.Get(plugin, "args"), "upstreams"))
					if len(list) == 1 && text(yamlx.Get(list[0], "addr")) == "192.0.2.3" {
						return
					}
				}
			}
		}
	}
	t.Fatal("the original DNS follow slot did not update the generated forward")
}
