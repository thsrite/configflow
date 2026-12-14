package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

type oldSnapshot struct {
	At                         time.Time    `json:"-"`
	Conns                      []mihomoConn `json:"connections"`
	UploadTotal, DownloadTotal int64
	Err                        error `json:"-"`
}
type oldHistory struct {
	*trafficHistoryCollector
	prev map[string][2]int64
}
type oldTracker struct {
	tracked map[string]mihomoConn
	limit   int
}

func newOldTracker(limit int) *oldTracker {
	return &oldTracker{tracked: map[string]mihomoConn{}, limit: limit}
}

func (t *oldTracker) observe(conns []mihomoConn) (finished []mihomoConn, overflow int) {
	seen := make(map[string]bool, len(conns))
	for _, conn := range conns {
		seen[conn.ID] = true
		if _, ok := t.tracked[conn.ID]; !ok && len(t.tracked) >= t.limit {
			overflow++
			continue
		}
		t.tracked[conn.ID] = conn
	}
	for id, conn := range t.tracked {
		if !seen[id] {
			finished = append(finished, conn)
			delete(t.tracked, id)
		}
	}
	return finished, overflow
}

func (t *oldHistory) observe(snapshot oldSnapshot) {
	if snapshot.Err != nil {
		t.baseline = false
		return
	}
	current := make(map[string][2]int64, len(snapshot.Conns))
	for _, conn := range snapshot.Conns {
		current[conn.ID] = [2]int64{conn.Upload, conn.Download}
	}
	totals := [2]int64{snapshot.UploadTotal, snapshot.DownloadTotal}
	if !t.baseline || totals[0] < t.prevTotals[0] || totals[1] < t.prevTotals[1] {
		t.baseline, t.prev, t.prevTotals = true, current, totals
		return
	}
	hour := snapshot.At.Truncate(time.Hour).Unix()
	var attributed [2]int64
	t.mu.Lock()
	for _, conn := range snapshot.Conns {
		before, seen := t.prev[conn.ID]
		delta := trafficCounters{Up: positive(conn.Upload - before[0]), Down: positive(conn.Download - before[1])}
		if !seen {
			// 两次采样之间新建的连接，字节都发生在这段时间内
			delta.Conns = 1
		}
		if delta.Up == 0 && delta.Down == 0 && delta.Conns == 0 {
			continue
		}
		attributed[0] += delta.Up
		attributed[1] += delta.Down
		source := connSource(conn)
		chain := connChain(conn)
		t.addUsage(trafficUsageKey{Hour: hour, Source: source, Chain: chain}, delta)
		t.addDomain(hour, source, connTarget(conn), chain, delta)
	}
	if rest := (trafficCounters{Up: positive(totals[0] - t.prevTotals[0] - attributed[0]), Down: positive(totals[1] - t.prevTotals[1] - attributed[1])}); rest.Up > 0 || rest.Down > 0 {
		t.addUsage(trafficUsageKey{Hour: hour}, rest)
	}
	t.mu.Unlock()
	t.prev, t.prevTotals = current, totals
}

func wireRound(n, round int) []byte {
	s := oldSnapshot{Conns: make([]mihomoConn, n), UploadTotal: int64(round+1) * 100000, DownloadTotal: int64(round+1) * 100000}
	for i := range s.Conns {
		id := i
		if i%20 == 0 && round%2 == 1 {
			id += n
		}
		c := historyConn(fmt.Sprint(id), "192.0.2.1", "example.com", []string{"node", "group"}, int64(round+1), int64(round+1))
		c.Metadata.Network = "tcp"
		c.Metadata.DestinationPort = "443"
		c.Rule = "DomainSuffix"
		c.RulePayload = "example.com"
		c.Start = time.Unix(3000, 0).UTC()
		if i%3 == 0 {
			c.Metadata.Host = ""
			c.Metadata.DestinationIP = "192.0.2.2"
			c.Chains = nil
		}
		if n < 200 && i == 1 && round%2 == 1 {
			c.Metadata.Host = "new.example.com"
		}
		s.Conns[i] = c
	}
	data, _ := json.Marshal(s)
	return data
}
func TestConnSnapshotRounds(t *testing.T) {
	oldD, newD := newOldTracker(8), newConnTracker(8)
	oldH := oldHistory{trafficHistoryCollector: newTrafficHistoryCollector(&Config{}, nil)}
	newH := newTrafficHistoryCollector(&Config{}, nil)
	var prev mihomoConnSnapshot
	for round, n := range []int{20, 20, 3, 20, 20, 0} {
		data := wireRound(n, round)
		var old oldSnapshot
		var next mihomoConnSnapshot
		if err := json.NewDecoder(bytes.NewReader(data)).Decode(&old); err != nil {
			t.Fatal(err)
		}
		if err := decodeConnSnapshot(bytes.NewReader(data), prev, &next); err != nil {
			t.Fatal(err)
		}
		old.At = time.Unix(3600+int64(round), 0).UTC()
		next.At = old.At
		prev = next
		a, x := oldD.observe(old.Conns)
		b, y := newD.observe(next)
		sort.Slice(a, func(i, j int) bool { return a[i].ID < a[j].ID })
		sort.Slice(b, func(i, j int) bool { return b[i].ID < b[j].ID })
		if len(a) != len(b) || x != y {
			t.Fatalf("round %d discovery counts", round)
		}
		for i := range a {
			if !reflect.DeepEqual(a[i], b[i].full()) {
				t.Fatalf("round %d discovery %v", round, a[i])
			}
		}
		before, after := newDiscoveryAggregator(), newDiscoveryAggregator()
		before.dropped, after.dropped = int64(x), int64(y)
		for i := range a {
			before.addFullConn(a[i], old.At)
			after.addConn(b[i].full(), b[i].domain, next.At)
		}
		if !reflect.DeepEqual(before.items, after.items) || before.ipOnly != after.ipOnly || before.dropped != after.dropped {
			t.Fatalf("round %d discovery report", round)
		}
		oldH.observe(old)
		newH.observe(next)
		if !reflect.DeepEqual(oldH.usage, newH.usage) || !reflect.DeepEqual(oldH.domains, newH.domains) || oldH.dropped != newH.dropped {
			t.Fatalf("round %d history", round)
		}
	}
}

type sevenByteReader struct{ io.Reader }

func (r sevenByteReader) Read(p []byte) (int, error) {
	return r.Reader.Read(p[:min(len(p), 7)])
}

type snapshotFixture struct {
	wire []byte
	want oldSnapshot
}

func snapshotReadRounds(t *testing.T, count, minBytes int) [2]snapshotFixture {
	t.Helper()
	var rounds [2]snapshotFixture
	chainPrefix := strings.Repeat("synthetic-node-", 20)
	for round := range rounds {
		s := oldSnapshot{Conns: make([]mihomoConn, count)}
		for i := range s.Conns {
			id := i
			if round == 1 && i%20 == 0 {
				id += count
			}
			c := &s.Conns[i]
			c.ID = fmt.Sprintf("conn-%d", id)
			c.Metadata.Network = "tcp"
			c.Metadata.InboundName = fmt.Sprintf("inbound-%d", id)
			c.Metadata.SourceIP = fmt.Sprintf("2001:db8:1::%x", id+1)
			c.Metadata.DestinationIP = fmt.Sprintf("2001:db8:2::%x", id+1)
			c.Metadata.DestinationPort = "443"
			if id%2 == 0 {
				c.Metadata.Host = fmt.Sprintf("Host-%d.example.com", id)
			}
			c.Chains = []string{fmt.Sprintf("%s%d", chainPrefix, id), fmt.Sprintf("group-%d", id)}
			c.Start = time.Unix(3600+int64(id), 0).UTC()
			c.Rule = "DomainSuffix"
			c.RulePayload = fmt.Sprintf("rule-%d.example.com", id)
			c.Upload = int64(id+1) + int64(round)*100
			c.Download = 3 * c.Upload
			s.UploadTotal += c.Upload
			s.DownloadTotal += c.Download
		}
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if len(data) <= minBytes {
			t.Fatalf("round %d snapshot only %d bytes", round+1, len(data))
		}
		rounds[round].wire = data
		if err := json.NewDecoder(bytes.NewReader(data)).Decode(&rounds[round].want); err != nil {
			t.Fatal(err)
		}
	}

	return rounds
}

func TestConnSnapshotJSONViewsAcrossReads(t *testing.T) {
	large := snapshotReadRounds(t, 2000, 1<<20)
	small := snapshotReadRounds(t, 140, 64<<10)
	for _, tc := range []struct {
		name   string
		rounds [2]snapshotFixture
		reader func(io.Reader) io.Reader
	}{
		{"whole", large, func(r io.Reader) io.Reader { return r }},
		{"one-byte", small, iotest.OneByteReader},
		{"half", large, iotest.HalfReader},
		{"seven-bytes", small, func(r io.Reader) io.Reader { return sevenByteReader{r} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var prev mihomoConnSnapshot
			for round, fixture := range tc.rounds {
				var next mihomoConnSnapshot
				if err := decodeConnSnapshot(tc.reader(bytes.NewReader(fixture.wire)), prev, &next); err != nil {
					t.Fatalf("round %d: %v", round+1, err)
				}
				if len(next.Conns) != len(fixture.want.Conns) {
					t.Fatalf("round %d: got %d connections, want %d", round+1, len(next.Conns), len(fixture.want.Conns))
				}
				reused := 0
				for i, want := range fixture.want.Conns {
					got := next.Conns[i]
					if full := got.full(); !reflect.DeepEqual(full, want) {
						t.Fatalf("round %d connection %d: got %+v, want %+v", round+1, i, full, want)
					}
					fields := [4]string{got.source, got.chain, got.domain, got.target}
					expected := [4]string{connSource(want), connChain(want), want.domain(), connTarget(want)}
					if fields != expected {
						t.Fatalf("round %d connection %s: derived fields %q, want %q", round+1, want.ID, fields, expected)
					}
					if j, ok := prev.index[want.ID]; ok && got.connDetails == prev.Conns[j].connDetails {
						reused++
					}
				}
				if wantReused := len(fixture.want.Conns) * 95 / 100; round == 1 && reused != wantReused {
					t.Fatalf("reused %d connections, want %d", reused, wantReused)
				}
				prev = next
			}
		})
	}
}

func BenchmarkConnSnapshot(b *testing.B) {
	for _, n := range []int{200, 1000} {
		for _, old := range []bool{true, false} {
			b.Run(fmt.Sprintf("%d/old=%t", n, old), func(b *testing.B) {
				data := [2][]byte{wireRound(n, 0), wireRound(n, 1)}
				h := newTrafficHistoryCollector(&Config{}, nil)
				oh := oldHistory{trafficHistoryCollector: h}
				d, od := newConnTracker(discoveryMaxTracked), newOldTracker(discoveryMaxTracked)
				var prev mihomoConnSnapshot
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					r := bytes.NewReader(data[i%2])
					if old {
						var s oldSnapshot
						if err := json.NewDecoder(r).Decode(&s); err != nil {
							b.Fatal(err)
						}
						s.UploadTotal = int64(i)
						s.DownloadTotal = int64(i)
						od.observe(s.Conns)
						oh.observe(s)
					} else {
						var s mihomoConnSnapshot
						if err := decodeConnSnapshot(r, prev, &s); err != nil {
							b.Fatal(err)
						}
						s.UploadTotal = int64(i)
						s.DownloadTotal = int64(i)
						d.observe(s)
						h.observe(s)
						prev = s
					}
				}
			})
		}
	}
}

// connTarget 优先用域名，没有域名时用目标 IP；服务端再归并到主域名
func connTarget(conn mihomoConn) string {
	if domain := conn.domain(); domain != "" {
		return domain
	}
	return conn.Metadata.DestinationIP
}
