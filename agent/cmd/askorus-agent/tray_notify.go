package main

// The balloons the icon shows by itself, once for each thing (#59,
// decision O, tray.Due). What was told is kept in the agent folder, so the
// agent started again does not tell it again.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"github.com/heeo-dev/askorus/agent/internal/config"
	"github.com/heeo-dev/askorus/agent/internal/tray"
	"github.com/heeo-dev/askorus/agent/internal/update"
)

// trayToldFile is the record of what the icon told.
const trayToldFile = "tray-told.json"

// trayToldMax is the largest record read; a larger one (or a broken one)
// is started again (#89 review). tray.SeenMax keys stay well under it.
const trayToldMax = 256 << 10

// loadTold reads the record; a missing, too large or broken one is empty.
func loadTold(dir string) tray.Seen {
	seen := tray.Seen{}
	f, err := os.Open(filepath.Join(dir, trayToldFile))
	if err != nil {
		return seen
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, trayToldMax+1))
	if err != nil || len(b) > trayToldMax || json.Unmarshal(b, &seen) != nil || seen == nil {
		return tray.Seen{}
	}
	return seen
}

// saveTold writes next. Another agent (the one an update replaces, a
// moment before it ends) may have written keys since base was read: those
// are kept, so no told thing is told twice for it.
func saveTold(dir string, base, next tray.Seen) error {
	merged := tray.Seen{}
	for k, at := range loadTold(dir) {
		if _, ours := base[k]; !ours {
			merged[k] = at
		}
	}
	for k, at := range next {
		merged[k] = at
	}
	b, err := json.MarshalIndent(merged.Capped(), "", "  ")
	if err != nil {
		return err
	}
	return config.WriteFileAtomic(filepath.Join(dir, trayToldFile), append(b, '\n'))
}

// due shows with show what the icon tells now in s, each thing once. A
// balloon is put in the record only once show says it reached the icon:
// one that did not is told the next time.
func (d *trayDeps) due(s tray.Snapshot, show func(tray.Notice) bool) {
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
	told, next := tray.Due(s, w, d.told)
	for _, t := range told {
		if !show(t.Notice) {
			next.Unsend(t, d.told)
		}
	}
	d.keep(next)
}

// keep makes next the record, on disk too when it changed.
func (d *trayDeps) keep(next tray.Seen) {
	if next.Same(d.told) {
		return
	}
	if err := saveTold(d.dir, d.told, next); err != nil && d.logger != nil {
		d.logger.Warn("tray: the record of balloons was not written", "err", err.Error())
	}
	d.told = next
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
	d.keep(next)
}
