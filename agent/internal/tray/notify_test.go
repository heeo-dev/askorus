package tray

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

// R-242: what the icon tells by itself, once for each thing (decision O).

var notifyNow = time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)

func notifySnap() Snapshot {
	return Snapshot{Lang: LangEn, Now: notifyNow, Tailnet: Tailnet{SignedIn: true}}
}

// dueTexts runs Due and gives the balloons' texts.
func dueTexts(s Snapshot, w Watch, seen Seen) ([]string, Seen) {
	ns, next := Due(s, w, seen)
	var out []string
	for _, n := range ns {
		out = append(out, n.Notice.Text)
	}
	return out, next
}

// restart is the record written to the agent folder and read back.
func restart(t *testing.T, seen Seen) Seen {
	b, err := json.Marshal(seen)
	if err != nil {
		t.Fatal(err)
	}
	var back Seen
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	return back
}

func TestDueKeyExpiry(t *testing.T) {
	for _, c := range []struct {
		left time.Duration
		want string // "" when nothing is due
	}{
		{8 * 24 * time.Hour, ""},
		{KeyWarn + time.Second, ""},
		{KeyWarn, "ends on"}, // 7 days exactly
		{3 * 24 * time.Hour, "ends on"},
		{KeyLastDay + time.Second, "ends on"},
		{KeyLastDay, "ends on"}, // 1 day exactly: the second balloon
		{time.Hour, "ends on"},
		{0, ""}, // ended: the sign-in step says so
		{-time.Hour, ""},
	} {
		s := notifySnap()
		s.Tailnet.KeyExpiry = notifyNow.Add(c.left)
		got, _ := dueTexts(s, Watch{}, nil)
		if (c.want == "") != (len(got) == 0) || (c.want != "" && !strings.Contains(got[0], c.want)) {
			t.Errorf("%v left: %q", c.left, got)
		}
	}

	// 7 days, again, after a restart, 1 day, again: two balloons in all.
	s := notifySnap()
	end := notifyNow.Add(6 * 24 * time.Hour)
	s.Tailnet.KeyExpiry = end
	shown := 0
	var seen Seen
	for _, now := range []time.Time{notifyNow, notifyNow.Add(time.Hour), end.Add(-20 * time.Hour), end.Add(-time.Hour)} {
		s.Now = now
		got, next := dueTexts(s, Watch{}, restart(t, seen))
		shown += len(got)
		seen = next
	}
	if shown != 2 {
		t.Errorf("%d balloons for one sign-in", shown)
	}
	// A new sign-in has its own end: told again.
	s.Tailnet.KeyExpiry = end.Add(180 * 24 * time.Hour)
	s.Now = s.Tailnet.KeyExpiry.Add(-2 * 24 * time.Hour)
	if got, _ := dueTexts(s, Watch{}, seen); len(got) != 1 {
		t.Errorf("a new sign-in: %q", got)
	}
	// Signed out for a moment (the node starts again): nothing, and the
	// record keeps what was told.
	s = notifySnap()
	s.Tailnet = Tailnet{}
	if got, next := dueTexts(s, Watch{}, seen); len(got) != 0 || !next.Same(seen) {
		t.Errorf("signed out: %q", got)
	}
}

func TestDueAIs(t *testing.T) {
	s := notifySnap()
	ends := notifyNow.Add(3 * 24 * time.Hour)
	steps := []struct {
		state string
		want  string
	}{
		{AISignedOut, ""}, // never signed in here: the setup window's to show
		{AIReady, ""},
		{AIReady, ""},
		{AIExpiring, "Claude Code sign-in ends soon"},
		{AIExpiring, ""}, // the same end
		{AISignedOut, "Claude Code sign-in has ended"},
		{AISignedOut, ""},
		{AIMissing, ""}, // not read: nothing changes
		{AIReady, ""},
		{AIExpiring, "ends soon"}, // signed in again, ending again
		{AIReady, ""},
		{AISignedOut, "has ended"},
	}
	var seen Seen
	for i, st := range steps {
		s.AIs = []AI{{ID: "claude", State: st.state, LoginEnds: ends}}
		if i == 9 {
			ends = ends.Add(30 * 24 * time.Hour)
			s.AIs[0].LoginEnds = ends
		}
		got, next := dueTexts(s, Watch{}, restart(t, seen))
		if (st.want == "") != (len(got) == 0) || (st.want != "" && (len(got) != 1 || !strings.Contains(got[0], st.want))) {
			t.Errorf("step %d (%s): %q", i, st.state, got)
		}
		seen = next
	}
	// One whose sign-in end is not known is told once all the same.
	s.AIs = []AI{{ID: "codex", State: AIReady}}
	_, seen = dueTexts(s, Watch{}, nil)
	s.AIs = []AI{{ID: "codex", State: AIExpiring}}
	got, seen := dueTexts(s, Watch{}, seen)
	again, _ := dueTexts(s, Watch{}, restart(t, seen))
	if len(got) != 1 || len(again) != 0 {
		t.Errorf("no end known: %q, then %q", got, again)
	}
}

func TestDuePairUpdate(t *testing.T) {
	s := notifySnap()
	got, seen := dueTexts(s, Watch{Pairs: []string{"p1"}}, nil)
	if len(got) != 1 || !strings.Contains(got[0], "waits to pair") {
		t.Errorf("pair: %q", got)
	}
	if got, seen = dueTexts(s, Watch{Pairs: []string{"p1", "p2"}}, seen); len(got) != 1 {
		t.Errorf("a second request: %q", got)
	}
	if got, _ = dueTexts(s, Watch{Pairs: []string{"p1", "p2"}}, restart(t, seen)); len(got) != 0 {
		t.Errorf("the same requests: %q", got)
	}

	// A new version: once for each version, not while an update runs.
	s.Update = Update{On: true, Can: true, Current: "0.7.0", Latest: "0.7.1", Newer: true, Running: true}
	if got, _ = dueTexts(s, Watch{}, nil); len(got) != 0 {
		t.Errorf("while updating: %q", got)
	}
	s.Update.Running = false
	for _, off := range []Update{{Can: true}, {On: true}} {
		u := s.Update
		u.On, u.Can = off.On, off.Can
		s2 := s
		s2.Update = u
		if got, _ = dueTexts(s2, Watch{}, nil); len(got) != 0 {
			t.Errorf("updates off or not possible (%+v): %q", u, got)
		}
	}
	s.Update.Running = false
	got, seen = dueTexts(s, Watch{}, nil)
	if len(got) != 1 || !strings.Contains(got[0], "0.7.1") {
		t.Errorf("newer: %q", got)
	}
	if got, _ = dueTexts(s, Watch{}, restart(t, seen)); len(got) != 0 {
		t.Errorf("the same version: %q", got)
	}
	s.Update.Latest = "0.7.2"
	if got, _ = dueTexts(s, Watch{}, seen); len(got) != 1 || !strings.Contains(got[0], "0.7.2") {
		t.Errorf("the next version: %q", got)
	}
	// Check for updates answered already: the record has the key.
	s.Update.Latest = "0.7.3"
	if got, _ = dueTexts(s, Watch{}, Seen{NewerKey("0.7.3"): notifyNow}); len(got) != 0 {
		t.Errorf("answered already: %q", got)
	}

	// How an update ended: done, rolled back; once each; not when old, and
	// not for the other states.
	s = notifySnap()
	for _, c := range []struct {
		r    UpdateResult
		want string
	}{
		{UpdateResult{To: "0.7.1", State: ResultDone, At: notifyNow.Add(-time.Minute)}, "updated to 0.7.1"},
		{UpdateResult{To: "0.7.1", State: ResultRolledBack, At: notifyNow.Add(-time.Minute)}, "0.7.1 did not come up"},
		{UpdateResult{To: "0.7.1", State: ResultDone, At: notifyNow.Add(-2 * 24 * time.Hour)}, ""},
		{UpdateResult{To: "0.7.1", State: "finishing", At: notifyNow}, ""},
		{UpdateResult{To: "0.7.1", State: "failed", At: notifyNow}, ""},
		{UpdateResult{}, ""},
	} {
		got, seen := dueTexts(s, Watch{Result: c.r}, nil)
		if (c.want == "") != (len(got) == 0) || (c.want != "" && !strings.Contains(got[0], c.want)) {
			t.Errorf("%+v: %q", c.r, got)
		}
		if again, _ := dueTexts(s, Watch{Result: c.r}, restart(t, seen)); len(again) != 0 {
			t.Errorf("%+v again: %q", c.r, again)
		}
	}
}

// The record does not grow without end: what was told long ago goes.
func TestDueForgets(t *testing.T) {
	s := notifySnap()
	seen := Seen{"pair:old": notifyNow.Add(-seenKeep - time.Hour), "pair:new": notifyNow.Add(-time.Hour), "ai-ready:codex": notifyNow.Add(-seenKeep - time.Hour)}
	_, next := Due(s, Watch{}, seen)
	if _, ok := next["pair:old"]; ok {
		t.Error("an old key was kept")
	}
	for _, k := range []string{"pair:new", "ai-ready:codex"} {
		if _, ok := next[k]; !ok {
			t.Errorf("%s was dropped", k)
		}
	}
	if _, ok := seen["pair:old"]; !ok {
		t.Error("Due changed the record it was given")
	}
}

// A balloon that did not reach the icon is told the next time (Unsend),
// the AI's flag with it; the record stays at SeenMax keys, the newest.
func TestDueUnsendAndCap(t *testing.T) {
	s := notifySnap()
	s.AIs = []AI{{ID: "claude", State: AIReady}}
	_, seen := Due(s, Watch{}, nil)
	s.AIs[0].State = AISignedOut
	told, next := Due(s, Watch{}, seen)
	if len(told) != 1 {
		t.Fatalf("told %+v", told)
	}
	next.Unsend(told[0], seen)
	if again, _ := Due(s, Watch{}, next); len(again) != 1 || again[0].Notice != told[0].Notice {
		t.Fatalf("not told again: %+v", again)
	}
	big := Seen{"ai-ready:codex": notifyNow.Add(-time.Hour)}
	for i := range SeenMax + 50 {
		big["pair:"+strconv.Itoa(i)] = notifyNow.Add(time.Duration(i-SeenMax-50) * time.Minute)
	}
	_, capped := Due(notifySnap(), Watch{}, big)
	if len(capped) != SeenMax {
		t.Fatalf("%d keys", len(capped))
	}
	if _, ok := capped["ai-ready:codex"]; !ok {
		t.Error("the AI flag was dropped")
	}
	if _, ok := capped["pair:0"]; ok {
		t.Error("the oldest key was kept")
	}
	if _, ok := capped["pair:"+strconv.Itoa(SeenMax+49)]; !ok {
		t.Error("the newest key was dropped")
	}
}
