//go:build !windows

package proc

// systemPath: on macOS and Linux the AI programs' own folders are looked
// in anyway (LookUsual).
func systemPath() []string { return nil }
