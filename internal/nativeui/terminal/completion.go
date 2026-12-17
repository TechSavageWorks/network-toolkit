package terminal

import (
	"regexp"
	"slices"
	"strings"
)

// Local, static syntax only. Never request, send, or execute anything on the transport.
var networkSyntax = []string{
	"show version", "show interfaces", "show vlan", "show ip route", "show ip interface brief",
	"show running-config", "show startup-config", "show lldp neighbors", "show lldp neighbors detail",
	"show clock", "show arp", "show mac address-table",
}
var cmdSyntax = []string{
	"dir", "cd", "echo", "help", "ipconfig", "ipconfig /all", "netstat", "netstat -ano", "nslookup", "ping", "tracert", "whoami", "hostname", "route print",
}
var psSyntax = []string{
	"Get-ChildItem", "Get-ChildItem -Path", "Get-ChildItem -LiteralPath", "Get-Content", "Get-Content -Path", "Get-Content -LiteralPath",
	"Get-Location", "Get-Command", "Get-Help", "Get-NetAdapter", "Get-NetIPAddress", "Get-NetRoute", "Get-NetTCPConnection", "Get-SmbConnection", "Get-SmbShare",
	"Resolve-DnsName", "Test-Connection", "Test-NetConnection", "Test-NetConnection -ComputerName", "Test-NetConnection -Port", "Select-Object",
}

var devicePrompt = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,62}[#>]$`)
var drivePrompt = regexp.MustCompile(`^[a-zA-Z]:\\[^><\r\n]*>$`)

func (m *macroUI) draftSyntax() []string {
	w := m.w
	s := w.current()
	if m.mode != "current" || s == nil || w.sessions[s.info.ID] != s || !w.shown(s) || !w.canMutate(s) {
		return nil
	}
	if s.busy || s.reconnectBusy || s.info.State != "connected" || s.info.Prompt != nil || s.prompt != nil {
		return nil
	}
	if s.view == nil || !s.view.InputEnabled || s.input == nil || s.input.Queued() != 0 || s.input.sending {
		return nil
	}
	emu := s.view.Emu
	if emu == nil || emu.AltScreen() {
		return nil
	}
	col, row := emu.Cursor()
	line := emu.ScreenLine(row)
	if line == nil || line.Length() > col {
		return nil
	}
	prompt := strings.TrimRight(line.Text(0, col), " ")
	switch s.info.Type {
	case "powershell":
		if strings.HasPrefix(prompt, "PS ") && drivePrompt.MatchString(prompt[3:]) {
			return psSyntax
		}
	case "cmd":
		if drivePrompt.MatchString(prompt) {
			return cmdSyntax
		}
	case "ssh", "telnet", "serial":
		name := strings.ToLower(strings.TrimRight(prompt, "#>"))
		if devicePrompt.MatchString(prompt) && !oneOf(name, "login", "username", "password", "passphrase", "otp", "pin", "enable", "verification") {
			return networkSyntax
		}
	}
	return nil
}

func commandChar(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '/'
}

// Match literal tokens only on this line. If the caret is inside a token,
// insert only characters that fit between its existing prefix and suffix.
func draftInsertion(line []rune, caret int, syntax []string) (string, []string) {
	left, right := caret, caret
	for left > 0 && commandChar(line[left-1]) {
		left--
	}
	for right < len(line) && commandChar(line[right]) {
		right++
	}
	if left == caret && (left == 0 || right != caret || len(strings.Fields(string(line[:left]))) == 0) {
		return "", nil
	}
	if left > 0 && line[left-1] != ' ' && line[left-1] != '\t' || right < len(line) && line[right] != ' ' && line[right] != '\t' {
		return "", nil
	}
	before := strings.Fields(string(line[:left]))
	prefix, tail := strings.ToLower(string(line[left:caret])), strings.ToLower(string(line[caret:right]))
	var matches []string
	for _, phrase := range syntax {
		words := strings.Fields(phrase)
		if len(words) <= len(before) {
			continue
		}
		if !slices.EqualFunc(before, words[:len(before)], strings.EqualFold) {
			continue
		}
		word := words[len(before)]
		lower := strings.ToLower(word)
		if len(word) >= len(prefix)+len(tail) && strings.HasPrefix(lower, prefix) && strings.HasSuffix(lower, tail) && !slices.Contains(matches, word) {
			matches = append(matches, word)
		}
	}
	slices.Sort(matches)
	if len(matches) == 1 {
		return matches[0][len(prefix) : len(matches[0])-len(tail)], matches
	}
	return "", matches
}

func (m *macroUI) completeDraft() string {
	// Prefer the terminal's own Tab completion; the local list is the
	// fallback when the terminal is not at an idle prompt.
	if s := m.w.current(); s != nil && (m.liveTab != nil || s.liveTabBlocked() || m.liveTabReady(s)) {
		m.startLiveTab(s)
		return ""
	}
	note := func(msg string) string {
		m.w.shell.Toast(msg, "")
		return ""
	}
	syntax := m.draftSyntax()
	if len(syntax) == 0 {
		if m.mode != "current" {
			return note("Tab completion works with Send to: Current terminal.")
		}
		return note("Tab completion needs a connected terminal waiting at its prompt.")
	}
	lo, hi := m.input.SelectionRange()
	if lo != hi {
		return note("Place the caret in one command word to complete it.")
	}
	if len(m.input.Value) > 65536 {
		return note("This draft is too large for local completion.")
	}
	text := []rune(m.input.Value)
	start, end := lo, lo
	for start > 0 && text[start-1] != '\n' {
		start--
	}
	for end < len(text) && text[end] != '\n' {
		end++
	}
	if end-start > 1024 {
		return note("This line is too long for local completion.")
	}
	insert, matches := draftInsertion(text[start:end], lo-start, syntax)
	switch len(matches) {
	case 0:
		return note("No local syntax match here. Shift+Tab leaves the command bar.")
	case 1:
		note("Local syntax: " + matches[0])
	default:
		return note("Local choices: " + strings.Join(matches, ", ") + ". Type more letters and press Tab.")
	}
	return insert
}
