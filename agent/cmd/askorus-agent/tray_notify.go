package main

// The balloons the icon shows by itself, once for each thing (#59,
// decision O, tray.Due). What was told is kept in the agent folder, so the
// agent started again does not tell it again.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/heeo-dev/askorus/agent/internal/config"
	"github.com/heeo-dev/askorus/agent/internal/tray"
	"github.com/heeo-dev/askorus/agent/internal/update"
)

// trayToldFile is the record of what the icon told.
const trayToldFile = "tray-told.json"

// loadTold reads the record; a missing or broken one is empty.
func loadTold(dir string) tray.Seen {
	seen := tray.Seen{}
	if b, err := os.ReadFile(filepath.Join(dir, trayToldFile)); err == nil {
		_ = json.Unmarshal(b, &seen)
	}
	if seen == nil {
		seen = tray.Seen{}
	}
	return seen
}

func saveTold(dir string, seen tray.Seen) error {
	b, err := json.MarshalIndent(seen, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteFileAtomic(filepath.Join(dir, trayToldFile), append(b, '\n'))
}

// due is what the icon tells now in s, each thing once.
func (d *trayDeps) due(s tray.Snapshot) []tray.Notice {
	var w tray.Watch
	if d.pairer != nil {
		for _, q := range d.pairer.Pending() {
			// The request's id answers it: the record keeps only its hash.
			sum := sha256.Sum256([]byte(q.ID))
			w.Pairs = append(w.Pairs, hex.EncodeToString(sum[:8]))
		}
	}
	if p, ok := update.ReadProgress(d.dir); ok {
		w.Result = tray.UpdateResult{To: p.To, State: p.State, At: p.At}
	}
	d.toldMu.Lock()
	defer d.toldMu.Unlock()
	if d.told == nil {
		d.told = loadTold(d.dir)
	}
	ns, next := tray.Due(s, w, d.told)
	if !next.Same(d.told) {
		if err := saveTold(d.dir, next); err != nil && d.logger != nil {
			d.logger.Warn("tray: the record of balloons was not written", "err", err.Error())
		}
		d.told = next
	}
	return ns
}

// markTold puts key in the record: told already (the answer to Check for
// updates says the new version itself).
func (d *trayDeps) markTold(key string, s tray.Snapshot) {
	d.toldMu.Lock()
	defer d.toldMu.Unlock()
	if d.told == nil {
		d.told = loadTold(d.dir)
	}
	if _, ok := d.told[key]; ok {
		return
	}
	next := tray.Seen{}
	for k, v := range d.told {
		next[k] = v
	}
	next[key] = s.Now
	if err := saveTold(d.dir, next); err != nil && d.logger != nil {
		d.logger.Warn("tray: the record of balloons was not written", "err", err.Error())
	}
	d.told = next
}
