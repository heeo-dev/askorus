// Package tray is the taskbar icon of the PC agent on Windows (#59), without
// the Windows part: what the icon shows, what its menu holds and the
// messages between the agent and the icon. It runs and is tested on every
// system; the window code lives elsewhere and only draws what this decides.
//
// The icon is a child process of `serve` (Phase 1 plan part 29, decision F).
// The agent sends it a Snapshot whenever something changes, and the icon
// sends back what the person chose (Request). The icon does no work of its
// own: the agent checks every request and runs it with its own code.
package tray

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf16"
)

// Snapshot is everything the icon shows, as the agent sees it now.
type Snapshot struct {
	Lang      string   `json:"lang"` // LangKo or LangEn
	Tailnet   Tailnet  `json:"tailnet"`
	Devices   []Device `json:"devices,omitempty"`
	AIs       []AI     `json:"ais,omitempty"`
	Update    Update   `json:"update"`
	PairAsks  bool     `json:"pairAsks,omitempty"` // a phone waits for the PC's yes or no (#58)
	Autostart bool     `json:"autostart,omitempty"`
	SetupDone bool     `json:"setupDone,omitempty"`
	// Setup says the agent has the setup window (part 29, PR-4); until
	// then the menu has no item for it and its status line does nothing.
	Setup bool `json:"setup,omitempty"`
	// Logs is the folder Open logs folder shows: the agent's logs folder.
	Logs string    `json:"logs,omitempty"`
	Now  time.Time `json:"now"` // when the agent made it; expiry is judged against it
}

// Tailnet is the agent's own Tailscale device (#57).
type Tailnet struct {
	SignedIn  bool      `json:"signedIn,omitempty"`
	Account   string    `json:"account,omitempty"`
	KeyExpiry time.Time `json:"keyExpiry,omitzero"` // zero when it never has to sign in again
}

// Device is a paired phone.
type Device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AI is one of the AIs the agent asks.
type AI struct {
	ID    string `json:"id"`    // one of AIIDs
	Name  string `json:"name"`  // shown, such as "Claude Code"
	State string `json:"state"` // AIMissing, AISignedOut, AIExpiring or AIReady
	// LoginEnds is when its sign-in ends, when the AI says (zero otherwise).
	LoginEnds time.Time `json:"loginEnds,omitzero"`
}

// The states of an AI.
const (
	AIMissing   = "missing"    // not on this PC
	AISignedOut = "signed_out" // there, but not signed in
	AIExpiring  = "expiring"   // signed in, and the sign-in ends soon
	AIReady     = "ready"
)

// Update is the agent's update as the icon shows it. The icon never asks
// GitHub: Latest is what the agent already knows (a phone's check, or the
// person's Check for updates), decision A of part 29.
type Update struct {
	On      bool   `json:"on,omitempty"`  // updates are on
	Can     bool   `json:"can,omitempty"` // this agent can update itself
	Current string `json:"current"`
	Latest  string `json:"latest,omitempty"`
	Newer   bool   `json:"newer,omitempty"`
	Running bool   `json:"running,omitempty"`
	// The work an update would cut off now, for the question before it.
	BusyAsks    int `json:"busyAsks,omitempty"`
	BusyFolders int `json:"busyFolders,omitempty"`
}

// Icon is the picture the icon shows.
type Icon int

const (
	IconConnected Icon = iota // the plain logo
	IconAttention             // a yellow dot
	IconUpdate                // a blue dot: a newer version is known
	IconUpdating              // a grey dot
)

func (i Icon) String() string {
	switch i {
	case IconConnected:
		return "connected"
	case IconAttention:
		return "attention"
	case IconUpdate:
		return "update"
	case IconUpdating:
		return "updating"
	}
	return fmt.Sprintf("Icon(%d)", int(i))
}

// KeyWarn is how long before the Tailscale sign-in ends the icon says so.
const KeyWarn = 7 * 24 * time.Hour

// Reason is why the icon asks for attention, most urgent first.
type Reason int

const (
	ReasonPairAsks    Reason = iota + 1 // a phone waits for the PC's answer
	ReasonSignIn                        // Tailscale is not signed in
	ReasonKeyExpiring                   // the Tailscale sign-in ends soon
	ReasonNoAI                          // no AI is ready
	ReasonAIExpiring                    // an AI's sign-in ends soon
	ReasonNoPhone                       // no phone is paired
)

// Reasons lists why s needs attention, most urgent first. An AI that is
// missing or signed out only counts when no AI is ready: one the person
// does not use must not keep the dot on for good.
func Reasons(s Snapshot) []Reason {
	var r []Reason
	if s.PairAsks {
		r = append(r, ReasonPairAsks)
	}
	if !s.Tailnet.SignedIn {
		r = append(r, ReasonSignIn)
	} else if !s.Tailnet.KeyExpiry.IsZero() && s.Tailnet.KeyExpiry.Sub(s.Now) < KeyWarn {
		r = append(r, ReasonKeyExpiring)
	}
	ready, expiring := 0, false
	for _, a := range s.AIs {
		switch a.State {
		case AIReady:
			ready++
		case AIExpiring:
			ready++
			expiring = true
		}
	}
	if ready == 0 {
		r = append(r, ReasonNoAI)
	}
	if expiring {
		r = append(r, ReasonAIExpiring)
	}
	if len(s.Devices) == 0 {
		r = append(r, ReasonNoPhone)
	}
	return r
}

// IconFor is the picture for s. An update under way comes first, then
// what needs the person, then a newer version.
func IconFor(s Snapshot) Icon {
	switch {
	case s.Update.Running:
		return IconUpdating
	case len(Reasons(s)) > 0:
		return IconAttention
	case s.Update.On && s.Update.Newer:
		return IconUpdate
	}
	return IconConnected
}

// readyAIs counts the AIs that can answer now.
func readyAIs(s Snapshot) int {
	n := 0
	for _, a := range s.AIs {
		if a.State == AIReady || a.State == AIExpiring {
			n++
		}
	}
	return n
}

// StatusLine is the first line of the menu and the tooltip:
// "Askorus · 연결됨 · 폰 2대 · AI 3개", or the most urgent reason.
func StatusLine(s Snapshot) string {
	t := textFor(s.Lang)
	parts := []string{"Askorus"}
	switch r := Reasons(s); {
	case s.Update.Running:
		parts = append(parts, t.updating)
	case len(r) > 0:
		parts = append(parts, t.attention+": "+reasonText(t, s, r[0]))
	case s.Update.On && s.Update.Newer:
		parts = append(parts, fmt.Sprintf(t.updateKnown, s.Update.Latest))
	default:
		parts = append(parts, t.connected, count(t.phones, t.phone1, len(s.Devices)), count(t.ais, t.ai1, readyAIs(s)))
	}
	return strings.Join(parts, " · ")
}

// count words n with the form for one when n is 1.
func count(many, one string, n int) string {
	if n == 1 {
		return fmt.Sprintf(one, n)
	}
	return fmt.Sprintf(many, n)
}

func reasonText(t text, s Snapshot, r Reason) string {
	switch r {
	case ReasonPairAsks:
		return t.pairAsks
	case ReasonSignIn:
		return t.signIn
	case ReasonKeyExpiring:
		return t.keyExpiring
	case ReasonNoAI:
		return t.noAI
	case ReasonAIExpiring:
		for _, a := range s.AIs {
			if a.State == AIExpiring {
				return fmt.Sprintf(t.aiExpiring, a.Name)
			}
		}
	case ReasonNoPhone:
		return t.noPhone
	}
	return ""
}

// TipMax is how many UTF-16 units Windows keeps of a notification icon's
// tooltip (NOTIFYICONDATAW.szTip holds 128 with the ending zero).
const TipMax = 127

// Tooltip is StatusLine cut to fit the icon's tooltip.
func Tooltip(s Snapshot) string {
	return cutUTF16(StatusLine(s), TipMax)
}

// cutUTF16 cuts s to at most n UTF-16 units, never inside a character, and
// ends a cut line with "…".
func cutUTF16(s string, n int) string {
	if len(utf16.Encode([]rune(s))) <= n {
		return s
	}
	var b strings.Builder
	used := 0
	for _, r := range s {
		w := len(utf16.Encode([]rune{r}))
		if used+w > n-1 {
			break
		}
		b.WriteRune(r)
		used += w
	}
	return b.String() + "…"
}
