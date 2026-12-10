package main

import (
	"context"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/api"
	"github.com/heeo-dev/askorus/agent/internal/devices"
)

// revokedEvery is how often the running agent looks for devices
// disconnected from another window.
var revokedEvery = 2 * time.Second

// deviceLister is the part of the device store watchRevoked reads.
type deviceLister interface {
	List() ([]devices.Device, error)
}

// watchRevoked drops the photos of every device that leaves the device
// file while the agent runs (#87). `devices revoke` is a process of its
// own and cannot reach the photos this agent keeps in memory, so the agent
// does it when it sees the device gone, with the same Forget the phone's
// own disconnect uses. A device the agent dropped already is dropped again
// for nothing: that changes nothing.
func watchRevoked(ctx context.Context, store deviceLister, f api.Forget, every time.Duration) {
	known := map[string]bool{}
	read := func() (map[string]bool, bool) {
		list, err := store.List()
		if err != nil {
			return nil, false // a file being written or broken: look again later
		}
		now := make(map[string]bool, len(list))
		for _, d := range list {
			now[d.ID] = true
		}
		return now, true
	}
	if now, ok := read(); ok {
		known = now
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now, ok := read()
		if !ok {
			continue
		}
		for id := range known {
			if !now[id] {
				f.DropPhotos(id)
			}
		}
		known = now
	}
}
