package claude

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/heeo-dev/askorus/agent/internal/core"
)

// RecentFolders lists the folders Claude Code sessions ran in, newest
// first, from the transcripts already read for the session list. Folders
// that are gone and Claude Code worktrees (short-lived copies under
// .claude/worktrees) are left out.
func (a *Adapter) RecentFolders(ctx context.Context) ([]core.RecentFolder, error) {
	ts, err := a.transcripts.Scan()
	if err != nil {
		return nil, err
	}
	latest := map[string]time.Time{}
	shown := map[string]string{} // lower-cased key -> path as written
	for _, t := range ts {
		if t.Cwd == "" || !filepath.IsAbs(t.Cwd) || isWorktree(t.Cwd) {
			continue
		}
		p := filepath.Clean(t.Cwd)
		k := strings.ToLower(p) // Windows paths differ only in case
		if t.LastActive.After(latest[k]) {
			latest[k] = t.LastActive
		}
		if _, ok := shown[k]; !ok {
			shown[k] = p
		}
	}
	out := make([]core.RecentFolder, 0, len(latest))
	for k, at := range latest {
		if a.folderExists(shown[k]) {
			out = append(out, core.RecentFolder{Path: shown[k], LastActive: at})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastActive.After(out[j].LastActive) })
	return out, nil
}

func isWorktree(p string) bool {
	return strings.Contains(filepath.ToSlash(strings.ToLower(p)), "/.claude/worktrees/")
}

// splitWorktree splits a path inside <repo>/.claude/worktrees/<name> into
// the repository folder and the worktree's name.
func splitWorktree(p string) (repo, name string, ok bool) {
	parts := strings.Split(filepath.ToSlash(p), "/")
	for i := 1; i+2 < len(parts); i++ {
		if strings.EqualFold(parts[i], ".claude") && strings.EqualFold(parts[i+1], "worktrees") && parts[i+2] != "" {
			repo = filepath.FromSlash(strings.Join(parts[:i], "/"))
			if !filepath.IsAbs(repo) {
				repo = "" // e.g. a drive root; the name is still right
			}
			return repo, parts[i+2], true
		}
	}
	return "", "", false
}

// worktreeOf says where a session works when its folder is a Claude Code
// worktree, or nil (#77). The folder decides: a session that left its
// worktree is back in the repository. The branches and the original folder
// come from the transcript's last worktree-state line when that line is
// about this worktree, else the path gives the name and the repository.
func worktreeOf(folder string, ws *WorktreeState) *core.Worktree {
	repo, name, ok := splitWorktree(folder)
	if !ok {
		return nil
	}
	w := &core.Worktree{Name: name, OriginalFolder: repo}
	if ws != nil && core.InFolder(folder, ws.Path) {
		w.Name = firstNonEmpty(ws.Name, name)
		w.Branch = ws.Branch
		w.OriginalBranch = ws.OriginalBranch
		if filepath.IsAbs(ws.OriginalCwd) {
			w.OriginalFolder = ws.OriginalCwd
		}
	}
	return w
}
