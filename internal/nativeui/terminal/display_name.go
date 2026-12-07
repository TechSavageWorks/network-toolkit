package terminal

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"networktoolkit/internal/nativeui/term"
)

// The bounded, display-only grammar from web/assets/terminal-prompt-labels.js.
// No recognized label is ever used as a host, credential or readiness signal.
const (
	promptHost = `([A-Za-z0-9][A-Za-z0-9_.-]{0,99})`
	promptUser = `[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}`
	promptPath = `(?:~[A-Za-z0-9_./-]*|/[A-Za-z0-9_./~+-]*)`
	promptMode = `(?:config(?:-[A-Za-z0-9_./-]+)?|conf(?:-[A-Za-z0-9_./-]+)?|vlan-[0-9]+|eth-[0-9/]+|stacking)`
)

type promptPattern struct {
	rx      *regexp.Regexp
	variant string
}

func promptRE(expr, variant string) promptPattern {
	return promptPattern{regexp.MustCompile("^" + expr + " ?$"), variant}
}

var displayPatterns = []promptPattern{
	promptRE(promptUser+`@`+promptHost+`(?::`+promptPath+`)?[#$>]`, ""),
	promptRE(`\[`+promptUser+`@`+promptHost+`\](?: /[A-Za-z0-9_./-]*)? ?(?:>|<SAFE>)`, ""),
	promptRE(`\[`+promptUser+`@`+promptHost+`:(?:`+promptPath+`|[0-9]{1,5})\][#$]?`, ""),
	promptRE(promptUser+`@`+promptHost+` `+promptPath+` ?[>%]`, ""),
	promptRE(promptHost+`%`, ""),
	promptRE(`\[`+promptHost+`\]: PS [A-Za-z]:\\[A-Za-z0-9_ .\\/-]*>`, ""),
	promptRE(`(?:RP|LC)/[0-9]+/(?:RP|RSP|LC)?[0-9]+/CPU[0-9]+:`+promptHost+`(?:\(`+promptMode+`\))?[#>]`, ""),
	promptRE(`\*?[A-D]:`+promptUser+`@`+promptHost+`[#>]`, ""),
	promptRE(`\*?[A-D]:`+promptHost+`(?:>[A-Za-z0-9_.-]+)*[#$>]`, ""),
	promptRE(promptHost+`::(?:\*|[A-Za-z][A-Za-z0-9_-]*)?>`, ""),
	promptRE(`SP `+promptHost+`>`, ""),
	promptRE(`\(`+promptHost+`\)(?: \[[A-Za-z0-9_./-]+\])?(?: \(`+promptMode+`\))? ?[#>]`, "aruba"),
	promptRE(promptHost+`(?: \([A-Za-z0-9_.-]{1,64}\))? [#>]`, "counter"),
	promptRE(`config\(`+promptHost+`\)#`, ""),
	promptRE(promptUser+`@`+promptHost+`(?:\((?:Active|Standby|/Common|cfg-sync [A-Za-z0-9_-]+)\)){1,4}\(tmos(?:\.[A-Za-z0-9_-]+)*\)#`, ""),
	promptRE(`\*? ?Slot-[0-9]+ (?:VPEX )?`+promptHost+`\.[0-9]+ #`, ""),
	promptRE(`<`+promptHost+`>`, ""),
	promptRE(`\[[~*]?([A-Za-z0-9][A-Za-z0-9_./-]{0,199})\]`, "subview"),
	promptRE(`([A-Za-z0-9][A-Za-z0-9_./-]{0,199})(?:\(`+promptMode+`\))?[#>]`, "slash"),
	promptRE(promptHost+`(?:\(`+promptMode+`\))?[#>]`, ""),
}

var (
	safeDisplayHost    = regexp.MustCompile("^" + promptHost + "$")
	numericDisplayHost = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)+$`)
	genericDisplayHost = regexp.MustCompile(`(?i)^(?:password|username|login|error|warning|failed|success|yes|no|loader(?:-[a-z])?|auditor|console|(?:bash|zsh|sh|fish)(?:-[0-9.]+)?|ps|edit)$`)
	arubaMode          = regexp.MustCompile(`(?i)^(?:config|conf)(?:-|$)`)
	exosModel          = regexp.MustCompile(`^X[0-9]{3,}[A-Za-z0-9_-]*$`)
	exosCounter        = regexp.MustCompile(`^(.+)\.[0-9]+$`)
	comPort            = regexp.MustCompile(`(?i)^COM[0-9]+$`)
)

func validDisplayHost(name string) string {
	if safeDisplayHost.MatchString(name) && !numericDisplayHost.MatchString(name) && !genericDisplayHost.MatchString(name) {
		return name
	}
	return ""
}

func parseDisplayPrompt(line, previous string) string {
	if len(line) > 512 || strings.IndexFunc(line, unicode.IsControl) >= 0 {
		return ""
	}
	previous = validDisplayHost(previous)
	for _, p := range displayPatterns {
		m := p.rx.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		name := m[1]
		switch p.variant {
		case "aruba":
			if arubaMode.MatchString(name) {
				return ""
			}
		case "counter":
			if parts := exosCounter.FindStringSubmatch(name); parts != nil && (parts[1] == previous || exosModel.MatchString(parts[1])) {
				name = parts[1]
			}
		case "subview":
			if previous != "" && (name == previous || strings.HasPrefix(name, previous+"-")) {
				return previous
			}
			return ""
		case "slash":
			if !strings.Contains(name, "/") {
				continue
			}
			for _, part := range strings.Split(name, "/") {
				if previous != "" && part == previous {
					return previous
				}
			}
			return ""
		}
		return validDisplayHost(name)
	}
	return ""
}

type promptDisplayEntry struct {
	Type       string  `json:"type"`
	Host       string  `json:"host,omitempty"`
	Port       int     `json:"port,omitempty"`
	Username   *string `json:"username,omitempty"`
	SerialPort string  `json:"serialPort,omitempty"`
	Name       string  `json:"name"`
}

type promptDisplayKey struct {
	kind, endpoint, user string
	port                 int
}

func (p promptDisplayEntry) key() (promptDisplayKey, bool) {
	switch p.Type {
	case "serial":
		port := strings.TrimSpace(p.SerialPort)
		if port == "" || len(port) > 256 || strings.IndexFunc(port, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
			return promptDisplayKey{}, false
		}
		if comPort.MatchString(port) {
			port = strings.ToUpper(port)
		}
		return promptDisplayKey{kind: p.Type, endpoint: port}, true
	case "ssh", "telnet":
		if p.Host == "" || len(p.Host) > 512 || p.Port < 1 || p.Port > 65535 || p.Username == nil || len(*p.Username) > 256 ||
			strings.IndexFunc(p.Host, func(r rune) bool { return r <= 32 || unicode.IsControl(r) }) >= 0 ||
			strings.IndexFunc(*p.Username, unicode.IsControl) >= 0 {
			return promptDisplayKey{}, false
		}
		return promptDisplayKey{kind: p.Type, endpoint: p.Host, port: p.Port, user: *p.Username}, true
	}
	return promptDisplayKey{}, false
}

func promptDisplay(info SessionInfo, name string) promptDisplayEntry {
	port := info.Port
	if port == 0 {
		port = 22
		if info.Type == "telnet" {
			port = 23
		}
	}
	if info.Type == "serial" {
		return promptDisplayEntry{Type: info.Type, SerialPort: info.SerialPort, Name: name}
	}
	return promptDisplayEntry{Type: info.Type, Host: info.Host, Port: port, Username: &info.Username, Name: name}
}

func normalizedPromptDisplays(in []promptDisplayEntry) []promptDisplayEntry {
	out := make([]promptDisplayEntry, 0, min(200, len(in)))
	seen := make(map[promptDisplayKey]bool)
	for _, entry := range in {
		if len(out) == 200 {
			break
		}
		k, ok := entry.key()
		if !ok || seen[k] || validDisplayHost(entry.Name) == "" {
			continue
		}
		if entry.Type == "serial" {
			entry = promptDisplayEntry{Type: entry.Type, SerialPort: k.endpoint, Name: entry.Name}
		} else {
			entry.SerialPort = ""
		}
		seen[k] = true
		out = append(out, entry)
	}
	return out
}

func (w *Workspace) rememberedDisplay(info SessionInfo) string {
	key, ok := promptDisplay(info, "").key()
	if !ok {
		return ""
	}
	var cache []promptDisplayEntry
	w.store().Get("terminalPromptNames", &cache)
	for _, p := range normalizedPromptDisplays(cache) {
		if k, _ := p.key(); k == key {
			return p.Name
		}
	}
	return ""
}

func (w *Workspace) observeDisplayPrompt(s *session) {
	if s.cancelDisplayProbe != nil {
		s.cancelDisplayProbe()
		s.cancelDisplayProbe = nil
	}
	if w.x == nil || w.x.Host == nil || s.info.State != "connected" {
		return
	}
	if _, ok := promptDisplay(s.info, "").key(); !ok {
		return
	}
	revision, changed := s.outRev, s.view.Emu.Changed
	s.cancelDisplayProbe = w.x.Host.After(250*time.Millisecond, func() {
		s.cancelDisplayProbe = nil
		e := s.view.Emu
		if w.sessions[s.info.ID] != s || s.outRev != revision || e.Changed != changed || s.info.State != "connected" ||
			s.busy || s.restoring || s.awaiting || s.input.sending || s.input.Queued() != 0 || e.AltScreen() || e.BracketedPaste {
			return
		}
		line := emuLine(e, cursorAbs(e))
		if line == nil || line.Wrapped {
			return
		}
		col, _ := e.Cursor()
		if strings.TrimSpace(line.Text(col, len(line.Cells))) != "" {
			return
		}
		// Never persist characters hidden by the remote application's attributes.
		for _, cell := range line.Cells {
			if cell.Ch != 0 && cell.Attr.Flags&term.AttrInvisible != 0 {
				return
			}
		}
		name := parseDisplayPrompt(line.String(), s.promptDisplayName)
		if name == "" || name == s.promptDisplayName {
			return
		}
		s.promptDisplayName = name
		s.outRev++ // Include a newly learned name in the next detached checkpoint.
		w.saveDisplayName(s)
		w.sync()
	})
}

// The home window owns the settings write. A detached window carries the name
// in the existing terminal snapshot until home successfully accepts ownership.
func (w *Workspace) saveDisplayName(s *session) {
	name := validDisplayHost(s.promptDisplayName)
	if w.detached() || name == "" || w.rememberedDisplay(s.info) == name {
		return
	}
	var cache []promptDisplayEntry
	w.store().Get("terminalPromptNames", &cache)
	entry := promptDisplay(s.info, name)
	if _, ok := entry.key(); !ok {
		return
	}
	cache = normalizedPromptDisplays(append([]promptDisplayEntry{entry}, cache...))
	if err := w.store().Set("terminalPromptNames", cache); err != nil {
		w.shell.Toast("The device name could not be saved.", "error")
	}
}

// Decode only the display fields, and only when Saved or Recent actually changes.
// Tab layout may request these labels several times during a single paint.
type displayProfile struct {
	ID string
	Name string
	NameExplicit *bool
	NameRevision uint64
	NamePending bool `json:"_namePending"`
	NameNew bool `json:"_nameNew"`
	LabelSource string
	Type, Host, Username, SerialPort string
	Port int
}

func (p displayProfile) info() SessionInfo {
	return SessionInfo{Type: p.Type, Host: p.Host, Port: p.Port, Username: p.Username, SerialPort: p.SerialPort}
}

type displayProfileList struct {
	raw json.RawMessage
	items []displayProfile
}

func (l *displayProfileList) read(raw json.RawMessage) []displayProfile {
	if !bytes.Equal(raw, l.raw) {
		l.raw = raw
		l.items = nil
		_ = json.Unmarshal(raw, &l.items)
	}
	return l.items
}

func manualDisplayName(value string, explicit *bool, source string, info SessionInfo) string {
	name := strings.TrimSpace(value)
	if name == "" || utf8.RuneCountInString(name) > 100 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return ""
	}
	if (explicit != nil && *explicit) || source == "manual" {
		return name
	}
	if explicit != nil || source == "default" {
		return ""
	}
	endpoint := info.Host
	if info.Type == "serial" {
		endpoint = info.SerialPort
	}
	address := endpoint
	if strings.Contains(address, ":") {
		address = "[" + address + "]"
	}
	port := strconv.Itoa(promptDisplay(info, "").Port)
	for _, fallback := range []string{endpoint, address, address + ":" + port, endpoint + ":" + port, info.Type + " " + address + ":" + port, "Serial " + endpoint, ProtocolLabel(info.Type), "Terminal"} {
		if strings.EqualFold(name, fallback) {
			return ""
		}
	}
	return name
}

// An acknowledged rename can arrive on the session feed before the shared
// settings refresh. Match Classic's revision rule without rewriting settings.
func (p displayProfile) manualFor(info SessionInfo) string {
	if !p.NameNew && !p.NamePending && info.NameRevision > p.NameRevision {
		return manualDisplayName(info.ManualName, &info.NameExplicit, info.LabelSource, info)
	}
	return manualDisplayName(p.Name, p.NameExplicit, p.LabelSource, p.info())
}

func (w *Workspace) sessionLabels(s *session) (string, string) {
	info := s.info
	key, ok := promptDisplay(info, "").key()
	if !ok {
		return tabLabels(info)
	}
	profiles := w.displayProfiles.read(w.store().Raw("terminalProfiles"))
	var profile *displayProfile
	for i := range profiles {
		p := &profiles[i]
		if info.ProfileID != "" {
			if p.ID == info.ProfileID {
				profile = p
				break
			}
		} else if k, valid := promptDisplay(p.info(), "").key(); valid && k == key {
			if profile != nil {
				profile = nil // Multiple profiles share this connection.
				break
			}
			profile = p
		}
	}
	name := ""
	if profile != nil {
		name = profile.manualFor(info)
	} else if info.ProfileID == "" || w.detached() || info.LabelSource == "manual" {
		label := info.ManualName
		if label == "" {
			label = info.Label
		}
		var explicit *bool
		if info.NameExplicit || info.LabelSource != "" {
			explicit = &info.NameExplicit
		}
		name = manualDisplayName(label, explicit, info.LabelSource, info)
	}
	if name == "" && profile == nil && info.ProfileID == "" {
		for _, p := range w.displayRecent.read(w.store().Raw("terminalRecent")) {
			if k, valid := promptDisplay(p.info(), "").key(); valid && k == key {
				name = p.manualFor(info)
				break
			}
		}
	}
	address := info.Host
	if info.Type == "serial" {
		address = info.SerialPort
	}
	if name == "" {
		name = s.promptDisplayName
	}
	if name == "" || name == address {
		return address, ""
	}
	return name, address
}
