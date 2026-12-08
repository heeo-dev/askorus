package tray

// The agent and its icon talk over the icon's standard input and output,
// pipes the icon inherits from the agent that started it: one JSON object
// per line. No socket or port is opened for it (part 29). Both ends are the
// same program, so a line that does not fit these types is a bug, and the
// reader stops at it.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// ToIcon is a line from the agent to the icon.
type ToIcon struct {
	Type   string    `json:"type"` // one of the Type values
	State  *Snapshot `json:"state,omitempty"`
	Notice *Notice   `json:"notice,omitempty"`
	URL    string    `json:"url,omitempty"`
	// ID asks the icon to say DoShown with it once Windows took the
	// balloon (TypeNotify): only then is it put in the record of what was
	// told (#89 second review).
	ID string `json:"id,omitempty"`
}

// The types of ToIcon.
const (
	TypeState     = "state"      // what to show now (State)
	TypeNotify    = "notify"     // one balloon (Notice), decision O
	TypeShowSetup = "show-setup" // open the setup window (an exe opened again, part 29)
	TypeOpenURL   = "open-url"   // open URL in the browser: a Tailscale sign-in link only
)

// LoginURLOK reports whether u is a link the icon opens: a Tailscale
// sign-in link (https://login.tailscale.com/...). The agent sends nothing
// else to the browser, so the icon refuses anything else.
func LoginURLOK(u string) bool {
	p, err := url.Parse(u)
	return err == nil && p.Scheme == "https" && p.Host == "login.tailscale.com" && p.User == nil &&
		len(u) <= 2048 && !strings.ContainsAny(u, "\"\\ \t\r\n")
}

// Notice is a balloon from the icon.
type Notice struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// The room Windows gives a balloon (NOTIFYICONDATAW.szInfoTitle and
// szInfo, with the ending zero).
const (
	NoticeTitleMax = 63
	NoticeTextMax  = 255
)

// Fit cuts n to what a balloon shows.
func (n Notice) Fit() Notice {
	return Notice{Title: cutUTF16(n.Title, NoticeTitleMax), Text: cutUTF16(n.Text, NoticeTextMax)}
}

// Request is a line from the icon to the agent: what the person chose. The
// agent checks it again against its own state before it does anything.
type Request struct {
	Do  string `json:"do"`
	Arg string `json:"arg,omitempty"`
}

// The requests. There is none that opens a pairing window (decision I).
const (
	DoRevoke          = "revoke"           // Arg: a paired device's id
	DoTailscaleLogin  = "tailscale-login"  // get a sign-in link and open it
	DoTailscaleLogout = "tailscale-logout" //
	DoAutostart       = "autostart"        // Arg: "on" or "off"
	DoUpdateCheck     = "update-check"     // ask GitHub now (decision A)
	DoUpdateStart     = "update-start"     // Arg: the version the icon showed (decision B)
	DoAILogin         = "ai-login"         // Arg: one of AIIDs; its sign-in in a window of its own (decision N)
	DoAIRead          = "ai-read"          // the setup window is shown: look for the AIs and read them now
	DoShown           = "notice-shown"     // Arg: a balloon's ID; Windows took it
	DoQuit            = "quit"             // stop the agent (decision K)
)

// AIIDs are the AIs the agent asks, by the names their adapters use.
var AIIDs = []string{"claude", "codex", "opencode", "agy"}

var (
	deviceID = regexp.MustCompile(`^[0-9a-f]{1,64}$`)
	release  = regexp.MustCompile(`^[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}$`)
	noticeID = regexp.MustCompile(`^[0-9]{1,19}$`)
)

// ErrBadRequest is a request the agent does not take.
var ErrBadRequest = errors.New("not a request the agent takes")

// Check reports whether r is a request the agent takes, by its form.
func (r Request) Check() error {
	bad := func(why string) error { return fmt.Errorf("%w: %s %q: %s", ErrBadRequest, r.Do, r.Arg, why) }
	switch r.Do {
	case DoTailscaleLogin, DoTailscaleLogout, DoUpdateCheck, DoAIRead, DoQuit:
		if r.Arg != "" {
			return bad("takes nothing")
		}
	case DoRevoke:
		if !deviceID.MatchString(r.Arg) {
			return bad("not a device id")
		}
	case DoAutostart:
		if r.Arg != "on" && r.Arg != "off" {
			return bad("on or off")
		}
	case DoUpdateStart:
		if !release.MatchString(r.Arg) {
			return bad("not a release version")
		}
	case DoAILogin:
		if !slices.Contains(AIIDs, r.Arg) {
			return bad("not an AI the agent asks")
		}
	case DoShown:
		if !noticeID.MatchString(r.Arg) {
			return bad("not a balloon's id")
		}
	default:
		return bad("unknown")
	}
	return nil
}

// The longest lines: a request is short, a snapshot holds a list of
// devices and AIs.
const (
	MaxRequestLine = 1 << 10
	MaxIconLine    = 256 << 10
)

// ErrLineTooLong is a line past its limit.
var ErrLineTooLong = errors.New("line too long")

// EncodeRequest is r as one line, checked.
func EncodeRequest(r Request) ([]byte, error) {
	if err := r.Check(); err != nil {
		return nil, err
	}
	return line(r, MaxRequestLine)
}

// DecodeRequest reads one line from the icon.
func DecodeRequest(b []byte) (Request, error) {
	var r Request
	if err := decode(b, MaxRequestLine, &r); err != nil {
		return Request{}, err
	}
	return r, r.Check()
}

// Check reports whether m is a message the icon takes.
func (m ToIcon) Check() error {
	switch m.Type {
	case TypeState:
		if m.State == nil || m.Notice != nil || m.URL != "" {
			return errors.New("a state message holds a snapshot only")
		}
	case TypeNotify:
		if m.Notice == nil || m.State != nil || m.URL != "" {
			return errors.New("a notify message holds a notice only")
		}
	case TypeShowSetup:
		if m.State != nil || m.Notice != nil || m.URL != "" {
			return errors.New("show-setup holds nothing")
		}
	case TypeOpenURL:
		if m.State != nil || m.Notice != nil || !LoginURLOK(m.URL) {
			return errors.New("open-url holds a Tailscale sign-in link only")
		}
	default:
		return fmt.Errorf("unknown message type %q", m.Type)
	}
	return nil
}

// EncodeToIcon is m as one line, checked.
func EncodeToIcon(m ToIcon) ([]byte, error) {
	if err := m.Check(); err != nil {
		return nil, err
	}
	return line(m, MaxIconLine)
}

// DecodeToIcon reads one line from the agent.
func DecodeToIcon(b []byte) (ToIcon, error) {
	var m ToIcon
	if err := decode(b, MaxIconLine, &m); err != nil {
		return ToIcon{}, err
	}
	return m, m.Check()
}

func line(v any, max int) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(b)+1 > max {
		return nil, ErrLineTooLong
	}
	return append(b, '\n'), nil
}

// decode takes exactly one JSON object with no field it does not know.
func decode(b []byte, max int, v any) error {
	if len(b) > max {
		return ErrLineTooLong
	}
	d := json.NewDecoder(bytes.NewReader(bytes.TrimRight(b, "\r\n")))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	// Only the end of the line may follow. Decoder.More looks for the end
	// of an array or object, not of the input, so it would take a stray
	// ] or } after the object (R-202).
	var rest json.RawMessage
	if err := d.Decode(&rest); err != io.EOF {
		return errors.New("something after the object on a line")
	}
	return nil
}

// LineReader reads the lines of one side, none longer than its limit.
type LineReader struct {
	r   *bufio.Reader
	max int
}

// NewLineReader reads r with lines up to max bytes.
func NewLineReader(r io.Reader, max int) *LineReader {
	return &LineReader{r: bufio.NewReaderSize(r, 4096), max: max}
}

// Next is the next line without its end. At a line past the limit it
// returns ErrLineTooLong and should not be called again.
func (l *LineReader) Next() ([]byte, error) {
	var buf []byte
	for {
		part, err := l.r.ReadSlice('\n')
		buf = append(buf, part...)
		if len(buf) > l.max {
			return nil, ErrLineTooLong
		}
		switch {
		case err == nil:
			return bytes.TrimRight(buf, "\r\n"), nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF) && len(buf) > 0:
			return nil, io.ErrUnexpectedEOF // the other side ended inside a line
		default:
			return nil, err
		}
	}
}
