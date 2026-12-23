package tray

import "fmt"

// Item is one line of the icon's menu.
type Item struct {
	Label    string
	Enabled  bool
	Checked  bool
	Children []Item
	// Separator draws a line instead of an item.
	Separator bool
	// Local is what the icon does itself (one of the Local values); "" when
	// the item asks the agent (Request) or does nothing.
	Local string
	// Arg is what a Local item acts on: an AI's id (one of AIIDs) for
	// LocalInstallPage and LocalCopyInstall. The page and the command
	// themselves are fixed in this package (InstallPage, InstallCommand).
	Arg string
	// Request is what the icon sends the agent when the item is chosen; nil
	// for a Local item. Items whose request changes something the person
	// may regret (sign out, disconnect, update, quit) are asked about first:
	// Confirm says so.
	Request *Request
	Confirm bool
}

// What the icon does without the agent.
const (
	LocalOpenSetup = "open-setup" // the setup window
	LocalOpenLogs  = "open-logs"  // the logs folder, in Explorer
	LocalAbout     = "about"      // the About window
	// An AI's official install page, opened in the browser, and its
	// official install command, copied (decision N): the icon runs no
	// installer.
	LocalInstallPage = "install-page"
	LocalCopyInstall = "copy-install"
	// The phone app's Google Play page (PlayStorePage), opened in the browser.
	LocalPlayStore = "play-store"
)

// Menu is the icon's menu for s, top to bottom (part 29). There is no
// "Add a phone": a phone pairs from the app, and the PC answers in the
// window that comes up then (decision I).
func Menu(s Snapshot) []Item {
	t := textFor(s.Lang)
	sep := Item{Separator: true}
	status := Item{Label: StatusLine(s)}
	if s.Setup {
		status.Enabled, status.Local = true, LocalOpenSetup
	}
	items := []Item{status, sep}
	if s.Setup {
		items = append(items, Item{Label: t.openSetup, Enabled: true, Local: LocalOpenSetup})
	}
	items = append(items,
		devicesItem(t, s),
		tailscaleItem(t, s),
		updateItem(t, s),
		sep,
		Item{Label: t.autostart, Enabled: true, Checked: s.Autostart, Request: autostartRequest(!s.Autostart)},
		Item{Label: t.openLogs, Enabled: s.Logs != "", Local: LocalOpenLogs},
		Item{Label: t.about, Enabled: true, Local: LocalAbout},
		sep,
		Item{Label: t.quit, Enabled: true, Request: &Request{Do: DoQuit}, Confirm: true},
	)
	return items
}

func devicesItem(t text, s Snapshot) Item {
	it := Item{Label: t.devices, Enabled: true}
	if len(s.Devices) == 0 {
		it.Children = []Item{{Label: t.noDevices}}
		return it
	}
	for _, d := range s.Devices {
		it.Children = append(it.Children, Item{
			Label:   fmt.Sprintf(t.disconnect, d.Name),
			Enabled: true,
			Request: &Request{Do: DoRevoke, Arg: d.ID},
			Confirm: true,
		})
	}
	return it
}

func tailscaleItem(t text, s Snapshot) Item {
	if s.Tailnet.SignedIn {
		return Item{Label: t.tailscaleOut, Enabled: true, Request: &Request{Do: DoTailscaleLogout}, Confirm: true}
	}
	return Item{Label: t.tailscaleIn, Enabled: true, Request: &Request{Do: DoTailscaleLogin}}
}

// updateItem is Check for updates, or Update to the newer version the
// agent knows of. Checking asks GitHub then, and only then (decision A);
// updating takes the phone's way (decision B), asked about first.
func updateItem(t text, s Snapshot) Item {
	u := s.Update
	switch {
	case u.Running:
		return Item{Label: t.updateRunning}
	case !u.On:
		return Item{Label: t.updatesOff}
	case !u.Can:
		return Item{Label: t.checkUpdate}
	case u.Newer && u.Latest != "":
		return Item{Label: fmt.Sprintf(t.updateTo, u.Latest), Enabled: true, Request: &Request{Do: DoUpdateStart, Arg: u.Latest}, Confirm: true}
	}
	return Item{Label: t.checkUpdate, Enabled: true, Request: &Request{Do: DoUpdateCheck}}
}

func autostartRequest(on bool) *Request {
	if on {
		return &Request{Do: DoAutostart, Arg: "on"}
	}
	return &Request{Do: DoAutostart, Arg: "off"}
}
