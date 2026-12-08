package main

// The balloons the icon shows by itself, once for each thing (#59,
// decision O, tray.Due). What was told is kept in the agent folder, so the
// agent started again does not tell it again.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"time"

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

// trayToldLock is the lock around a change of the record: the agent an
// update replaces and the new one may both write it for a moment (#89
// second review). The operating system lets it go when its holder ends.
const trayToldLock = "tray-told.lock"

// trayToldLockWait is how long a change waits for the lock.
var trayToldLockWait = 2 * time.Second

// trayToldWait is how long a balloon sent waits for the icon's answer
// that Windows took it; one with no answer by then is told again.
var trayToldWait = time.Minute

var errToldBusy = errors.New("the record of balloons is locked by another agent")

// lockTold takes the record's lock, waiting up to trayToldLockWait.
func lockTold(dir string) (func(), error) {
	f, err := os.OpenFile(filepath.Join(dir, trayToldLock), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(trayToldLockWait)
	for {
		if tryLockFile(f) == nil {
			return func() { unlockFile(f); f.Close() }, nil
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, errToldBusy
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// changeTold changes the record on disk under its lock, read again just
// before: what another agent wrote meanwhile is kept. d.told is then the
// record as written.
func (d *trayDeps) changeTold(change func(seen tray.Seen)) error {
	unlock, err := lockTold(d.dir)
	if err != nil {
		return err
	}
	defer unlock()
	seen := loadTold(d.dir)
	before := maps.Clone(seen)
	change(seen)
	seen = seen.Capped()
	if !seen.Same(before) {
		b, err := json.MarshalIndent(seen, "", "  ")
		if err != nil {
			return err
		}
		if err := config.WriteFileAtomic(filepath.Join(d.dir, trayToldFile), append(b, '\n')); err != nil {
			return err
		}
	}
	d.told = seen
	return nil
}

// sentTold is a balloon sent that waits for the icon's answer.
type sentTold struct {
	t  tray.Told
	at time.Time
	n  uint64 // which sending: an answer to an older one does not count
}

// due shows with show what the icon tells now in s, each thing once. The
// record is read again before it decides (another agent may have told
// meanwhile), and a balloon goes in it only once the icon says Windows
// took it (#89 second review): one that was not sent, not shown or not
// answered within trayToldWait is told the next time.
func (d *trayDeps) due(s tray.Snapshot, show func(n tray.Notice, answer func(shown bool)) bool) {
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
	d.told = loadTold(d.dir)
	for k, p := range d.sent {
		_, recorded := d.told[k]
		if age := s.Now.Sub(p.at); recorded || age < 0 || age > trayToldWait {
			delete(d.sent, k)
		}
	}
	// What waits for an answer counts as told while it waits.
	view := maps.Clone(d.told)
	for _, p := range d.sent {
		view.Mark(p.t, p.at)
	}
	told, next := tray.Due(s, w, view)
	for _, t := range told {
		d.sentN++
		p := sentTold{t: t, at: s.Now, n: d.sentN}
		if !show(t.Notice, func(shown bool) { d.answered(p, shown) }) {
			next.Unsend(t, d.told)
			continue
		}
		if d.sent == nil {
			d.sent = map[string]sentTold{}
		}
		d.sent[t.Key] = p
	}
	// Kept now is what Due changed besides the balloons: those wait.
	for _, p := range d.sent {
		next.Unsend(p.t, d.told)
	}
	d.keep(next)
}

// answered takes the icon's answer to p: shown, it goes in the record;
// not, it is told the next time.
func (d *trayDeps) answered(p sentTold, shown bool) {
	d.toldMu.Lock()
	defer d.toldMu.Unlock()
	if q, ok := d.sent[p.t.Key]; !ok || q.n != p.n {
		return // given up already, or sent again since
	}
	delete(d.sent, p.t.Key)
	if !shown {
		return
	}
	if err := d.changeTold(func(seen tray.Seen) { seen.Mark(p.t, p.at) }); err != nil && d.logger != nil {
		d.logger.Warn("tray: the record of balloons was not written", "err", err.Error())
	}
}

// keep makes next the record, on disk too when it changed. Keys another
// agent wrote since d.told was read are kept, so nothing it told is told
// twice for it.
func (d *trayDeps) keep(next tray.Seen) {
	if next.Same(d.told) {
		return
	}
	base := d.told
	err := d.changeTold(func(seen tray.Seen) {
		for k := range seen {
			if _, ours := base[k]; ours {
				delete(seen, k)
			}
		}
		for k, at := range next {
			seen[k] = at
		}
	})
	if err != nil && d.logger != nil {
		d.logger.Warn("tray: the record of balloons was not written", "err", err.Error())
	}
}

// markTold puts key in the record: told already (the answer to Check for
// updates said the new version itself, and the icon showed it).
func (d *trayDeps) markTold(key string, s tray.Snapshot) {
	d.toldMu.Lock()
	defer d.toldMu.Unlock()
	err := d.changeTold(func(seen tray.Seen) {
		if _, ok := seen[key]; !ok {
			seen[key] = s.Now
		}
	})
	if err != nil && d.logger != nil {
		d.logger.Warn("tray: the record of balloons was not written", "err", err.Error())
	}
}
