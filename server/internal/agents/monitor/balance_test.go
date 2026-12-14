package monitor

import (
	"encoding/json"
	"testing"
)

func TestLoadBalanceBranchCounters(t *testing.T) {
	data := `oxidns_load_balance_selected_total{plugin_tag="pool",executor="west"} 7
load_balance_selected_total{executor="east",plugin_tag="pool"} 3
load_balance_error_total{plugin_tag="pool",executor="west"} 1
load_balance_error_total{plugin_tag="pool",executor="east"} 0
load_balance_selected_total{plugin_tag="pool",executor="https://example.com/path"} 123
load_balance_selected_total{plugin_tag="pool"} 999`
	current, err := ReadMetrics(data)
	if err != nil || len(current.Balance) != 2 {
		t.Fatalf("parse branches: %+v, %v", current, err)
	}
	check := func(o *Observations, west, failed int64) {
		t.Helper()
		rows := Summarize(o).Balance
		if len(rows) != 2 || rows[0].Executor != "east" || rows[1].Tag != "pool" || rows[1].Executor != "west" ||
			!metricEqual(rows[1].Selected, metricInt(west)) || !metricEqual(rows[1].Errors, metricInt(failed)) {
			t.Fatalf("unexpected branch results: %+v", rows)
		}
	}
	check(current, 7, 1)
	raw, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := decodeObservations(raw)
	if err != nil {
		t.Fatal(err)
	}
	delta, partial, err := ApplyBaseline(current, baseline)
	if err != nil || partial {
		t.Fatalf("reset: partial=%v err=%v", partial, err)
	}
	check(delta, 0, 0)
	check(CarryObservations(current, baseline), 14, 2)
	if !CountersRestarted(ZeroObservations(current), baseline) {
		t.Fatal("missed counter decrease")
	}
	if _, err := decodeObservations([]byte(`{"servers":[],"caches":[],"upstreams":[]}`)); err != nil {
		t.Fatal(err)
	}
}
