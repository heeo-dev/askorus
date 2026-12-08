package tray

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The balloons the icon shows by itself (part 29, decision O), each once
// for the same thing: the Tailscale sign-in that ends in 7 days and in 1
// day, an AI whose sign-in ends soon or has ended (as check sees it), a
// phone that waits to pair (with the window that asks), a new version (once
// for each version) and how an update ended (done, rolled back). The
// record of what was told is kept in the agent folder, so the agent started
// again does not tell it again.

// Seen is the record of what was told: a key for each thing, and when.
type Seen map[string]time.Time

// KeyLastDay is when the second balloon about the Tailscale sign-in comes.
const KeyLastDay = 24 * time.Hour

// seenKeep is how long a told thing is remembered. Each key names its own
// thing (a sign-in's end, a version, a pairing request), so the same thing
// never comes back after that.
const seenKeep = 60 * 24 * time.Hour

// The update ends Due tells about, as the update record names them.
const (
	ResultDone       = "done"
	ResultRolledBack = "rolled-back"
)

// resultFresh is how old an update's end may be to be told: one the agent
// saw long ago is not news.
const resultFresh = 24 * time.Hour

// Watch is what Due looks at besides the snapshot.
type Watch struct {
	// Pairs are the ids of the pairing requests that wait for an answer.
	Pairs []string
	// Result is how the last update ended ("" State when there is none).
	Result UpdateResult
}

// UpdateResult is the last update's record.
type UpdateResult struct {
	To    string
	State string // ResultDone, ResultRolledBack or another (not told)
	At    time.Time
}

// NewerKey is the record's key for the new version v: told once, by Due or
// by the answer to Check for updates.
func NewerKey(v string) string { return "newer:" + v }

// Told is one thing Due tells: its balloon, the record's key for it and,
// for an AI's ended sign-in, the key Due took away with it (Unsend).
type Told struct {
	Notice  Notice
	Key     string
	restore string
}

// Restore is the key Due took away with t ("" when none).
func (t Told) Restore() string { return t.restore }

// Unsend takes t out of next when its balloon did not reach the icon, so
// it is told the next time; before is the record Due was given.
func (next Seen) Unsend(t Told, before Seen) {
	delete(next, t.Key)
	if at, ok := before[t.restore]; ok && t.restore != "" {
		next[t.restore] = at
	}
}

// Mark puts t in seen as told at at: its key, and the key Due took away
// with it gone (an AI's ended sign-in).
func (seen Seen) Mark(t Told, at time.Time) {
	seen[t.Key] = at
	if t.restore != "" {
		delete(seen, t.restore)
	}
}

// SeenMax is the most keys the record keeps; the oldest go first (the AI
// flags last). Each key is a few dozen bytes.
const SeenMax = 500

// Capped is seen with at most SeenMax keys.
func (seen Seen) Capped() Seen {
	if len(seen) <= SeenMax {
		return seen
	}
	keys := slices.Collect(maps.Keys(seen))
	flag := func(k string) bool { return strings.HasPrefix(k, "ai-ready:") || strings.HasPrefix(k, "ai-out:") }
	slices.SortFunc(keys, func(a, b string) int {
		if fa, fb := flag(a), flag(b); fa != fb {
			if fa {
				return 1
			}
			return -1
		}
		return seen[a].Compare(seen[b])
	})
	out := Seen{}
	for _, k := range keys[len(keys)-SeenMax:] {
		out[k] = seen[k]
	}
	return out
}

// Due is what to tell now in s and w that seen has not had, and the record
// after it (seen itself is not changed). The caller shows each and takes
// back (Unsend) what did not reach the icon before it keeps the record.
func Due(s Snapshot, w Watch, seen Seen) ([]Told, Seen) {
	now := s.Now
	next := Seen{}
	for k, at := range seen {
		if strings.HasPrefix(k, "ai-ready:") || strings.HasPrefix(k, "ai-out:") || now.Sub(at) < seenKeep {
			next[k] = at
		}
	}
	var out []Told
	once := func(key, kind, arg string) bool {
		if _, ok := next[key]; ok {
			return false
		}
		next[key] = now
		out = append(out, Told{Notice: Note(s.Lang, kind, arg), Key: key})
		return true
	}

	if t := s.Tailnet; t.SignedIn && !t.KeyExpiry.IsZero() {
		left := t.KeyExpiry.Sub(now)
		end := strconv.FormatInt(t.KeyExpiry.Unix(), 10)
		date := t.KeyExpiry.Local().Format("2006-01-02 15:04")
		switch {
		case left <= 0:
		case left <= KeyLastDay:
			once("key-1d:"+end, NoteKeyEnds, date)
		case left <= KeyWarn:
			once("key-7d:"+end, NoteKeyEnds, date)
		}
	}

	for _, a := range s.AIs {
		readyKey, outKey := "ai-ready:"+a.ID, "ai-out:"+a.ID
		switch a.State {
		case AIReady, AIExpiring:
			if _, ok := next[readyKey]; !ok {
				next[readyKey] = now
			}
			delete(next, outKey)
			if a.State == AIReady {
				for k := range next {
					if strings.HasPrefix(k, "ai-ends:"+a.ID+":") {
						delete(next, k)
					}
				}
				break
			}
			end := "0"
			if !a.LoginEnds.IsZero() {
				end = strconv.FormatInt(a.LoginEnds.Unix(), 10)
			}
			once("ai-ends:"+a.ID+":"+end, NoteAIEnds, AIName(a.ID))
		case AISignedOut:
			// Told only when it was signed in before: an AI never signed
			// in on this PC is the setup window's to show.
			if _, ok := next[readyKey]; ok {
				delete(next, readyKey)
				if once(outKey, NoteAISignedOut, AIName(a.ID)) {
					out[len(out)-1].restore = readyKey
				}
			}
		}
	}

	for _, id := range w.Pairs {
		once("pair:"+id, NotePairAsks, "")
	}

	// Only where the menu can update to it, as the balloon says.
	if u := s.Update; u.Newer && u.Latest != "" && u.On && u.Can && !u.Running {
		once(NewerKey(u.Latest), NoteNewer, u.Latest)
	}

	if r := w.Result; r.To != "" && now.Sub(r.At) >= 0 && now.Sub(r.At) < resultFresh {
		key := "update:" + r.State + ":" + r.To + ":" + strconv.FormatInt(r.At.Unix(), 10)
		switch r.State {
		case ResultDone:
			once(key, NoteUpdated, r.To)
		case ResultRolledBack:
			once(key, NoteRolledBack, r.To)
		}
	}
	return out, next.Capped()
}

// Same reports whether a and b hold the same keys and times.
func (a Seen) Same(b Seen) bool {
	return maps.EqualFunc(a, b, func(x, y time.Time) bool { return x.Equal(y) })
}
