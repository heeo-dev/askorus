//go:build !windows

package main

import "errors"

// startInConsole: the setup window is Windows' (the icon runs only there).
func startInConsole(string, []string, string) (func(), error) {
	return nil, errors.New("no sign-in window on this system")
}
