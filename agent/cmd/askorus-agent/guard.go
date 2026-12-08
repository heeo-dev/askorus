package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/heeo-dev/askorus/agent/internal/config"
	"github.com/heeo-dev/askorus/agent/internal/update"
)

// What the agent checks before it installs itself, uninstalls itself or
// deletes its folder (#88 review).

// official is "1" only in the builds release.ps1 makes (-X
// main.official=1). Only those install themselves from Explorer and keep
// the Start menu shortcut: a plain go build says a release version too.
var official = ""

// testSeams is "1" only in test binaries (seams_test.go sets it) and in the
// builds the self-install IT makes. Only then, and only in a run without
// the Tailscale node, are the test places taken (ASKORUS_TEST_REG_ROOT,
// ASKORUS_TEST_START_MENU, the windows' answers): a released agent cannot
// be pointed at other places by its environment.
var testSeams = ""

// releaseBuild says this agent is a release made by release.ps1.
func releaseBuild() bool { return official == "1" && update.IsRelease(version) }

// selfTest says this run takes the test places.
func selfTest() bool { return testSeams == "1" && os.Getenv(noNodeEnv) == "1" }

// samePlace reports whether a and b are the same path (Windows paths in
// any case).
func samePlace(a, b string) bool { return update.SamePath(runtime.GOOS, a, b) }

// inside reports whether path is dir or inside it.
func inside(path, dir string) bool {
	if path == "" || dir == "" {
		return false
	}
	p, d := filepath.Clean(path), filepath.Clean(dir)
	if runtime.GOOS == "windows" {
		p, d = strings.ToLower(p), strings.ToLower(d)
	}
	rel, err := filepath.Rel(d, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// agentDirDeletable is nil when dir, the agent folder, may be deleted with
// all in it (uninstall -all). ASKORUS_AGENT_DIR can name any folder, so it
// is refused when it is empty or relative, a drive's root, the user's home
// or a folder holding it, or a link or junction to somewhere else; a folder
// other than the default one must hold the agent's settings (agent.json).
// A folder that is not there is nothing to delete.
func agentDirDeletable(dir string) error {
	if dir == "" || !filepath.IsAbs(dir) {
		return fail("the agent folder %q is not a full path; it was not deleted", "에이전트 폴더 %q가 전체 경로가 아니라 지우지 않았습니다", dir)
	}
	clean := filepath.Clean(dir)
	if filepath.Dir(clean) == clean {
		return fail("the agent folder %s is a drive's root; it was not deleted", "에이전트 폴더 %s가 드라이브의 맨 위라 지우지 않았습니다", clean)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && inside(home, clean) {
		return fail("the agent folder %s is your home folder or holds it; it was not deleted", "에이전트 폴더 %s가 사용자 폴더이거나 그것을 담고 있어 지우지 않았습니다", clean)
	}
	fi, err := os.Lstat(clean)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || reparsePoint(clean) || !fi.IsDir() {
		return fail("the agent folder %s is a link or junction to another place; it was not deleted", "에이전트 폴더 %s가 다른 곳을 가리키는 링크나 정션이라 지우지 않았습니다", clean)
	}
	if def, err := config.ConfigBase(); err == nil && samePlace(clean, def) {
		return nil
	}
	if _, err := os.Lstat(filepath.Join(clean, config.FileName)); err != nil {
		return fail("%s has no agent settings (%s); it was not deleted", "%s에 에이전트 설정(%s)이 없어 지우지 않았습니다", clean, config.FileName)
	}
	return nil
}
