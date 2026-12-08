// Package codex is the Codex CLI adapter. Phase 2 uses it for asks and
// combined answers: `codex exec` in the ask folder, read-only, with the
// person's config.toml left out (P0-2: its approvals_reviewer =
// "auto_review" approved a write under read-only) and live web search on
// (P0-7); the one-off command of a combined answer or a question spec
// (judge.go, synth.go) runs in the judge folder with web search off and
// keeps no session file. Both turn off the features in featuresOff
// (features.go): even with the person's config left out, an exec saw their
// ChatGPT app tools such as Gmail, plugins and hooks (P2-3 S2 decision 4).
// It is the only package that runs codex or knows its formats (principle
// 2), and it never reads Codex login files (N10). Session listing comes in
// Phase 3.
package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/heeo-dev/askorus/agent/internal/config"
	"github.com/heeo-dev/askorus/agent/internal/core"
	"github.com/heeo-dev/askorus/agent/internal/proc"
)

// Name is the agent name used in session ids ("codex:<thread id>").
const Name = "codex"

// Notice codes. The app turns them into text (N9).
const (
	NoticeNotFound      = "codex_not_found"
	NoticeVersionFailed = "codex_version_failed"
	NoticeScriptOnly    = "codex_script_only" // only an npm codex.cmd was found
)

const versionTTL = 5 * time.Minute

// defaultTiers are the 2026-10-29 tier models (phase2-plan 4), the models
// the agent ships with. Luna has no 6.1, so quick uses gpt-6-luna. Each
// follows the newest model of its line (models.go, #64) unless agent.json
// names a model.
var defaultTiers = map[string]core.AskModel{
	core.TierQuick:    {Model: "gpt-6-luna", Effort: "medium"},
	core.TierStandard: {Model: "gpt-6.1-terra", Effort: "medium"},
	core.TierDeep:     {Model: "gpt-6.1-sol", Effort: "medium"},
}

// efforts are the model_reasoning_effort values an ask may pass. max and
// ultra came with gpt-6 (11-06, Codex's models_cache.json).
var efforts = map[string]bool{"minimal": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true, "ultra": true}

// modelEfforts are the efforts each known model takes, as Codex's
// models_cache.json lists them (supported_reasoning_levels, 11-06).
var modelEfforts = map[string][]string{
	"gpt-6-luna":    {"low", "medium", "high", "xhigh", "max"},
	"gpt-6-sol":     {"low", "medium", "high", "xhigh", "max", "ultra"},
	"gpt-6-astra":   {"low", "medium", "high", "xhigh", "max", "ultra"},
	"gpt-6.1-terra": {"low", "medium", "high", "xhigh", "max", "ultra"},
	"gpt-6.1-sol":   {"low", "medium", "high", "xhigh", "max", "ultra"},
	"gpt-6.2-astra": {"low", "medium", "high", "xhigh", "max", "ultra"}, // #65, 11-20
}

// AskEfforts lists the efforts each tier model and extra model (#65) may
// take (core.EffortLister): the model list's, else the table's.
func (a *Adapter) AskEfforts() map[string][]string {
	known := func(m string) []string {
		if es := a.follow.Efforts(m); len(es) > 0 {
			return es
		}
		return modelEfforts[m]
	}
	return core.ExtraEfforts(core.TierEfforts(a.AskTiers(), known), a.AskExtra(), known)
}

var threadRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Options configures the adapter.
type Options struct {
	Path  string                   // empty: codex.exe on PATH
	Tiers map[string]core.AskModel // settings ask.tiers.codex
	// Home is codex's own folder, where it saves the pictures it makes
	// (#14). Empty: CODEX_HOME, else .codex in the user's home folder.
	Home string
	// SchemaDir holds the combined-answer schema file synth-schema-v1.json
	// and the refine schema file refine-schema-v1.json, which codex reads
	// for --output-schema. Empty: the agent folder,
	// config.Dir() (%APPDATA%\Askorus). Tests give a temporary folder.
	SchemaDir string
	// Follow lets the tier models follow the newest model of their lines
	// (#64): the agent sets it unless agent.json ask.noFollow; tests that
	// do not test it leave it off, so no list runs behind them.
	Follow bool
}

// Adapter implements core.Adapter, core.Asker, core.Judger and
// core.Synthesizer for Codex CLI.
type Adapter struct {
	// found is the program, looked for again on Refind (#89 review).
	found *proc.Found
	tiers map[string]core.AskModel

	mu      sync.Mutex
	version string
	verErr  error
	verAt   time.Time

	// The sign-in state (#60, login.go). loginCheck is nil outside tests.
	loginMu    sync.Mutex
	login      loginState
	loginAt    time.Time
	loginCheck func(context.Context) loginState

	// usage is what is left of the plan (#20, usage.go), read in the
	// background and kept usageTTL.
	usage *core.UsageCache

	// follow keeps codex's model list (models.go, #64).
	follow *core.Follower

	// schemaDir holds the schema files: absolute, or "" when there is no
	// agent folder.
	schemaDir string

	// home is Options.Home: "" finds codex's folder as codex does (made.go).
	home string

	// The combined-answer schema file (synth.go) in schemaDir, written once:
	// synthMu guards synthReady, set once this process wrote the file or
	// found it right so later calls only read and compare, and
	// synthWrites, the writes (for tests).
	synthMu     sync.Mutex
	synthReady  bool
	synthWrites int
	// The refine schema file (질문 정제, milestone C), under synthMu too.
	refineReady  bool
	refineWrites int
}

// New finds codex. A missing codex is not an error: /v1/info reports it.
func New(o Options) *Adapter {
	a := &Adapter{tiers: o.Tiers, schemaDir: o.SchemaDir, home: o.Home}
	a.found = proc.NewFound(func() (string, error) { return findExe(o.Path) })
	a.usage = &core.UsageCache{TTL: usageTTL, Read: a.readUsage}
	a.follow = &core.Follower{Lines: lines}
	if o.Follow {
		a.follow.List = a.listModels
	}
	if a.schemaDir == "" {
		a.schemaDir, _ = config.Dir() // none: a combined answer fails as internal
	}
	if a.schemaDir != "" {
		if abs, err := filepath.Abs(a.schemaDir); err == nil {
			a.schemaDir = abs
		}
	}
	return a
}

// findExe returns the real codex.exe: the setting, codex.exe on PATH, or
// the exe an npm codex.cmd starts. A .cmd itself is never run (P0-7).
func findExe(override string) (string, error) {
	if override != "" {
		return override, proc.CheckExe(override)
	}
	exe, shim, err := proc.LookExe("codex")
	if err == nil {
		return exe, nil
	}
	if shim != "" {
		pattern := filepath.Join(filepath.Dir(shim), "node_modules", "@openai", "codex", "vendor", "*", "codex", "codex.exe")
		if m, _ := filepath.Glob(pattern); len(m) > 0 {
			// A package may carry both Windows targets; take this PC's.
			p := m[0]
			for _, c := range m {
				if strings.HasPrefix(filepath.Base(filepath.Dir(filepath.Dir(c))), vendorArch()) {
					p = c
				}
			}
			return p, proc.CheckExe(p)
		}
	}
	return "", err
}

// vendorArch is how the npm package names this CPU in its vendor folders.
func vendorArch() string {
	if runtime.GOARCH == "arm64" {
		return "aarch64"
	}
	return "x86_64"
}

// Agent returns "codex".
func (a *Adapter) Agent() string { return Name }

// Refind looks for the program again when it was not found or is gone,
// and reports whether that changed anything (core.Refinder).
func (a *Adapter) Refind() bool { return a.found.Again() }

// LoginCommand is codex's own sign-in, for the setup window's AI step
// (#59): the real codex.exe and `login`, nothing else.
func (a *Adapter) LoginCommand() (string, []string, error) {
	exe, err := a.found.Get()
	if err != nil {
		return "", nil, err
	}
	return exe, []string{"login"}, nil
}

// Info reports the version; asking is the only capability for now.
func (a *Adapter) Info(ctx context.Context) core.AdapterInfo {
	info := core.AdapterInfo{Agent: Name, Capabilities: []core.Capability{}}
	exe, exeErr := a.found.Get() // one lookup for the whole call (#89 second review)
	switch {
	case errors.Is(exeErr, proc.ErrScript):
		info.Notices = append(info.Notices, NoticeScriptOnly)
	case exeErr != nil:
		info.Notices = append(info.Notices, NoticeNotFound)
	default:
		if v, err := a.cachedVersion(ctx, exe); err != nil {
			info.Notices = append(info.Notices, NoticeVersionFailed)
		} else {
			info.Version, info.Available = v, true
			info.Capabilities = append(info.Capabilities, core.CapAsk)
			a.follow.Check(v)
			a.loginNotices(ctx, exe, &info)
			if a.cachedLogin(ctx, exe).signedIn {
				info.Usage = a.usage.Get()
			}
		}
	}
	return info
}

var versionRe = regexp.MustCompile(`\d+\.\d+\.\d+`)

func (a *Adapter) cachedVersion(ctx context.Context, exe string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.verAt.IsZero() && time.Since(a.verAt) < versionTTL {
		return a.version, a.verErr
	}
	// The caller may be a phone request that goes away; its cancel must not
	// be cached as a broken AI for versionTTL.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	a.version, a.verErr = "", nil
	res, err := proc.Run(ctx, proc.Cmd{Exe: exe, Dir: filepath.Dir(exe), Args: []string{"--version"}})
	switch v := versionRe.Find(res.Stdout); {
	case err != nil:
		a.verErr = err
	case res.ExitCode != 0 || v == nil:
		a.verErr = errors.New("codex --version: no version number")
	default:
		a.version = string(v)
	}
	a.verAt = time.Now()
	return a.version, a.verErr
}

// ListSessions lists nothing yet: Codex sessions come in Phase 3.
func (a *Adapter) ListSessions(context.Context) (core.ListResult, error) {
	return core.ListResult{Sessions: []core.Session{}}, nil
}

// AskTiers returns the tier models, with the settings' overrides: a model
// of the settings stays as written, any other follows its line (#64).
func (a *Adapter) AskTiers() map[string]core.AskModel {
	out := make(map[string]core.AskModel, len(defaultTiers))
	for t, m := range defaultTiers {
		own := false
		if o, ok := a.tiers[t]; ok {
			if o.Model != "" {
				m.Model, own = o.Model, true
			}
			if o.Effort != "" {
				m.Effort = o.Effort
			}
		}
		if !own {
			m.Model = a.follow.Newest(m.Model, m.Effort)
		}
		out[t] = m
	}
	return out
}

// askArgs builds one ask. --search is a top-level option and goes before
// exec, and turns on the native web search; -s goes after exec and before
// resume, which does not take it, so a follow-up also sets sandbox_mode
// after resume (P2-1 probe). The featuresOff features are turned off
// after the -c options (disableArgs; P2-3 S2 decision 4: app tools such as
// Gmail were visible to an exec with the person's config left out), on a
// new question and on resume alike, which takes --disable among its
// options before the thread id. The thread id stays second to last and
// "-", which reads the prompt from stdin, last:
//
//	--search exec -s read-only --ignore-user-config --skip-git-repo-check --json -m M [-c effort] --disable f… -
//	--search exec -s read-only resume --ignore-user-config --skip-git-repo-check --json -m M [-c effort] -c sandbox_mode="read-only" --disable f… <thread> -
//
// A one-off ask (a debate turn, 11-06) keeps no session file: --ephemeral
// after --skip-git-repo-check, never with resume.
func askArgs(model, effort, resume string, oneOff bool) []string {
	return askImageArgs(model, effort, resume, oneOff, nil, false)
}

// askImageArgs is askArgs for a question with photos (#14): "-i" and the
// path of each kept photo (core.CheckImage; the agent's own file, never
// the phone's name), before --json so that the list of -i ends there.
// codex reads the files itself; the sandbox and the features stay as they
// are. Without photos it is askArgs.
//
//	--search exec -s read-only [resume] --ignore-user-config --skip-git-repo-check [--ephemeral] -i P… --json -m M …
//
// pictures leaves codex's image tool on (#14, made pictures): the one
// feature image_generation is missing from the --disable list, which is
// otherwise the same. Never with a one-off ask.
func askImageArgs(model, effort, resume string, oneOff bool, images []string, pictures bool) []string {
	args := []string{"--search", "exec", "-s", "read-only"}
	if resume != "" {
		args = append(args, "resume")
	}
	args = append(args, "--ignore-user-config", "--skip-git-repo-check")
	if oneOff && resume == "" {
		args = append(args, "--ephemeral")
	}
	for _, p := range images {
		args = append(args, "-i", p)
	}
	args = append(args, "--json", "-m", model)
	if effort != "" {
		args = append(args, "-c", `model_reasoning_effort="`+effort+`"`)
	}
	if resume != "" {
		args = append(args, "-c", `sandbox_mode="read-only"`)
	}
	args = append(args, askDisableArgs(pictures)...)
	if resume != "" {
		args = append(args, resume)
	}
	return append(args, "-")
}

// checkArgs accepts exactly what askArgs makes from valid values, so no
// other option (a sandbox or approval change, a profile, a config key, a
// feature left on or turned on with --enable, the one-off command's
// web_search="disabled", or --ephemeral outside a new one-off ask) reaches codex through an ask. It
// reads the model, the effort and the thread (second to last after
// resume) and compares the whole list with askArgs of those values, so
// every flag, its place and the order of the disabled features must match.
// Of the two lists of disabled features it takes the whole one, and the one
// without image_generation only outside a one-off ask (#14).
func checkArgs(args []string) error {
	model, effort, resume := "", "", ""
	var images []string
	oneOff := slices.Contains(args, "--ephemeral")
	pictures := !slices.Contains(args, pictureFeature)
	for i := 0; i+1 < len(args); i++ {
		switch {
		case args[i] == "-i":
			images = append(images, args[i+1])
		case args[i] == "-m":
			model = args[i+1]
		case args[i] == "-c" && strings.HasPrefix(args[i+1], "model_reasoning_effort="):
			effort = strings.Trim(strings.TrimPrefix(args[i+1], "model_reasoning_effort="), `"`)
		case args[i] == "resume" && i+1 < len(args):
			resume = args[len(args)-2]
		}
	}
	switch {
	case !config.ValidModel(model):
		return fmt.Errorf("codex ask: model %q refused", model)
	case effort != "" && !efforts[effort]:
		return fmt.Errorf("codex ask: effort %q refused", effort)
	case resume != "" && !threadRe.MatchString(resume):
		return fmt.Errorf("codex ask: thread %q refused", resume)
	case checkImagePaths(images) != nil:
		return fmt.Errorf("codex ask: an image path was refused")
	case pictures && oneOff:
		return fmt.Errorf("codex ask: a one-off ask makes no pictures")
	case !slices.Equal(args, askImageArgs(model, effort, resume, oneOff, images, pictures)):
		return fmt.Errorf("codex ask: arguments %q refused", args)
	}
	return nil
}

// checkImagePaths accepts the paths of kept photos only (core.CheckImages),
// each with the type its ending says.
func checkImagePaths(paths []string) error {
	ims := make([]core.Image, len(paths))
	for i, p := range paths {
		ims[i] = core.Image{Path: p, Type: imageTypeOf(p)}
	}
	return core.CheckImages(ims)
}

// imageTypeOf is the photo type the ending of path stands for, or "".
func imageTypeOf(path string) string {
	for typ, ext := range core.ImageExt {
		if strings.HasSuffix(path, ext) {
			return typ
		}
	}
	return ""
}

// imagePaths checks a request's photos and returns their paths.
func imagePaths(images []core.Image) ([]string, error) {
	if err := core.CheckImages(images); err != nil {
		return nil, err
	}
	paths := make([]string, len(images))
	for i, im := range images {
		paths[i] = im.Path
	}
	return paths, nil
}

// SeesImages: every model codex runs for an ask sees photos (core.ImageSeer).
func (a *Adapter) SeesImages(string) bool { return true }

// ImageModels says so to the app.
func (a *Adapter) ImageModels() core.ImageInfo { return core.ImageInfo{All: true} }

// Ask answers one question with codex exec (core.Asker).
func (a *Adapter) Ask(ctx context.Context, req core.AskRequest) (core.AskResult, error) {
	exe, exeErr := a.found.Get() // one lookup for the whole ask (#89 second review)
	if exeErr != nil {
		return core.AskResult{}, core.Fail(core.ErrCodeAgentUnavailable, "codex was not found")
	}
	tier, ok := a.AskTiers()[req.Tier]
	if !ok {
		tier = a.AskTiers()[core.TierStandard]
	}
	model, effort := req.Model, req.Effort
	if model == "" {
		model = tier.Model
	} else {
		model = a.Follow(model)
	}
	if effort == "" {
		effort = tier.Effort
	}
	if err := askCheck(model, effort); err != nil {
		return core.AskResult{}, err // the agent's own check: no model is left out for it
	}
	out, err := a.ask(ctx, exe, req, model, effort)
	if refused(err) && a.follow.Refuse(model) {
		// A newer model codex did not take: once more with the shipped one,
		// and the newer one is left out until the next list (#64).
		out, err = a.ask(ctx, exe, req, a.follow.Base(model), effort)
	}
	return out, err
}

// ask runs one ask with model and effort.
func (a *Adapter) ask(ctx context.Context, exe string, req core.AskRequest, model, effort string) (core.AskResult, error) {
	switch {
	case !config.ValidModel(model):
		return core.AskResult{}, core.Fail(core.ErrCodeBadModel, model)
	case effort != "" && !efforts[effort]:
		return core.AskResult{}, core.Fail(core.ErrCodeBadModel, "effort "+effort)
	case req.Resume != "" && !threadRe.MatchString(req.Resume):
		return core.AskResult{}, core.Fail(core.ErrCodeNotFound, "")
	case req.OneOff && req.Resume != "":
		return core.AskResult{}, core.Fail(core.ErrCodeInternal, "a one-off ask never resumes")
	case req.OneOff && req.Pictures:
		return core.AskResult{}, core.Fail(core.ErrCodeInternal, "a one-off ask makes no pictures")
	}
	images, err := imagePaths(req.Images)
	if err != nil {
		return core.AskResult{}, core.Fail(core.ErrCodeInternal, "codex ask: a photo was refused")
	}
	// Made pictures (#14): the conversation's picture folder is noted
	// before the ask; a new conversation has none yet.
	pics := a.pictureFolder(req.Pictures, req.Resume)
	args := askImageArgs(model, effort, req.Resume, req.OneOff, images, pics.on)
	if err := checkArgs(args); err != nil {
		return core.AskResult{}, err
	}
	res, err := proc.Run(ctx, proc.Cmd{Exe: exe, Dir: req.Folder, Args: args, Stdin: req.Prompt})
	switch {
	case errors.Is(err, proc.ErrTimeout):
		return core.AskResult{}, core.Fail(core.ErrCodeAskTimeout, "")
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, proc.ErrScript):
		return core.AskResult{}, core.Fail(core.ErrCodeAgentUnavailable, "codex was not found")
	case err != nil:
		return core.AskResult{}, core.Fail(core.ErrCodeAskFailed, err.Error())
	}
	out, err := parseOutput(res, model, req.Resume)
	if req.OneOff {
		out.SessionID = "" // --ephemeral kept nothing to carry on
	}
	pics.collect(&out)
	if core.ErrorCode(err) == core.ErrCodeSignedOut {
		a.forgetLogin() // the next info asks codex again
	}
	return out, err
}

// event is one JSONL line of `codex exec --json`.
type event struct {
	Type     string `json:"type"`
	ThreadID string `json:"thread_id"`
	Item     *struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"item"`
	Usage *struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
	Message string `json:"message"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func parseOutput(res proc.Result, model, resume string) (core.AskResult, error) {
	r := core.AskResult{Model: model}
	completed, failed := false, false
	errMsg := ""
	for _, line := range bytes.Split(res.Stdout, []byte("\n")) {
		line = bytes.TrimSpace(line)
		var e event
		if len(line) == 0 || line[0] != '{' || json.Unmarshal(line, &e) != nil {
			continue
		}
		switch e.Type {
		case "thread.started":
			if threadRe.MatchString(e.ThreadID) {
				r.SessionID = e.ThreadID
			}
		case "item.completed":
			// Earlier agent messages are lead-ins ("…확인하겠습니다.");
			// an item of type "error" is only a warning.
			if e.Item != nil && e.Item.Type == "agent_message" {
				r.Answer = e.Item.Text
			}
		case "turn.completed":
			completed = true
			if e.Usage != nil {
				r.InputTokens, r.OutputTokens = e.Usage.InputTokens, e.Usage.OutputTokens
			}
		case "turn.failed":
			failed = true
			if e.Error != nil {
				errMsg = e.Error.Message
			}
		case "error":
			if errMsg == "" {
				errMsg = e.Message
			}
		}
	}
	stderr := strings.TrimSpace(string(res.Stderr))
	switch {
	case completed && !failed && res.ExitCode == 0:
		return r, nil
	case resume != "" && strings.Contains(stderr, "no rollout found"):
		return core.AskResult{}, core.Fail(core.ErrCodeNotFound, "")
	}
	code, msg := core.ErrCodeAskFailed, errMsg
	if inner, c := apiError(errMsg); inner != "" {
		msg = inner
		if c == "model_not_found" {
			code = core.ErrCodeBadModel
		}
	}
	if msg == "" {
		msg = lastLines(stderr)
	}
	if msg == "" {
		msg = fmt.Sprintf("codex ended with exit code %d and no answer", res.ExitCode)
	}
	r.Answer = ""
	if code == core.ErrCodeAskFailed && signedOut(errMsg+"\n"+msg+"\n"+stderr) {
		return r, core.Fail(core.ErrCodeSignedOut, LoginCommand)
	}
	return r, core.Fail(code, clip(msg, 300))
}

// apiError reads the API error JSON that codex puts inside its message.
func apiError(s string) (msg, code string) {
	var v struct {
		Error struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(s), &v) != nil {
		return "", ""
	}
	return v.Error.Message, v.Error.Code
}

// lastLines keeps the end of stderr, without codex's timestamped log lines.
func lastLines(s string) string {
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || (len(l) > 4 && l[4] == '-' && strings.Contains(l, " ERROR ")) {
			continue
		}
		keep = append(keep, l)
	}
	if len(keep) > 3 {
		keep = keep[len(keep)-3:]
	}
	return strings.Join(keep, " ")
}

// clip collapses whitespace and keeps at most n runes.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}
