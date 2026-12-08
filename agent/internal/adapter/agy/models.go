package agy

// The newest model of the tiers' line (#64). `agy models` lists the models
// agy can use, one a line: the name with its thinking level, a tab and a
// label ("gemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)", 1.5.13 on
// 2026-12-02; 1.5.11 listed "gemini-3.8-flash-low"). The agent keeps the
// Gemini names and their levels.

import (
	"context"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/core"
	"github.com/heeo-dev/askorus/agent/internal/proc"
)

// modelsArgs is the only command the list runs.
var modelsArgs = []string{"models"}

const modelsTimeout = 30 * time.Second

// Which Gemini models an account gets depends on its plan (#78, the
// Antigravity docs' 'Choose a model' on 2026-12-02): Gemini 4 Hydrogen on
// every plan ("fast, everyday" work, the default of Free and Google AI
// Plus); Gemini 4 Neon (the strongest, the default where it is offered)
// and Gemini 4 Carbon on paid Google AI Pro and Ultra; older Flash models
// only on Enterprise. So the tiers are picked from the account's own
// `agy models` list, not fixed.
const (
	hydrogen = "gemini-4-hydrogen"
	neon     = "gemini-4-neon"
	carbon   = "gemini-4-carbon"
)

// lines are the model lines the agent knows, each followed to its newest
// version. Flash and Hydrogen are one line, so a Flash model saved on the
// phone (an own pick, the moderator) goes to Hydrogen now that agy offers
// no Flash but on Enterprise.
var lines = []core.Line{
	{Base: hydrogen, Re: regexp.MustCompile(`^gemini-([0-9]+(?:\.[0-9]+)*)-(?:flash|hydrogen)$`)},
	{Base: neon, Re: regexp.MustCompile(`^gemini-([0-9]+(?:\.[0-9]+)*)-neon$`)},
	{Base: carbon, Re: regexp.MustCompile(`^gemini-([0-9]+(?:\.[0-9]+)*)-carbon$`)},
}

// tierLines are the lines each tier takes, the first one listed wins:
// quick is the fast model; standard and deep the strongest the plan
// offers, as agy itself starts with Neon where it has it. A Free account
// lists only Hydrogen, so every tier is Hydrogen there (low, medium, high).
var tierLines = map[string][]string{
	core.TierQuick:    {hydrogen},
	core.TierStandard: {neon, hydrogen},
	core.TierDeep:     {neon, carbon, hydrogen},
}

// pickTier is the model tier runs with at effort, from the account's
// list: the first of tierLines' lines it lists (the newest of that line),
// else any Gemini model it lists. Without a list, the shipped model.
func (a *Adapter) pickTier(tier string, m core.AskModel) core.AskModel {
	models := a.follow.Models()
	if len(models) == 0 {
		m.Model = a.follow.Newest(m.Model, m.Effort)
		return m
	}
	for _, base := range tierLines[tier] {
		if name := a.follow.Newest(base, ""); a.follow.Has(name) {
			return core.AskModel{Model: name, Effort: nearestEffort(m.Effort, a.follow.Efforts(name))}
		}
	}
	// A list of models the agent does not know yet (a new name): one that
	// takes the tier's level, else the first.
	pick := models[0]
	for _, lm := range models {
		if lm.Efforts == nil || slices.Contains(lm.Efforts, m.Effort) {
			pick = lm
			break
		}
	}
	return core.AskModel{Model: pick.Name, Effort: nearestEffort(m.Effort, pick.Efforts)}
}

// nearestEffort is want when the model takes it (or its list does not
// say), else the level it takes nearest to want, the lower on a tie; ""
// when it takes none.
func nearestEffort(want string, have []string) string {
	if have == nil || slices.Contains(have, want) {
		return want
	}
	if len(have) == 0 {
		return ""
	}
	rank := func(e string) int { return slices.Index(effortOrder, e) }
	best := have[0]
	for _, e := range have[1:] {
		d, bd := abs(rank(e)-rank(want)), abs(rank(best)-rank(want))
		if d < bd || (d == bd && rank(e) < rank(best)) {
			best = e
		}
	}
	return best
}

// effortOrder is agy's levels from least to most thinking.
var effortOrder = []string{"low", "medium", "high", "xhigh", "max"}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// AskExtra lists the account's other Gemini models (Carbon on a paid plan,
// or Hydrogen when the tiers use Neon) for an own pick or the moderator
// (core.ExtraLister, #65). Neon and Carbon use more of the plan than
// Hydrogen, but the plans that have them are the ones with the large
// quotas, so none is marked heavy.
func (a *Adapter) AskExtra() []core.ExtraModel {
	tiers := a.AskTiers()
	var out []core.ExtraModel
	for _, lm := range a.follow.Models() {
		used := false
		for _, m := range tiers {
			used = used || m.Model == lm.Name
		}
		if !used {
			out = append(out, core.ExtraModel{Model: lm.Name})
		}
	}
	return out
}

// listedModels reads `agy models`: each Gemini model with the levels it is
// listed with. A name without a level is a model that takes none.
func listedModels(out []byte) []core.ListedModel {
	levels := map[string][]string{}
	var order []string
	for _, line := range strings.Split(string(out), "\n") {
		name, _, _ := strings.Cut(strings.TrimSpace(line), "\t")
		name = strings.TrimSpace(name)
		if !modelRe.MatchString(name) || !core.ValidAskModel(name) {
			continue // "Fetching available models...", other companies' models
		}
		base, level := name, ""
		for e := range efforts {
			if strings.HasSuffix(name, "-"+e) {
				base, level = strings.TrimSuffix(name, "-"+e), e
				break
			}
		}
		if _, seen := levels[base]; !seen {
			levels[base] = []string{}
			order = append(order, base)
		}
		if level != "" {
			levels[base] = append(levels[base], level)
		}
	}
	list := make([]core.ListedModel, 0, len(order))
	for _, b := range order {
		list = append(list, core.ListedModel{Name: b, Efforts: core.SortEfforts(levels[b])})
	}
	return list
}

// listModels runs the list in agy's own folder.
func (a *Adapter) listModels(ctx context.Context) ([]core.ListedModel, error) {
	exe, exeErr := a.found.Get() // one lookup for the whole call (#89 second review)
	if exeErr != nil {
		return nil, exeErr
	}
	ctx, cancel := context.WithTimeout(ctx, modelsTimeout)
	defer cancel()
	res, err := proc.Run(ctx, proc.Cmd{Exe: exe, Dir: filepath.Dir(exe), Args: modelsArgs})
	if err != nil || res.ExitCode != 0 {
		return nil, err
	}
	return listedModels(res.Stdout), nil
}

// askCheck is the agent's own check of a model and effort, before agy
// runs. A request it refuses never leaves a newer model out (2ho's 0.5.1
// review); only agy's own refusal does.
func askCheck(model, effort string) error {
	switch {
	case !modelRe.MatchString(model):
		return core.Fail(core.ErrCodeBadModel, model)
	case effort != "" && !efforts[effort]:
		return core.Fail(core.ErrCodeBadModel, "effort "+effort)
	}
	return nil
}

// Follow returns the model to run for a model the phone picked
// (core.Following): the newest of its line, and the standard tier's model
// when the account's list does not have it (a Neon pick on an account
// that has no Neon any more, #78), so the question is not refused.
func (a *Adapter) Follow(model string) string {
	tiers := a.AskTiers()
	m := core.FollowPick(tiers, a.follow, model)
	if len(a.follow.Models()) > 0 && !a.follow.Has(m) {
		return tiers[core.TierStandard].Model
	}
	return m
}

// Newer maps each shipped tier model to the newer one a tier uses now
// (core.Following).
func (a *Adapter) Newer() map[string]string { return core.NewerTiers(a.AskTiers(), a.follow) }

// WaitModels waits for a model list that runs (Info starts one), or until
// ctx ends: for a command that runs once, and for tests.
func (a *Adapter) WaitModels(ctx context.Context) { a.follow.Wait(ctx) }
