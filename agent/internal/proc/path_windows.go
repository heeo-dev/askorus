//go:build windows

package proc

import (
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

// systemPath is the user's PATH and the system's, from the registry, with
// %variables% expanded where Windows expands them.
func systemPath() []string {
	var out []string
	for _, k := range []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`},
		{registry.CURRENT_USER, `Environment`},
	} {
		key, err := registry.OpenKey(k.root, k.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v, typ, err := key.GetStringValue("Path")
		key.Close()
		if err != nil {
			continue
		}
		out = append(out, filepath.SplitList(expandPath(v, typ))...)
	}
	return out
}

// expandPath is a registry PATH value as a program started now gets it:
// %variables% are expanded only in a REG_EXPAND_SZ value, as Windows does;
// a REG_SZ value is taken as written (#89 second review).
func expandPath(v string, typ uint32) string {
	if typ != registry.EXPAND_SZ {
		return v
	}
	if x, err := registry.ExpandString(v); err == nil {
		return x
	}
	return v
}
