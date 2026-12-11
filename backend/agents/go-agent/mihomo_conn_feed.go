package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// 共用的 /connections 轮询：域名发现和流量记录都订阅它，同时开启时也只轮询一次。
// 没有订阅者时停止轮询。

// 连接轮询的基础间隔；存活不到一个间隔的连接可能漏采（流量记录里计为未归属）
var discoveryPollInterval = time.Second

// connPollInterval 按上次读到的连接数放慢轮询：连接越多，序列化和解析一次完整列表越重，
// 而这时流量以长连接为主，放慢采样漏掉的很少。
func connPollInterval(base time.Duration, conns int) time.Duration {
	switch {
	case conns > 5000:
		return 5 * base
	case conns > 2000:
		return 2 * base
	default:
		return base
	}
}

type mihomoConnSnapshot struct {
	At            time.Time
	Conns         []connSample
	index         map[string]int
	UploadTotal   int64
	DownloadTotal int64
	Memory        json.RawMessage
	// 本次读取用的控制接口；Err 不为空时可能为 nil
	Controller *mihomoController
	Err        error
}

type mihomoConnFeed struct {
	mu     sync.Mutex
	cfg    *Config
	subs   map[int]chan mihomoConnSnapshot
	next   int
	cancel context.CancelFunc
	client *http.Client
	latest mihomoConnSnapshot
}

var mihomoConns = &mihomoConnFeed{}

// subscribe 返回只保留最新一次快照的通道；订阅者处理慢时跳过中间的快照，不阻塞其他订阅者。
func (f *mihomoConnFeed) subscribe(cfg *Config) (<-chan mihomoConnSnapshot, func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.subs == nil {
		f.subs = map[int]chan mihomoConnSnapshot{}
	}
	id := f.next
	f.next++
	ch := make(chan mihomoConnSnapshot, 1)
	f.subs[id] = ch
	f.cfg = cfg
	if f.cancel == nil {
		ctx, cancel := context.WithCancel(context.Background())
		f.cancel = cancel
		go f.loop(ctx)
	}
	return ch, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		delete(f.subs, id)
		if len(f.subs) == 0 && f.cancel != nil {
			f.cancel()
			f.cancel = nil
			f.latest = mihomoConnSnapshot{}
		}
	}
}

func (f *mihomoConnFeed) loop(ctx context.Context) {
	client := f.client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	var prev mihomoConnSnapshot
	base := discoveryPollInterval
	timer := time.NewTimer(base)
	defer timer.Stop()
	for {
		f.mu.Lock()
		cfg := f.cfg
		f.mu.Unlock()
		snapshot := mihomoConnSnapshot{At: time.Now()}
		snapshot.Controller, snapshot.Err = resolveMihomoController(cfg.ConfigPath)
		if snapshot.Err == nil {
			snapshot.Err = fetchMihomoConnections(ctx, client, snapshot.Controller, prev, &snapshot)
		}
		prev = snapshot
		if ctx.Err() != nil {
			return
		}
		f.publish(ctx, snapshot)
		timer.Reset(connPollInterval(base, len(snapshot.Conns)))
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}

func (f *mihomoConnFeed) publish(ctx context.Context, snapshot mihomoConnSnapshot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	f.latest = snapshot
	for _, ch := range f.subs {
		select {
		case <-ch: // 丢掉还没处理的旧快照
		default:
		}
		ch <- snapshot
	}
}

func (f *mihomoConnFeed) recent(controller *mihomoController, now time.Time) (mihomoConnSnapshot, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.latest
	return s, f.cancel != nil && s.Err == nil && s.Controller != nil && *s.Controller == *controller && now.Sub(s.At) < mihomoFlowReuse
}

func fetchMihomoConnections(ctx context.Context, client *http.Client, controller *mihomoController, prev mihomoConnSnapshot, snapshot *mihomoConnSnapshot) error {
	req, err := controller.request(ctx, http.MethodGet, "/connections")
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return errControllerAuth
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	body := io.LimitReader(resp.Body, 64<<20)
	if err := decodeConnSnapshot(body, prev, snapshot); err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, body)
	return nil
}

// connDetails 只在静态字段变化时创建，快照发布后只读。
type connDetails struct {
	mihomoConn
	rawMetadata, rawChains, rawStart, rawRule, rawPayload string
	source, chain, domain, target                         string
}
type connSample struct {
	*connDetails
	Upload, Download int64
}

func (c connSample) full() mihomoConn {
	v := c.mihomoConn
	v.Upload, v.Download = c.Upload, c.Download
	return v
}

// 每次 Decode 使用独立的 Decoder。这些视图在本轮内消费，跨轮只保存字符串副本。
type jsonView []byte

func (v *jsonView) UnmarshalJSON(data []byte) error { *v = data; return nil }

type wireConnection struct {
	ID          string   `json:"id"`
	Upload      int64    `json:"upload"`
	Download    int64    `json:"download"`
	Metadata    jsonView `json:"metadata"`
	Chains      jsonView `json:"chains"`
	Start       jsonView `json:"start"`
	Rule        jsonView `json:"rule"`
	RulePayload jsonView `json:"rulePayload"`
}

func (w wireConnection) matches(d *connDetails) bool {
	return d.rawMetadata == string(w.Metadata) && d.rawChains == string(w.Chains) &&
		d.rawStart == string(w.Start) && d.rawRule == string(w.Rule) && d.rawPayload == string(w.RulePayload)
}

func (w wireConnection) details() (*connDetails, error) {
	c := mihomoConn{ID: w.ID}
	for _, field := range []struct {
		raw   jsonView
		value any
	}{
		{w.Metadata, &c.Metadata}, {w.Chains, &c.Chains}, {w.Start, &c.Start}, {w.Rule, &c.Rule}, {w.RulePayload, &c.RulePayload},
	} {
		if len(field.raw) > 0 {
			if err := json.Unmarshal(field.raw, field.value); err != nil {
				return nil, err
			}
		}
	}
	domain := c.domain()
	target := domain
	if target == "" {
		target = c.Metadata.DestinationIP
	}
	return &connDetails{mihomoConn: c,
		rawMetadata: string(w.Metadata), rawChains: string(w.Chains), rawStart: string(w.Start), rawRule: string(w.Rule), rawPayload: string(w.RulePayload),
		source: connSource(c), chain: connChain(c), domain: domain, target: target,
	}, nil
}

func decodeConnSnapshot(r io.Reader, prev mihomoConnSnapshot, s *mihomoConnSnapshot) error {
	var body struct {
		Memory                     json.RawMessage
		UploadTotal, DownloadTotal int64
		Connections                []wireConnection
	}
	body.Connections = make([]wireConnection, 0, len(prev.Conns))
	if err := json.NewDecoder(r).Decode(&body); err != nil {
		return err
	}
	conns := make([]connSample, len(body.Connections))
	index := make(map[string]int, len(conns))
	for i, w := range body.Connections {
		var d *connDetails
		if j, ok := prev.index[w.ID]; ok {
			old := prev.Conns[j].connDetails
			if w.matches(old) {
				d = old
			}
		}
		if d == nil {
			var err error
			d, err = w.details()
			if err != nil {
				return err
			}
		}
		conns[i] = connSample{d, w.Upload, w.Download}
		index[w.ID] = i
	}
	s.Memory = body.Memory
	s.Conns, s.index, s.UploadTotal, s.DownloadTotal = conns, index, body.UploadTotal, body.DownloadTotal
	return nil
}
