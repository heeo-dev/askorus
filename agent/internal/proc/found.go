package proc

import (
	"os"
	"sync"
)

// Found is the program an adapter found for its AI, which it looks for
// again on Again: an AI installed while the agent runs (from the setup
// window) is then used by the asks and the setup window alike, with the
// same lookup the adapter made at the start (#89 review).
type Found struct {
	find func() (string, error)
	mu   sync.RWMutex
	exe  string
	err  error
}

// NewFound looks for the program with find now.
func NewFound(find func() (string, error)) *Found {
	f := &Found{find: find}
	f.exe, f.err = find()
	return f
}

// Get is the program found and the error of the last lookup.
func (f *Found) Get() (string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.exe, f.err
}

// Exe is the program found ("" when none).
func (f *Found) Exe() string { exe, _ := f.Get(); return exe }

// Err is why no program was found (nil when one was).
func (f *Found) Err() error { _, err := f.Get(); return err }

// Again looks again when no program was found or the one found is gone,
// and reports whether the result changed. A program that is there is kept.
func (f *Found) Again() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err == nil {
		if _, err := os.Stat(f.exe); err == nil {
			return false
		}
	}
	exe, err := f.find()
	changed := exe != f.exe || (err == nil) != (f.err == nil)
	f.exe, f.err = exe, err
	return changed
}
