package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/heeo-dev/askorus/agent/internal/config"
	"github.com/heeo-dev/askorus/agent/internal/core"
	"github.com/heeo-dev/askorus/agent/internal/devices"
	"github.com/heeo-dev/askorus/agent/internal/hidden"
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

// inside reports whether path is dir or inside it, as written.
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

// plainPath is p without the \\?\ form of Windows (\\?\UNC\ is \\) and
// cleaned, so a trailing separator says nothing more.
func plainPath(p string) string {
	if runtime.GOOS == "windows" {
		if rest, ok := strings.CutPrefix(p, `\\?\UNC\`); ok {
			p = `\\` + rest
		} else {
			p = strings.TrimPrefix(p, `\\?\`)
		}
	}
	if p == "" {
		return ""
	}
	return filepath.Clean(p)
}

// realPlace is where p really is: the longest part of it that is there is
// followed through every junction, link, short (8.3) name and substituted
// drive to its final path, and the rest is added as written. Two names of
// one folder have the same real place (#88 review).
func realPlace(p string) string {
	p = plainPath(p)
	rest := ""
	for q := p; q != ""; {
		if r, err := finalPath(q); err == nil {
			return filepath.Join(plainPath(r), rest)
		}
		parent := filepath.Dir(q)
		if parent == q {
			break
		}
		rest = filepath.Join(filepath.Base(q), rest)
		q = parent
	}
	return p
}

// overlap reports whether a and b are one folder or one holds the other,
// as written or where they really are.
func overlap(a, b string) bool {
	if inside(a, b) || inside(b, a) {
		return true
	}
	ra, rb := realPlace(a), realPlace(b)
	return inside(ra, rb) || inside(rb, ra)
}

// linkedOnTheWay reports whether p, or a folder on the way to it, is a
// junction, a link or another reparse point.
func linkedOnTheWay(p string) bool {
	p = plainPath(p)
	for q := p; ; {
		if reparsePoint(q) {
			return true
		}
		parent := filepath.Dir(q)
		if parent == q {
			return false
		}
		q = parent
	}
}

// errAgentDirLinked: the agent folder is reached through a junction, a
// link or another name for it.
func errAgentDirLinked(dir string) error {
	return fail("the agent folder %s is reached through a junction, a link or another name for a folder; it was not deleted",
		"에이전트 폴더 %s가 정션, 링크나 폴더의 다른 이름을 거쳐 닿는 곳이라 지우지 않았습니다", dir)
}

// agentDirDeletable is nil when the agent's files in dir, the agent folder,
// may be deleted (uninstall -all). ASKORUS_AGENT_DIR can name any folder,
// so it is refused when it is empty or relative, a drive's root, the
// user's home or a folder holding it (where they really are), or reached
// through a junction, a link or another name (a short name, a substituted
// drive); a folder other than the default one must hold the agent's
// settings (agent.json). A folder that is not there is nothing to delete.
// Only the agent's own files are deleted then (clearAgentFiles).
func agentDirDeletable(dir string) error {
	clean := plainPath(dir)
	if clean == "" || !filepath.IsAbs(clean) {
		return fail("the agent folder %q is not a full path; it was not deleted", "에이전트 폴더 %q가 전체 경로가 아니라 지우지 않았습니다", dir)
	}
	real := realPlace(clean)
	if filepath.Dir(clean) == clean || filepath.Dir(real) == real {
		return fail("the agent folder %s is a drive's root; it was not deleted", "에이전트 폴더 %s가 드라이브의 맨 위라 지우지 않았습니다", clean)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && (inside(home, clean) || inside(realPlace(home), real)) {
		return fail("the agent folder %s is your home folder or holds it; it was not deleted", "에이전트 폴더 %s가 사용자 폴더이거나 그것을 담고 있어 지우지 않았습니다", clean)
	}
	fi, err := os.Lstat(clean)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || !fi.IsDir() || reparsePoint(clean) {
		return errAgentDirLinked(clean)
	}
	// On Windows also a junction on the way or another name for the folder.
	// macOS reaches its temp folders through /var, a link of the system's,
	// so there only the folder itself is checked; where it really is is
	// checked above all the same.
	if runtime.GOOS == "windows" && (linkedOnTheWay(clean) || !samePlace(real, longPath(clean))) {
		return errAgentDirLinked(clean)
	}
	if def, err := config.ConfigBase(); err == nil && samePlace(real, realPlace(def)) {
		return nil
	}
	if fi, err := os.Lstat(filepath.Join(clean, config.FileName)); err != nil || !fi.Mode().IsRegular() {
		return fail("%s has no agent settings (%s); it was not deleted", "%s에 에이전트 설정(%s)이 없어 지우지 않았습니다", clean, config.FileName)
	}
	return nil
}

// The files and folders the agent makes in its folder: uninstall -all
// deletes these and nothing else (#88 review). The settings (agent.json)
// go last, so a delete that stops can be run again.
var (
	agentFiles = []string{
		pidFile, devices.FileName, hidden.FileName, oldJudgeSchemaFile, core.SynthSchemaFile, core.RefineSchemaFile,
		"pairing.json", "pairing-request.json", "pairing-decision.json", "pairing-result.json", "pairing-alive",
		"pairing-used.json", "pairing-qr.png", nodeFile, nodeRequestFile, trayStoppedFile, trayToldFile, trayToldLock,
		"update.json", "update-progress.json", "update.lock", "update.lock.take",
	}
	agentFolders = []string{"logs", nodeDir, "uploads", "made", "test-tray"}
)

// agentFile reports whether name, in the agent folder, is one the agent
// makes: one of the lists, a file being written in place of one of them
// (.<name>.*), the update lock's own file (update.lock.<pid>.tmp), or the
// lock of a running agent on macOS and Linux (agent-<port>.lock).
func agentFile(name string) (file, folder bool) {
	switch {
	case name == config.FileName || slices.Contains(agentFiles, name):
		return true, false
	case slices.Contains(agentFolders, name):
		return false, true
	case strings.HasPrefix(name, "update.lock.") && strings.HasSuffix(name, ".tmp"):
		return true, false
	case strings.HasPrefix(name, "agent-") && strings.HasSuffix(name, ".lock"):
		return true, false
	}
	for _, f := range append([]string{config.FileName}, agentFiles...) {
		if strings.HasPrefix(name, "."+f+".") {
			return true, false
		}
	}
	return false, false
}

// clearAgentFiles deletes the agent's own files and folders in dir (see
// agentFile) and leaves every other file; it returns the names left. A
// folder of the list that is a junction or a link loses only the link. The
// update lock a running process holds is left to it, and so is agent.json:
// the ground to run the delete again, removed by removeSettings once all
// the rest of the uninstall is done (#88 review). An error says what could
// not be deleted.
func clearAgentFiles(dir string) (left []string, err error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var failed []error
	for _, e := range entries {
		name := e.Name()
		file, folder := agentFile(name)
		path := filepath.Join(dir, name)
		switch {
		case name == config.FileName:
			continue
		case name == "update.lock":
			if h := update.LockHolder(dir); h > 0 && (h == os.Getpid() || updatePID(h)) {
				continue // held: let go by its holder
			}
		case !file && !folder:
			left = append(left, name)
			continue
		}
		fi, err := os.Lstat(path)
		if err != nil {
			failed = append(failed, err)
			continue
		}
		if folder && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 && !reparsePoint(path) {
			err = os.RemoveAll(path)
		} else {
			err = os.Remove(path) // a file, or only the link itself
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			failed = append(failed, err)
		}
	}
	if len(failed) > 0 {
		return left, errors.Join(failed...)
	}
	return left, nil
}

// removeSettings deletes agent.json, the last of the agent's files.
func removeSettings(dir string) error {
	if err := os.Remove(filepath.Join(dir, config.FileName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// errLeftInAgentDir: files the agent did not make stay in its folder.
func errLeftInAgentDir(dir string, left []string) error {
	return fail("files the agent did not make were left in %s: %s", "에이전트가 만들지 않은 파일은 %s에 그대로 두었습니다: %s", dir, strings.Join(left, ", "))
}
