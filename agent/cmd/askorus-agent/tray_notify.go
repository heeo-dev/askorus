package main

// The balloons the icon shows by itself, once for each thing (#59,
// decision O, tray.Due). What was told is kept in the agent folder, so the
// agent started again does not tell it again.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/config"
	"github.com/heeo-dev/askorus/agent/internal/tray"
	"github.com/heeo-dev/askorus/agent/internal/update"
)

// trayToldFile is the record of what the icon told, and of what it is
// telling now.
const trayToldFile = "tray-told.json"

// trayToldMax is the largest record read; a larger one (or a broken one)
// is started again (#89 review). tray.SeenMax keys stay well under it.
const trayToldMax = 256 << 10

// trayToldLock is the lock around reading and changing the record: two
// agents may share the folder (`serve -port` with another port), and the
// agent an update replaces ends only a moment before the new one starts
// (#89 second and third review). The operating system lets it go when its
// holder ends.
const trayToldLock = "tray-told.lock"

// trayToldLockWait is how long a change waits for the lock.
var trayToldLockWait = 2 * time.Second

// trayToldWait is how long a balloon being sent waits for the icon's
// answer that Windows took it; one with no answer by then is told again.
var trayToldWait = time.Minute

// trayToldSendingMax is the most balloons being sent the record keeps.
const trayToldSendingMax = 64

var errToldBusy = errors.New("the record of balloons is locked by another agent")

// writeTold writes the record; tests make it fail.
var writeTold = config.WriteFileAtomic

// toldRecord is the file: what was shown (Told, by key) and what is being
// sent (Sending, by the same key), for both the balloons told by
// themselves and the answer to Check for updates (#89 third review).
type toldRecord struct {
	Told    tray.Seen             `json:"told"`
	Sending map[string]toldSender `json:"sending,omitempty"`
}

// toldSender is a balloon being sent.
type toldSender struct {
	At time.Time `json:"at"`
	// By names the sending (process and number): only its own answer
	// takes the mark away.
	By string `json:"by"`
	// Restore is the key it takes away once shown (an AI's ended
	// sign-in takes the AI's signed-in mark).
	Restore string `json:"restore,omitempty"`
}

// toldEntry is one sending of a balloon by this agent.
type toldEntry struct {
	key string
	toldSender
}

// loadRecord reads the record; a missing, too large or broken one is
// empty. A record of the older form (only what was told) is read too.
func loadRecord(dir string) toldRecord {
	r := toldRecord{Told: tray.Seen{}, Sending: map[string]toldSender{}}
	f, err := os.Open(filepath.Join(dir, trayToldFile))
	if err != nil {
		return r
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, trayToldMax+1))
	if err != nil || len(b) > trayToldMax {
		return r
	}
	var got toldRecord
	if json.Unmarshal(b, &got) == nil && got.Told != nil {
		r.Told = got.Told
		for k, e := range got.Sending {
			r.Sending[k] = e
		}
		return r
	}
	var old tray.Seen
	if json.Unmarshal(b, &old) == nil && old != nil {
		if _, isNew := old["told"]; !isNew {
			r.Told = old
		}
	}
	return r
}

// loadTold is what the record says was shown.
func loadTold(dir string) tray.Seen { return loadRecord(dir).Told }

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

// record changes the record under its lock, read just before, and writes
// it when it changed. What the icon showed and was not written yet goes in
// first. The caller holds d.toldMu.
func (d *trayDeps) record(change func(r *toldRecord)) error {
	unlock, err := lockTold(d.dir)
	if err != nil {
		return err
	}
	defer unlock()
	r := loadRecord(d.dir)
	before, _ := json.Marshal(r)
	for _, e := range d.unsaved {
		r.shown(e)
	}
	change(&r)
	r.Told = r.Told.Capped()
	after, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if !bytes.Equal(before, after) {
		b, err := json.MarshalIndent(r, "", "  ")
		if err != nil {
			return err
		}
		if err := writeTold(filepath.Join(d.dir, trayToldFile), append(b, '\n')); err != nil {
			return err
		}
	}
	clear(d.unsaved)
	return nil
}

// expire takes away what has waited for its answer too long (told again).
// The agents' clocks are read at other moments, so a mark a little ahead
// of now is fine; one far ahead (the clock went back) goes too.
func (r *toldRecord) expire(now time.Time) {
	for k, e := range r.Sending {
		if age := now.Sub(e.At); age < -trayToldWait || age > trayToldWait {
			delete(r.Sending, k)
		}
	}
}

// send marks e as being sent; false when the record holds too many.
func (r *toldRecord) send(e toldEntry) bool {
	if len(r.Sending) >= trayToldSendingMax {
		return false
	}
	r.Sending[e.key] = e.toldSender
	return true
}

// unsend takes e's mark away, if it is still e's.
func (r *toldRecord) unsend(e toldEntry) {
	if cur, ok := r.Sending[e.key]; ok && cur.By == e.By {
		delete(r.Sending, e.key)
	}
}

// shown puts e in what was shown.
func (r *toldRecord) shown(e toldEntry) {
	r.unsend(e)
	r.Told[e.key] = e.At
	if e.Restore != "" {
		delete(r.Told, e.Restore)
	}
}

// entry is a new sending of key by this agent. The caller holds d.toldMu.
func (d *trayDeps) entry(key, restore string, at time.Time) toldEntry {
	d.sendN++
	return toldEntry{key: key, toldSender: toldSender{At: at, By: fmt.Sprintf("%d.%d", os.Getpid(), d.sendN), Restore: restore}}
}

// due shows with show what the icon tells now in s, each thing once. Under
// the record's lock it reads the record, decides, and marks what it sends
// as being sent; the icon's answers come outside the lock (#89 third
// review). A balloon goes in what was shown only once the icon says
// Windows took it; one not sent, not shown or not answered within
// trayToldWait is told the next time.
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
	var told []tray.Told
	var sends []toldEntry
	d.toldMu.Lock()
	err := d.record(func(r *toldRecord) {
		r.expire(s.Now)
		// What is being sent counts as told while it waits.
		view := maps.Clone(r.Told)
		for k, e := range r.Sending {
			view[k] = e.At
			if e.Restore != "" {
				delete(view, e.Restore)
			}
		}
		var next tray.Seen
		told, next = tray.Due(s, w, view)
		// Kept now is what Due changed besides the balloons, which wait.
		unsend := func(key, restore string) {
			delete(next, key)
			if at, ok := r.Told[restore]; ok && restore != "" {
				next[restore] = at
			}
		}
		for k, e := range r.Sending {
			unsend(k, e.Restore)
		}
		kept := told[:0]
		for _, t := range told {
			unsend(t.Key, t.Restore())
			e := d.entry(t.Key, t.Restore(), s.Now)
			if r.send(e) {
				kept = append(kept, t)
				sends = append(sends, e)
			}
		}
		told = kept
		r.Told = next
	})
	d.toldMu.Unlock()
	if err != nil {
		d.warnTold(err)
		return // nothing sent: told the next time
	}
	for i, t := range told {
		e := sends[i]
		if !show(t.Notice, func(shown bool) { d.answered(e, shown) }) {
			d.answered(e, false)
		}
	}
}

// answered takes the icon's answer to e. Shown, it goes in what was shown
// (when the record cannot be written, it is written the next time and not
// shown again); not shown, its mark goes and it is told the next time.
func (d *trayDeps) answered(e toldEntry, shown bool) {
	d.toldMu.Lock()
	defer d.toldMu.Unlock()
	err := d.record(func(r *toldRecord) {
		if shown {
			r.shown(e)
		} else {
			r.unsend(e)
		}
	})
	if err != nil {
		d.warnTold(err)
		if shown {
			if d.unsaved == nil {
				d.unsaved = map[string]toldEntry{}
			}
			d.unsaved[e.key] = e
		}
	}
}

// reserve marks the balloon of key as being sent for Check for updates:
// false when it is on its way already. It is the person's answer, so one
// shown before is shown again, and when the record cannot be read it is
// shown all the same (not recorded).
func (d *trayDeps) reserve(key string) (bool, func(bool)) {
	now := time.Now()
	d.toldMu.Lock()
	defer d.toldMu.Unlock()
	var e toldEntry
	sending := false
	err := d.record(func(r *toldRecord) {
		r.expire(now)
		if _, sending = r.Sending[key]; sending {
			return
		}
		e = d.entry(key, "", now)
		r.send(e)
	})
	switch {
	case err != nil:
		d.warnTold(err)
		return true, nil
	case sending:
		return false, nil
	}
	return true, func(shown bool) { d.answered(e, shown) }
}

func (d *trayDeps) warnTold(err error) {
	if d.logger != nil {
		d.logger.Warn("tray: the record of balloons was not written", "err", err.Error())
	}
}
