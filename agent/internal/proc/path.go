package proc

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// SystemPath is the PATH a program started now would get, entry by entry:
// on Windows the user's and the system's PATH from the registry (an
// installer changes them, not the running agent's environment); elsewhere
// nothing. Tests replace it.
var SystemPath = systemPath

var pathMu sync.Mutex

// RefreshPath adds to this process's PATH the entries of SystemPath it
// does not have yet, at the end, so that an AI installed while the agent
// runs is found the way it would be after a restart. Only absolute
// entries are taken: the current folder and relative entries never are
// (#89 review). PATH as it was is kept word for word, its quotes too: only
// the new entries are written, each as one entry (a Windows folder with a
// ';' in quotes, #89 second review). It reports whether PATH changed.
func RefreshPath() bool {
	pathMu.Lock()
	defer pathMu.Unlock()
	return refreshPath()
}

func refreshPath() bool {
	raw := os.Getenv("PATH")
	if runtime.GOOS == "windows" && strings.Count(raw, `"`)%2 == 1 {
		return false // an open quote would swallow what is added
	}
	have := map[string]bool{}
	for _, e := range filepath.SplitList(raw) {
		have[pathKey(e)] = true
	}
	var add []string
	for _, e := range SystemPath() {
		e = strings.TrimSpace(e)
		if e == "" || !filepath.IsAbs(e) || have[pathKey(e)] {
			continue
		}
		w, ok := pathEntry(e)
		if !ok {
			continue
		}
		have[pathKey(e)] = true
		add = append(add, w)
	}
	if len(add) == 0 {
		return false
	}
	sep := string(os.PathListSeparator)
	next := strings.Join(add, sep)
	switch {
	case raw == "":
	case strings.HasSuffix(raw, sep):
		next = raw + next
	default:
		next = raw + sep + next
	}
	os.Setenv("PATH", next)
	return true
}

// pathEntry is folder e written as one PATH entry: on Windows a folder
// with the list separator goes in quotes, as Windows reads it; elsewhere
// such a folder cannot be written and is left out, as is a Windows folder
// with a quote in it.
func pathEntry(e string) (string, bool) {
	if runtime.GOOS == "windows" && strings.Contains(e, `"`) {
		return "", false
	}
	if !strings.ContainsRune(e, os.PathListSeparator) {
		return e, true
	}
	if runtime.GOOS != "windows" {
		return "", false
	}
	return `"` + e + `"`, true
}

// pathKey is a PATH entry as compared: Windows' are not case sensitive,
// and a trailing separator does not count.
func pathKey(e string) string {
	e = strings.TrimRight(filepath.Clean(e), `\/`)
	if runtime.GOOS == "windows" {
		e = strings.ToLower(e)
	}
	return e
}
