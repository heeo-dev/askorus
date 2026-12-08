//go:build windows

package proc

import (
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

// systemPath is the user's PATH and the system's, from the registry, with
// %variables% expanded.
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
		v, _, err := key.GetStringValue("Path")
		key.Close()
		if err != nil {
			continue
		}
		if x, err := registry.ExpandString(v); err == nil {
			v = x
		}
		out = append(out, filepath.SplitList(v)...)
	}
	return out
}
