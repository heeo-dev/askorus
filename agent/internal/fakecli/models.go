package fakecli

// The model lists (#64): `codex debug models` (not recorded, like
// --version), and a newer model of a line in each AI's list.

import (
	"fmt"
	"os"
	"slices"
	"strings"
)

// EnvNewer: "none" (the default) the lists hold the models the agent
// ships with; "list" a newer model of a line is listed too and answers;
// "refuse" it is listed but the AI refuses it when asked (codex
// model_not_found, OpenCode "Variant unavailable", agy not a known model).
// One value for every AI or per AI, as "codex=list,opencode=refuse".
const EnvNewer = "ASKORUS_FAKECLI_NEWER"

// Modes of ASKORUS_FAKECLI_NEWER.
const (
	NewerNone   = "none"
	NewerList   = "list"
	NewerRefuse = "refuse"
)

// NewerModes lists them.
var NewerModes = []string{NewerNone, NewerList, NewerRefuse}

// The newer model of a line in each list.
const (
	NewerCodex    = "gpt-6.2-sol"                     // Sol, after gpt-6.1-sol
	NewerOpenCode = "opencode-go/deepseek-v4.2-flash" // Flash, after v4.1
	NewerAgy      = "gemini-4.1-hydrogen"             // Hydrogen, after 4
)

func newerMode(role string) (string, error) {
	return pick(os.Getenv(EnvNewer), role, NewerNone, func(v string) bool { return slices.Contains(NewerModes, v) })
}

// refusesNewer reports whether role refuses model: it is role's newer
// model (with or without a variant or level) and the mode is refuse.
func refusesNewer(role, model string) bool {
	mode, _ := newerMode(role)
	if mode != NewerRefuse {
		return false
	}
	switch role {
	case RoleCodex:
		return model == NewerCodex
	case RoleOpenCode:
		base, _, _ := strings.Cut(model, "#")
		return base == NewerOpenCode
	case RoleAgy:
		return strings.HasPrefix(model, NewerAgy)
	}
	return false
}

// codexLevels are the efforts of a model in Codex's catalog.
func codexLevels(es ...string) []map[string]string {
	out := make([]map[string]string, len(es))
	for i, e := range es {
		out[i] = map[string]string{"effort": e, "description": "level " + e}
	}
	return out
}

// codexModels prints `codex debug models`: the catalog as Codex 0.171.0
// does, with the fields the agent reads and some it drops.
func codexModels() int {
	mode, err := newerMode(RoleCodex)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakecli:", err)
		return 2
	}
	all := []string{"low", "medium", "high", "xhigh", "max", "ultra"}
	model := func(slug, vis string, es ...string) map[string]any {
		return map[string]any{"slug": slug, "display_name": strings.ToUpper(slug), "visibility": vis,
			"supported_reasoning_levels": codexLevels(es...), "base_instructions": "You are Codex."}
	}
	var models []map[string]any
	if mode != NewerNone {
		models = append(models, model(NewerCodex, "list", all...))
	}
	models = append(models,
		model("gpt-6.2-astra", "list", all...), // the extra model (#65)
		model("gpt-6.1-terra", "list", all...),
		model("gpt-reserve", "hide", all[:5]...),
		model("gpt-6.1-sol", "list", all...),
		model("gpt-6-sol", "list", all...),
		model("gpt-6-luna", "list", all[:5]...),
		model("codex-auto-review", "hide", all[:5]...),
	)
	printJSON(map[string]any{"models": models})
	return 0
}

// codexRefused is the error codex prints for a model it does not take.
func codexRefused(model string) int {
	inner := fmt.Sprintf(`{"type":"error","status":400,"error":{"type":"invalid_request_error","message":"The '%s' model is not supported when using Codex with a ChatGPT account.","code":"model_not_found"}}`, model)
	return codexFail(inner)
}

// EnvAgyPlan is the plan the fake agy's account is on, which sets what
// `agy models` lists (#78): "free" (the default) AgyModels, Hydrogen only;
// "paid" Neon and Carbon too (AgyPaidModels, as the docs give a paid
// Google AI Pro plan); "unknown" only a model of a name the agent does
// not know (AgyUnknownModels).
const EnvAgyPlan = "ASKORUS_FAKE_AGY_PLAN"

// Plans of ASKORUS_FAKE_AGY_PLAN.
const (
	AgyPlanFree    = "free"
	AgyPlanPaid    = "paid"
	AgyPlanUnknown = "unknown"
)

// AgyPaidModels are listed besides AgyModels on the paid plan.
var AgyPaidModels = []string{
	"gemini-4-neon-high\tGemini 4 Neon (High)",
	"gemini-4-neon-xhigh\tGemini 4 Neon (XHigh)",
	"gemini-4-neon-medium\tGemini 4 Neon (Medium)",
	"gemini-4-neon-low\tGemini 4 Neon (Low)",
	"gemini-4-carbon-high\tGemini 4 Carbon (High)",
	"gemini-4-carbon-medium\tGemini 4 Carbon (Medium)",
	"gemini-4-carbon-low\tGemini 4 Carbon (Low)",
	"claude-opus-5-5-thinking\tClaude Opus 5.5 (Thinking)",
}

// AgyUnknownModels are all the unknown plan lists.
var AgyUnknownModels = []string{
	"gemini-5-xenon-high\tGemini 5 Xenon (High)",
	"gemini-5-xenon-low\tGemini 5 Xenon (Low)",
}

// agyModelLines are what `agy models` lists with the plan and the newer
// mode.
func agyModelLines() []string {
	base := AgyModels
	switch os.Getenv(EnvAgyPlan) {
	case AgyPlanPaid:
		base = append(slices.Clone(AgyPaidModels), AgyModels...)
	case AgyPlanUnknown:
		return AgyUnknownModels
	}
	mode, _ := newerMode(RoleAgy)
	if mode == NewerNone {
		return base
	}
	return append([]string{
		NewerAgy + "-high\tGemini 4.1 Hydrogen (High)",
		NewerAgy + "-medium\tGemini 4.1 Hydrogen (Medium)",
		NewerAgy + "-low\tGemini 4.1 Hydrogen (Low)",
	}, base...)
}
