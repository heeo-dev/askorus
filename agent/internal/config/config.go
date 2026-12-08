// Package config loads and saves the agent settings file.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/core"
)

// FileName is the settings file inside the agent directory.
const FileName = "agent.json"

// DefaultPort is the port the agent listens on inside the Tailscale network
// when none is set (#57: on its own node, not on the PC's addresses). It
// also names the running agent for the other commands (stop, status).
const DefaultPort = 8790

// Spawn modes for folder server mode (F10).
const (
	SpawnSameDir  = "same-dir"
	SpawnWorktree = "worktree"
)

// DefaultCapacity is the concurrent session limit for server mode.
const DefaultCapacity = 4

// Config is the whole settings file. New fields get zero-value defaults so
// old files keep loading.
type Config struct {
	Port          int      `json:"port"`
	Folders       []Folder `json:"folders"`
	DefaultModel  string   `json:"defaultModel,omitempty"`
	DefaultEffort string   `json:"defaultEffort,omitempty"`
	// HiddenFolders are left out of the session list.
	HiddenFolders []string `json:"hiddenFolders,omitempty"`
	// ClaudePath overrides where the claude executable is looked up.
	ClaudePath string `json:"claudePath,omitempty"`
	// CodexPath, OpenCodePath and AgyPath (Antigravity, #20) do the same
	// for the AIs that only answer questions (Phase 2). They must be real
	// executables, never .cmd.
	CodexPath    string `json:"codexPath,omitempty"`
	OpenCodePath string `json:"opencodePath,omitempty"`
	AgyPath      string `json:"agyPath,omitempty"`
	// Ask configures mode ask (Phase 2).
	Ask AskConfig `json:"ask,omitzero"`
	// Judge configures the combined answers (P2-3; the name is the judging
	// days'). Everything has a default.
	Judge JudgeConfig `json:"judge,omitzero"`
	// KeepAwake stops the PC from sleeping while a background session or a
	// folder server runs (design: 절전). Off by default.
	KeepAwake bool `json:"keepAwake,omitempty"`
	// HistoryFolders lets the phone also start sessions in folders that
	// already have conversations (2026-10-27). On unless set to false.
	HistoryFolders *bool `json:"historyFolders,omitempty"`
	// Updates lets the agent ask GitHub for a newer signed release when a
	// phone asks, and update itself (#35, Phase 1 plan part 27). On unless
	// set to false (askorus-agent update off).
	Updates *bool `json:"updates,omitempty"`
	// Tray shows the agent's icon in the Windows taskbar while it runs on
	// the screen's session (#59, Phase 1 plan part 29). On unless set to
	// false (askorus-agent tray off).
	Tray *bool `json:"tray,omitempty"`
}

// AskConfig is the ask settings. Everything has a default.
type AskConfig struct {
	// Folder is where asks run: an empty folder outside every project, so
	// no CLAUDE.md or AGENTS.md reaches the answers (P0-9). Default
	// <user cache dir>/Askorus/ask, %LOCALAPPDATA%\Askorus\ask on Windows.
	Folder string `json:"folder,omitempty"`
	// Tiers overrides the model of a tier for one AI, e.g.
	// {"codex": {"deep": {"model": "gpt-6.1-sol", "effort": "high"}}}.
	Tiers map[string]map[string]core.AskModel `json:"tiers,omitempty"`
	// NoFollow keeps the tier models the agent ships with: they no longer
	// follow the newest model of their line (#64). A model set in Tiers
	// never follows.
	NoFollow bool `json:"noFollow,omitempty"`
}

// DefaultJudgePerAI is how many one-off processes (combined answers,
// refining) one AI runs at once when the settings name no number (spec
// part 3, 'AI마다 2개').
const DefaultJudgePerAI = 2

// MaxJudgePerAI bounds judge.perAI. Every AI together runs at most six.
const MaxJudgePerAI = 4

// JudgeConfig is the settings of agent.json judge (P2-3), which since C6d
// (#24) holds only what the combined answers use. Everything has a
// default, so a file without the block loads as before.
type JudgeConfig struct {
	// Off turns the combined answers off: no AI announces synthesize.
	Off bool `json:"off,omitempty"`
	// PerAI is how many one-off processes one AI runs at once, 1-4; 0
	// means DefaultJudgePerAI.
	PerAI int `json:"perAI,omitempty"`
	// models, checks and maxUnits went with the judging (C6d, #24): a file
	// that still has them loads, and they are dropped when it is saved.
}

// PerAIOrDefault is PerAI, or DefaultJudgePerAI when it is 0.
func (j JudgeConfig) PerAIOrDefault() int {
	if j.PerAI == 0 {
		return DefaultJudgePerAI
	}
	return j.PerAI
}

// validate checks the judge block. Its errors name the key, as ask.tiers'
// do.
func (j JudgeConfig) validate() error {
	if j.PerAI < 0 || j.PerAI > MaxJudgePerAI {
		return fmt.Errorf("judge.perAI: %d must be 1-%d, or 0 for %d", j.PerAI, MaxJudgePerAI, DefaultJudgePerAI)
	}
	return nil
}

// AskFolder returns the ask folder from the settings or the default, by
// its real path (see realPath).
func (c Config) AskFolder() (string, error) {
	if c.Ask.Folder != "" {
		return realPath(filepath.Clean(c.Ask.Folder)), nil
	}
	base, err := CacheBase()
	if err != nil {
		return "", err
	}
	return realPath(filepath.Join(base, "ask")), nil
}

// UploadsFolder is where the photos sent with a question are kept for a
// few minutes (#14, internal/uploads): "uploads" under the user's cache
// folder, next to the default ask folder, or under the agent folder dir
// when ASKORUS_AGENT_DIR names one (tests, a second agent). It is never
// inside the ask folder or a project.
func UploadsFolder(dir string) (string, error) {
	if os.Getenv("ASKORUS_AGENT_DIR") != "" && filepath.IsAbs(dir) {
		return mediaFolder(dir, "uploads"), nil
	}
	base, err := CacheBase()
	if err != nil {
		return "", err
	}
	return mediaFolder(base, "uploads"), nil
}

// MadeFolder is where the agent keeps copies of the pictures AIs make
// (#14, made pictures): next to the uploads folder, never inside the ask
// folder or a project.
func MadeFolder(dir string) (string, error) {
	if os.Getenv("ASKORUS_AGENT_DIR") != "" && filepath.IsAbs(dir) {
		return mediaFolder(dir, "made"), nil
	}
	base, err := CacheBase()
	if err != nil {
		return "", err
	}
	return mediaFolder(base, "made"), nil
}

// mediaFolder is the folder name under parent, with parent by its real
// path but name as it is: when name itself is a link, Linked still sees
// it, so the cleanups never delete through it (#88 review).
func mediaFolder(parent, name string) string {
	return filepath.Join(realPath(parent), name)
}

// realPath returns path with its symbolic links resolved, as far as the
// path exists yet. The AI programs record the folder they ran in by its
// real path and the agent compares folders as text, so a link on the way
// to the ask folder (on macOS /var is /private/var) would make its
// conversations look like another folder's (#52). Windows paths are left
// as they are.
func realPath(path string) string {
	if runtime.GOOS == "windows" {
		return path
	}
	rest := ""
	for p := path; ; {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return path
		}
		p, rest = parent, filepath.Join(filepath.Base(p), rest)
	}
}

// Linked reports whether path is a symbolic link, a junction or another
// reparse point, or, on Windows, a folder on the way to it is. A cleanup
// that deletes files by their names (the photos, the made pictures, the
// photo runs) does nothing in such a folder: it never deletes through a
// link into a folder that is not the agent's (#88 review). macOS reaches
// its temp folders through /var, a link of the system's, so there only
// the folder itself is looked at.
func Linked(path string) bool {
	for p := filepath.Clean(path); ; {
		if fi, err := os.Lstat(p); err == nil && fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return true
		}
		parent := filepath.Dir(p)
		if runtime.GOOS != "windows" || parent == p {
			return false
		}
		p = parent
	}
}

// HistoryFoldersOn reports whether folders with conversations may be used.
func (c Config) HistoryFoldersOn() bool { return c.HistoryFolders == nil || *c.HistoryFolders }

// UpdatesOn reports whether the agent may look for and take updates (#35).
func (c Config) UpdatesOn() bool { return c.Updates == nil || *c.Updates }

// TrayOn reports whether the agent shows its taskbar icon (#59).
func (c Config) TrayOn() bool { return c.Tray == nil || *c.Tray }

// AddFolder allows path for new sessions and returns the saved entry. A
// folder that is already allowed is returned as it is.
func (c *Config) AddFolder(path, id string) (Folder, bool) {
	path = filepath.Clean(path)
	for _, f := range c.Folders {
		if strings.EqualFold(f.Path, path) {
			return f, false
		}
	}
	c.Folders = append(c.Folders, Folder{ID: id, Path: path})
	c.normalize()
	return c.Folders[len(c.Folders)-1], true
}

// Folder is a folder new sessions may be started in (F4).
type Folder struct {
	ID     string       `json:"id"`
	Path   string       `json:"path"`
	Server FolderServer `json:"server"`
}

// FolderServer is the per-folder server mode setting (F10). Off by default.
type FolderServer struct {
	Enabled  bool   `json:"enabled"`
	Spawn    string `json:"spawn,omitempty"`
	Capacity int    `json:"capacity,omitempty"`
}

// Default returns the settings used when no file exists yet.
func Default() Config {
	return Config{Port: DefaultPort, Folders: []Folder{}}
}

// Dir returns the agent directory: $ASKORUS_AGENT_DIR, or
// <user config dir>/Askorus.
func Dir() (string, error) {
	if d := os.Getenv("ASKORUS_AGENT_DIR"); d != "" {
		return d, nil
	}
	return ConfigBase()
}

// DirName is the agent's folder under the user's config and cache folders.
const DirName = "Askorus"

// Under returns base/Askorus.
func Under(base string) string {
	return filepath.Join(base, DirName)
}

// ConfigBase is the folder under the user's config folder (%APPDATA% on
// Windows): settings, paired devices, logs.
func ConfigBase() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return Under(base), nil
}

// CacheBase is the folder under the user's cache folder (%LOCALAPPDATA%
// on Windows): the ask folder and the evaluation runs.
func CacheBase() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return Under(base), nil
}

// Load reads dir/agent.json. A missing file gives the defaults.
func Load(dir string) (Config, error) {
	b, err := os.ReadFile(filepath.Join(dir, FileName))
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Config{}, err
	}
	c := Default()
	if err := json.Unmarshal(b, &c); err != nil {
		return Config{}, fmt.Errorf("%s: %w", FileName, err)
	}
	c.normalize()
	if err := c.Validate(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", FileName, err)
	}
	return c, nil
}

// Save validates c and writes it to dir/agent.json atomically.
func Save(dir string, c Config) error {
	c.normalize()
	if err := c.Validate(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(filepath.Join(dir, FileName), append(b, '\n'))
}

// WriteFileAtomic writes to a temporary file next to path, then renames it.
func WriteFileAtomic(path string, data []byte) error {
	return writeFileAtomic(path, data, false)
}

// WriteFileDurable is WriteFileAtomic that also puts the new contents on
// the disk before the rename, so a PC that loses power just after holds
// the old file or the new one, never an empty one (#72: the agent
// update's record).
func WriteFileDurable(path string, data []byte) error {
	return writeFileAtomic(path, data, true)
}

func writeFileAtomic(path string, data []byte, durable bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	_ = f.Chmod(0o600) // best effort; Windows only honours the read-only bit
	if durable {
		if err := f.Sync(); err != nil {
			f.Close()
			return err
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	// On Windows the rename fails for the moment another process has the
	// old file open (a command reading it just then): try again shortly.
	for try := 0; ; try++ {
		err = os.Rename(tmp, path)
		if err == nil || try >= 9 {
			return err
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (c *Config) normalize() {
	if c.Port == 0 {
		c.Port = DefaultPort
	}
	if c.Folders == nil {
		c.Folders = []Folder{}
	}
	used := map[string]bool{}
	for i := range c.Folders {
		f := &c.Folders[i]
		f.Path = filepath.Clean(f.Path)
		if f.ID == "" {
			f.ID = uniqueID(slug(filepath.Base(f.Path)), used)
		}
		used[f.ID] = true
		if f.Server.Spawn == "" {
			f.Server.Spawn = SpawnSameDir
		}
		if f.Server.Capacity == 0 {
			f.Server.Capacity = DefaultCapacity
		}
	}
}

var (
	idRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	modelRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\[\]-]{0,63}$`) // never starts with "-"
	efforts  = map[string]bool{"low": true, "medium": true, "high": true, "xhigh": true, "max": true}
	nonSlugs = regexp.MustCompile(`[^a-z0-9]+`)
)

// ValidEffort reports whether e is an accepted effort level.
func ValidEffort(e string) bool { return efforts[e] }

// ValidModel reports whether m looks like a model name or alias.
func ValidModel(m string) bool { return modelRe.MatchString(m) }

// Validate checks every field.
func (c Config) Validate() error {
	if c.Port < 1024 || c.Port > 65535 {
		return fmt.Errorf("port %d out of range 1024-65535", c.Port)
	}
	if c.DefaultModel != "" && !ValidModel(c.DefaultModel) {
		return fmt.Errorf("defaultModel %q is not a model name", c.DefaultModel)
	}
	if c.DefaultEffort != "" && !ValidEffort(c.DefaultEffort) {
		return fmt.Errorf("defaultEffort %q must be low, medium, high, xhigh or max", c.DefaultEffort)
	}
	ids := map[string]bool{}
	for _, f := range c.Folders {
		if !idRe.MatchString(f.ID) {
			return fmt.Errorf("folder id %q must be 1-32 lowercase letters, digits or dashes", f.ID)
		}
		if ids[f.ID] {
			return fmt.Errorf("folder id %q is used twice", f.ID)
		}
		ids[f.ID] = true
		if !filepath.IsAbs(f.Path) {
			return fmt.Errorf("folder %q: path must be absolute", f.ID)
		}
		if f.Server.Spawn != SpawnSameDir && f.Server.Spawn != SpawnWorktree {
			return fmt.Errorf("folder %q: spawn must be same-dir or worktree", f.ID)
		}
		if f.Server.Capacity < 1 || f.Server.Capacity > 32 {
			return fmt.Errorf("folder %q: capacity must be 1-32", f.ID)
		}
	}
	for _, h := range c.HiddenFolders {
		if !filepath.IsAbs(h) {
			return fmt.Errorf("hidden folder %q must be absolute", h)
		}
	}
	for name, p := range map[string]string{"claudePath": c.ClaudePath, "codexPath": c.CodexPath, "opencodePath": c.OpenCodePath, "agyPath": c.AgyPath} {
		if p != "" && !filepath.IsAbs(p) {
			return fmt.Errorf("%s must be absolute", name)
		}
	}
	if c.Ask.Folder != "" && !filepath.IsAbs(c.Ask.Folder) {
		return fmt.Errorf("ask.folder must be absolute")
	}
	for agent, tiers := range c.Ask.Tiers {
		if !idRe.MatchString(agent) {
			return fmt.Errorf("ask.tiers: %q is not an AI name", agent)
		}
		for tier, m := range tiers {
			switch {
			case !core.ValidTier(tier):
				return fmt.Errorf("ask.tiers.%s: tier %q must be quick, standard or deep", agent, tier)
			case m.Model != "" && !core.ValidAskModel(m.Model):
				return fmt.Errorf("ask.tiers.%s.%s: %q is not a model name", agent, tier, m.Model)
			case m.Effort != "" && !core.ValidAskEffort(m.Effort):
				return fmt.Errorf("ask.tiers.%s.%s: %q is not an effort level", agent, tier, m.Effort)
			}
		}
	}
	return c.Judge.validate()
}

// FolderByID returns the folder with that id.
func (c Config) FolderByID(id string) (Folder, bool) {
	for _, f := range c.Folders {
		if f.ID == id {
			return f, true
		}
	}
	return Folder{}, false
}

func slug(s string) string {
	s = strings.Trim(nonSlugs.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 28 {
		s = strings.TrimRight(s[:28], "-")
	}
	if s == "" {
		s = "folder"
	}
	return s
}

func uniqueID(base string, used map[string]bool) string {
	if !used[base] {
		return base
	}
	for i := 2; ; i++ {
		id := fmt.Sprintf("%s-%d", base, i)
		if !used[id] {
			return id
		}
	}
}
