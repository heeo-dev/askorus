package agy

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/heeo-dev/askorus/agent/internal/core"
	"github.com/heeo-dev/askorus/agent/internal/fakecli"
)

func TestListedModels(t *testing.T) {
	out := "Fetching available models...\n" +
		"gemini-3.9-flash-high\tGemini 3.9 Flash (High)\n" +
		"gemini-3.9-flash-low\tGemini 3.9 Flash (Low)\r\n" +
		"gemini-4-hydrogen\tGemini 4 Hydrogen\n" +
		"claude-sonnet-4-6\tClaude Sonnet 4.6 (Thinking)\n"
	got := listedModels([]byte(out))
	if len(got) != 2 || got[0].Name != "gemini-3.9-flash" || !slices.Equal(got[0].Efforts, []string{"low", "high"}) ||
		got[1].Name != "gemini-4-hydrogen" || got[1].Efforts == nil || len(got[1].Efforts) != 0 {
		t.Errorf("got %+v", got)
	}
}

// R-193 (#78): agy 1.5.13 lists only Gemini 4 Hydrogen and refuses
// gemini-3.8-flash, the model every tier used. The tiers ship with
// Hydrogen now, and a Flash model saved on the phone (an own pick, the
// moderator) follows to it instead of failing.
func TestOldFlashFollowsToHydrogen(t *testing.T) {
	got := listedModels([]byte("Fetching available models...\n" + strings.Join(fakecli.AgyModels, "\n") + "\n"))
	if len(got) != 1 || got[0].Name != "gemini-4-hydrogen" || !slices.Equal(got[0].Efforts, []string{"low", "medium", "high", "xhigh"}) {
		t.Fatalf("1.5.13 list = %+v", got)
	}
	a, folder := followAgy(t, fakecli.NewerNone, Options{Follow: true})
	if m := a.AskTiers()[core.TierQuick]; m.Model != "gemini-4-hydrogen" || m.Effort != "low" {
		t.Errorf("quick = %+v", m)
	}
	if n := a.Newer(); len(n) != 0 {
		t.Errorf("Newer = %v", n)
	}
	if m := a.Follow("gemini-3.8-flash"); m != "gemini-4-hydrogen" {
		t.Errorf("Follow(gemini-3.8-flash) = %q", m)
	}
	r, err := ask(t, a, core.AskRequest{Folder: folder, Model: "gemini-3.8-flash", Effort: "high"})
	if err != nil || r.Model != "gemini-4-hydrogen-high" {
		t.Fatalf("ask with the old pick = %+v, %v", r, err)
	}
	if ms := runModels(t); !slices.Equal(ms, []string{"gemini-4-hydrogen-high"}) {
		t.Errorf("ran %q", ms)
	}
}

// #78: the tiers come from the account's own list. A free account has
// only Hydrogen; a paid one gets Neon for standard and deep (agy's own
// default there) and keeps Hydrogen, the fast one, for quick; a list of
// names the agent does not know still gives a model that runs.
func TestTiersFollowThePlan(t *testing.T) {
	for _, c := range []struct {
		plan                  string
		quick, standard, deep core.AskModel
		extra                 []string
	}{
		{fakecli.AgyPlanFree, core.AskModel{Model: hydrogen, Effort: "low"}, core.AskModel{Model: hydrogen, Effort: "medium"}, core.AskModel{Model: hydrogen, Effort: "high"}, nil},
		{fakecli.AgyPlanPaid, core.AskModel{Model: hydrogen, Effort: "low"}, core.AskModel{Model: neon, Effort: "medium"}, core.AskModel{Model: neon, Effort: "high"}, []string{carbon}},
		{fakecli.AgyPlanUnknown, core.AskModel{Model: "gemini-5-xenon", Effort: "low"}, core.AskModel{Model: "gemini-5-xenon", Effort: "low"}, core.AskModel{Model: "gemini-5-xenon", Effort: "high"}, nil},
	} {
		t.Run(c.plan, func(t *testing.T) {
			t.Setenv(fakecli.EnvAgyPlan, c.plan)
			a, folder := followAgy(t, fakecli.NewerNone, Options{Follow: true})
			tiers := a.AskTiers()
			if tiers[core.TierQuick] != c.quick || tiers[core.TierStandard] != c.standard || tiers[core.TierDeep] != c.deep {
				t.Errorf("tiers = %+v", tiers)
			}
			var extra []string
			for _, e := range a.AskExtra() {
				extra = append(extra, e.Model)
			}
			if !slices.Equal(extra, c.extra) {
				t.Errorf("extra = %q, want %q", extra, c.extra)
			}
			for _, x := range c.extra {
				if len(a.AskEfforts()[x]) == 0 {
					t.Errorf("no efforts for extra %s", x)
				}
			}
			if n := a.Newer(); len(n) != 0 {
				t.Errorf("Newer = %v", n)
			}
			want := c.standard.Model + "-" + c.standard.Effort
			if r, err := ask(t, a, core.AskRequest{Folder: folder}); err != nil || r.Model != want {
				t.Fatalf("standard ask = %+v, %v; want %s", r, err, want)
			}
		})
	}
}

// #78: a Neon pick saved on the phone, on an account that has no Neon
// (a plan that ended), runs on the standard tier's model, not refused.
func TestPickTheListLacksRunsOnTheTier(t *testing.T) {
	t.Setenv(fakecli.EnvAgyPlan, fakecli.AgyPlanFree)
	a, folder := followAgy(t, fakecli.NewerNone, Options{Follow: true})
	if m := a.Follow(neon); m != hydrogen {
		t.Errorf("Follow(neon) = %q", m)
	}
	r, err := ask(t, a, core.AskRequest{Folder: folder, Model: neon, Effort: "high"})
	if err != nil || r.Model != hydrogen+"-high" {
		t.Fatalf("ask = %+v, %v", r, err)
	}

	// Without a list read, a pick runs as it is.
	b := New(Options{Path: "x", ConfigDir: t.TempDir()})
	if m := b.Follow(neon); m != neon {
		t.Errorf("no list: Follow(neon) = %q", m)
	}
}

func TestNearestEffort(t *testing.T) {
	for _, c := range []struct {
		want string
		have []string
		got  string
	}{
		{"medium", []string{"low", "medium", "high"}, "medium"},
		{"medium", []string{"low", "high"}, "low"},
		{"high", []string{"low", "medium"}, "medium"},
		{"low", []string{"high", "xhigh"}, "high"},
		{"medium", nil, "medium"},
		{"medium", []string{}, ""},
	} {
		if got := nearestEffort(c.want, c.have); got != c.got {
			t.Errorf("nearestEffort(%q, %q) = %q, want %q", c.want, c.have, got, c.got)
		}
	}
}

// followAgy is an agy on the shared fake with its model list read.
func followAgy(t *testing.T, newer string, o Options) (*Adapter, string) {
	t.Helper()
	plan := os.Getenv(fakecli.EnvAgyPlan) // the test's; Use clears it
	o.Path = fakecli.Use(t, fakecli.RoleAgy)
	t.Setenv(fakecli.EnvAgyPlan, plan)
	t.Setenv(fakecli.EnvNewer, newer)
	o.ConfigDir = t.TempDir()
	a := New(o)
	a.Info(context.Background())
	a.WaitModels(context.Background())
	return a, t.TempDir()
}

func runModels(t *testing.T) []string {
	t.Helper()
	var ms []string
	for _, c := range fakecli.Calls(t) {
		if i := slices.Index(c.Args, "--model"); i >= 0 {
			ms = append(ms, c.Args[i+1])
		}
	}
	return ms
}

// TestFollowNewest (#64): every tier moves to the newest Gemini Flash with
// its level; agent.json's model stays.
func TestFollowNewest(t *testing.T) {
	a, folder := followAgy(t, fakecli.NewerList, Options{Follow: true})
	for tier, level := range map[string]string{core.TierQuick: "low", core.TierStandard: "medium", core.TierDeep: "high"} {
		if m := a.AskTiers()[tier]; m.Model != fakecli.NewerAgy || m.Effort != level {
			t.Errorf("%s = %+v", tier, m)
		}
	}
	if n := a.Newer(); len(n) != 1 || n["gemini-4-hydrogen"] != fakecli.NewerAgy {
		t.Errorf("Newer = %v", n)
	}
	if es := a.AskEfforts()[fakecli.NewerAgy]; !slices.Equal(es, []string{"low", "medium", "high"}) {
		t.Errorf("efforts = %v", es)
	}
	if r, err := ask(t, a, core.AskRequest{Folder: folder}); err != nil || r.Model != fakecli.NewerAgy+"-medium" {
		t.Fatalf("%+v %v", r, err)
	}
	if ms := runModels(t); !slices.Equal(ms, []string{fakecli.NewerAgy + "-medium"}) {
		t.Errorf("ran %q", ms)
	}

	pinned, _ := followAgy(t, fakecli.NewerList, Options{Follow: true, Tiers: map[string]core.AskModel{core.TierDeep: {Model: "gemini-4-hydrogen", Effort: "high"}}})
	if m := pinned.AskTiers()[core.TierDeep]; m.Model != "gemini-4-hydrogen" {
		t.Errorf("agent.json's deep moved: %+v", m)
	}
}

// R-148 (2ho's 0.5.1 review): a request the agent itself refuses runs
// nothing and leaves no model out.
func TestOwnCheckKeepsTheNewerModel(t *testing.T) {
	a, folder := followAgy(t, fakecli.NewerRefuse, Options{Follow: true})
	if _, err := ask(t, a, core.AskRequest{Folder: folder, Tier: core.TierQuick, Effort: "turbo"}); core.ErrorCode(err) != core.ErrCodeBadModel || len(runModels(t)) != 0 {
		t.Fatalf("err %v, ran %q", err, runModels(t))
	}
	if m := a.AskTiers()[core.TierQuick].Model; m != fakecli.NewerAgy {
		t.Errorf("quick = %q: the newer model was left out", m)
	}
}

// TestFollowRefused (#64): a newer model agy does not take is asked again
// with the shipped one, ask and combined answer alike.
func TestFollowRefused(t *testing.T) {
	a, folder := followAgy(t, fakecli.NewerRefuse, Options{Follow: true})
	if r, err := ask(t, a, core.AskRequest{Folder: folder, Tier: core.TierQuick}); err != nil || r.Model != "gemini-4-hydrogen-low" {
		t.Fatalf("%+v %v", r, err)
	}
	if ms := runModels(t); !slices.Equal(ms, []string{fakecli.NewerAgy + "-low", "gemini-4-hydrogen-low"}) {
		t.Errorf("ran %q", ms)
	}
	if m := a.AskTiers()[core.TierQuick].Model; m != "gemini-4-hydrogen" {
		t.Errorf("quick after the refusal = %q", m)
	}

	b, folder := followAgy(t, fakecli.NewerRefuse, Options{Follow: true})
	if r, err := synthesize(t, b, core.SynthRequest{Folder: folder, Model: fakecli.NewerAgy}); err != nil || r.Model != "gemini-4-hydrogen-medium" {
		t.Errorf("synth: %+v %v", r, err)
	}
}
