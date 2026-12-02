package claude

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/heeo-dev/askorus/agent/internal/core"
)

func TestSplitWorktree(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	cases := []struct {
		path, repo, name string
		ok               bool
	}{
		{filepath.Join(repo, ".claude", "worktrees", "feature"), repo, "feature", true},
		{filepath.Join(repo, ".claude", "worktrees", "feature", "app", "src"), repo, "feature", true},
		{filepath.Join(repo, ".Claude", "Worktrees", "Fix-1"), repo, "Fix-1", true},
		{repo, "", "", false},
		{filepath.Join(repo, ".claude", "worktrees"), "", "", false},
		{filepath.Join(repo, ".claude", "other", "x"), "", "", false},
		{"", "", "", false},
	}
	for _, c := range cases {
		r, n, ok := splitWorktree(c.path)
		if r != c.repo || n != c.name || ok != c.ok {
			t.Errorf("splitWorktree(%q) = %q, %q, %v; want %q, %q, %v", c.path, r, n, ok, c.repo, c.name, c.ok)
		}
	}
}

// wtLine is one transcript line as JSON text.
func wtLine(t *testing.T, v map[string]any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}

func wtUserLine(t *testing.T, cwd, at string) string {
	return wtLine(t, map[string]any{"type": "user", "message": map[string]any{"content": "x"}, "timestamp": at, "cwd": cwd})
}

func stateLine(t *testing.T, id, repo, tree, name string) string {
	return wtLine(t, map[string]any{"type": "worktree-state", "sessionId": id, "worktreeSession": map[string]any{
		"originalCwd": repo, "preEnterOriginalCwd": repo, "worktreePath": tree, "worktreeName": name,
		"worktreeBranch": "worktree-" + name, "originalBranch": "main", "originalHeadCommit": strings.Repeat("a", 40),
		"sessionId": id,
	}})
}

func leftLine(id string) string {
	return `{"type":"worktree-state","worktreeSession":null,"sessionId":"` + id + `"}` + "\n"
}

// R-194: a session Claude Code moved into a worktree says so, with the
// original folder and the branches, so the app can show where its changes
// are (#77).
func TestListSessionsSaysWhichWorktree(t *testing.T) {
	root := t.TempDir()
	projects := filepath.Join(root, "projects")
	repo := filepath.Join(root, "repo")
	tree := filepath.Join(repo, ".claude", "worktrees", "feature")
	other := filepath.Join(repo, ".claude", "worktrees", "older")
	for _, d := range []string{tree, other} {
		os.MkdirAll(d, 0o700)
	}
	write := func(dir, id string, lines ...string) string {
		p := filepath.Join(projects, dir, id+".jsonl")
		os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(strings.Join(lines, "")), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// id1: entered the worktree and works there.
	write("repo--claude-worktrees-feature", id1,
		wtUserLine(t, repo, "2026-12-01T01:00:00.000Z"),
		stateLine(t, id1, repo, tree, "feature"),
		wtUserLine(t, tree, "2026-12-01T01:01:00.000Z"))
	// id2: entered one and left it again.
	p2 := write("repo", id2,
		wtUserLine(t, repo, "2026-12-01T02:00:00.000Z"),
		stateLine(t, id2, repo, tree, "feature"),
		wtUserLine(t, tree, "2026-12-01T02:01:00.000Z"))
	// id5: in a worktree with no worktree-state line (an older Claude Code).
	write("repo--claude-worktrees-older", id5, wtUserLine(t, other, "2026-12-01T03:00:00.000Z"))
	// id6: the last worktree-state line is about another worktree.
	write("repo--claude-worktrees-older", id6,
		stateLine(t, id6, repo, tree, "feature"),
		wtUserLine(t, other, "2026-12-01T04:00:00.000Z"))
	// id7: never in a worktree.
	write("repo", id7, wtUserLine(t, repo, "2026-12-01T05:00:00.000Z"))

	a := New(Options{ClaudeDir: root})
	list := func() map[string]core.Session {
		res, err := a.ListSessions(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]core.Session{}
		for _, s := range res.Sessions {
			m[s.ID] = s
		}
		return m
	}
	m := list()

	got := m["claude:"+id1].Worktree
	want := core.Worktree{Name: "feature", Branch: "worktree-feature", OriginalFolder: repo, OriginalBranch: "main"}
	if got == nil || *got != want {
		t.Errorf("in a worktree: %+v, want %+v", got, want)
	}
	b, _ := json.Marshal(m["claude:"+id1])
	if !strings.Contains(string(b), `"worktree":{"name":"feature","branch":"worktree-feature","originalFolder":`) {
		t.Errorf("JSON: %s", b)
	}
	if w := m["claude:"+id5].Worktree; w == nil || *w != (core.Worktree{Name: "older", OriginalFolder: repo}) {
		t.Errorf("no worktree-state line: %+v, want the name and folder from the path", w)
	}
	if w := m["claude:"+id6].Worktree; w == nil || *w != (core.Worktree{Name: "older", OriginalFolder: repo}) {
		t.Errorf("worktree-state about another worktree: %+v, want the path's only", w)
	}
	if w := m["claude:"+id7].Worktree; w != nil {
		t.Errorf("never in a worktree: %+v", w)
	}
	if w := m["claude:"+id2].Worktree; w == nil || w.Branch != "worktree-feature" {
		t.Errorf("before leaving: %+v", w)
	}

	// Leaving the worktree (read as the file grows) clears it.
	f, err := os.OpenFile(p2, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(leftLine(id2) + wtUserLine(t, repo, "2026-12-01T02:05:00.000Z"))
	f.Close()
	if w := list()["claude:"+id2].Worktree; w != nil {
		t.Errorf("after leaving: %+v, want none", w)
	}
}

func TestParseWorktreeState(t *testing.T) {
	for _, raw := range []string{``, `null`, `"x"`, `[]`, `{}`, `{"worktreeName":"a"}`, `{"worktreePath":`} {
		if ws := parseWorktreeState(json.RawMessage(raw)); ws != nil {
			t.Errorf("%q: %+v, want nil", raw, ws)
		}
	}
	long := strings.Repeat("b", 500)
	ws := parseWorktreeState(json.RawMessage(`{"worktreePath":"/r/.claude/worktrees/a","worktreeBranch":"` + long + `"}`))
	if ws == nil || len([]rune(ws.Branch)) > worktreeFieldRunes+1 {
		t.Errorf("long branch not clipped: %+v", ws)
	}
}
