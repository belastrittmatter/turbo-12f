package db

import (
	"context"
	"sync"
	"time"
)

type leaseView struct {
	mu    sync.Mutex
	gen   uint64
	at    time.Time
	names map[string]struct{}
}

func (c *Client) liveLeases() *leaseView {
	return c.Memo("live-leases", func() any { return &leaseView{} }).(*leaseView)
}

func (v *leaseView) forget() {
	v.mu.Lock()
	v.gen++
	v.names = nil
	v.mu.Unlock()
}

func (c *Client) LiveLeaseNames(ctx context.Context, maxAge time.Duration) (map[string]struct{}, error) {
	v := c.liveLeases()
	v.mu.Lock()
	if v.names != nil && time.Since(v.at) < maxAge {
		names := v.names
		v.mu.Unlock()
		return names, nil
	}
	gen := v.gen
	v.mu.Unlock()
	res, err := c.Query(ctx, `SELECT name FROM leases WHERE expires_at > now()`)
	if err != nil {
		return nil, err
	}
	names := make(map[string]struct{}, res.Len())
	for i := range res.Len() {
		var name string
		if err := res.Row(i).Scan(&name); err != nil {
			return nil, err
		}
		names[name] = struct{}{}
	}
	v.mu.Lock()
	if v.gen == gen {
		v.names, v.at = names, time.Now()
	}
	v.mu.Unlock()
	return names, nil
}
