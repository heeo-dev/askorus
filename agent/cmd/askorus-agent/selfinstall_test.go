package main

import "testing"

// PR-5 (part 29): what the agent opened from Explorer does. Decision C: a
// downloaded file never replaces an installed agent, whatever the versions.
func TestDecideClick(t *testing.T) {
	rel := func(f clickFacts) clickFacts { f.Release = true; f.Mine = "0.7.1"; return f }
	for _, c := range []struct {
		name  string
		f     clickFacts
		act   clickAct
		newer bool
	}{
		{"administrator", clickFacts{Elevated: true, Release: true, Mine: "0.7.1"}, actElevated, false},
		{"administrator, dev build", clickFacts{Elevated: true, Mine: "0.7.1-dev"}, actElevated, false},
		{"dev build", clickFacts{Mine: "0.7.1-dev+abc"}, actDev, false},
		{"dev build, installed", clickFacts{Mine: "0.7.1-dev", Installed: "0.6.0"}, actDev, false},
		{"none installed", rel(clickFacts{}), actInstall, false},
		{"none installed, another agent runs", rel(clickFacts{Running: true}), actInstall, false},
		{"the installed one, off", rel(clickFacts{Here: true}), actStart, false},
		{"the installed one, on", rel(clickFacts{Here: true, Running: true}), actShowSetup, false},
		{"same version installed, off", rel(clickFacts{Installed: "0.7.1"}), actStart, false},
		{"same version installed, on", rel(clickFacts{Installed: "0.7.1", Running: true}), actShowSetup, false},
		{"newer file, off", rel(clickFacts{Installed: "0.7.0"}), actStart, true},
		{"newer file, on", rel(clickFacts{Installed: "0.7.0", Running: true}), actShowSetup, true},
		{"older file", rel(clickFacts{Installed: "0.8.0", Running: true}), actShowSetup, false},
		{"0.5.0 installed", rel(clickFacts{Installed: "0.5.0"}), actStart, true},
		{"0.4.9 installed", rel(clickFacts{Installed: "0.4.9"}), actOldInstall, false},
		{"0.4.9 installed and on", rel(clickFacts{Installed: "0.4.9", Running: true}), actOldInstall, false},
		{"broken install", rel(clickFacts{Broken: true}), actOldInstall, false},
		{"a branch build installed", rel(clickFacts{Installed: "0.6.0-dev+abc", Running: true}), actShowSetup, false},
	} {
		act, newer := decideClick(c.f)
		if act != c.act || newer != c.newer {
			t.Errorf("%s: %v %v, want %v %v", c.name, act, newer, c.act, c.newer)
		}
		if (c.f.Installed != "" || c.f.Broken) && act == actInstall {
			t.Errorf("%s: installs over an installed agent", c.name)
		}
	}
}

func TestSaidVersion(t *testing.T) {
	for said, want := range map[string]string{
		"askorus-agent 0.7.1\r\n":        "0.7.1",
		"askorus-agent 0.7.1-dev+abc":    "0.7.1-dev+abc",
		"":                               "",
		"askorus-agent":                  "",
		"askorus-agent ":                 "",
		"something 0.7.1":                "",
		"askorus-agent 0.7.1 and more":   "",
		"error: askorus-agent 0.7.1 bad": "",
	} {
		if got := saidVersion(said); got != want {
			t.Errorf("%q: %q, want %q", said, got, want)
		}
	}
}

// Decision G: the shortcut is made once; the entry follows the version.
func TestShellNext(t *testing.T) {
	for _, c := range []struct {
		marker      string
		ok          bool
		entry, link bool
	}{
		{"", false, true, true},
		{"0.7.0\n", true, true, false},
		{"0.7.1\r\n", true, false, false},
		{"", true, true, false},
	} {
		entry, link := shellNext(c.marker, c.ok, "0.7.1")
		if entry != c.entry || link != c.link {
			t.Errorf("%q %v: %v %v, want %v %v", c.marker, c.ok, entry, link, c.entry, c.link)
		}
	}
}
