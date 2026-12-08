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
// (#89 review). It reports whether PATH changed.
func RefreshPath() bool {
	pathMu.Lock()
	defer pathMu.Unlock()
	cur := filepath.SplitList(os.Getenv("PATH"))
	have := map[string]bool{}
	for _, e := range cur {
		have[pathKey(e)] = true
	}
	var add []string
	for _, e := range SystemPath() {
		e = strings.TrimSpace(e)
		if e == "" || !filepath.IsAbs(e) || have[pathKey(e)] {
			continue
		}
		have[pathKey(e)] = true
		add = append(add, e)
	}
	if len(add) == 0 {
		return false
	}
	os.Setenv("PATH", strings.Join(append(cur, add...), string(os.PathListSeparator)))
	return true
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
