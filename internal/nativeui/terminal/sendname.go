package terminal

// Names for documents that Send to Text Editor creates (owner request after
// v1.21.130: "send text from terminal to editor should name new files based
// on the terminal they came from and the content if detectable"). The same
// rules live in web/assets/terminal-send-editor.js (sendLabel, commandOf,
// documentName); scripts/fixtures/terminal-send-names.json holds the vectors
// both are checked against.
//
// The sender puts the command in the label ("Output of “show run” from
// core-sw1"), which already travels with the text on every path (a window's
// own editor, window send, peer send), so the receiver names the document
// from the label and the text alone and no request format changes.

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	sendCommandRunes  = 80
	sendNamePartRunes = 60
)

var (
	// promptCommand reads the command from an echoed command line: a prompt
	// (PowerShell "PS <path>>", a bracketed "[user@host dir]" with or without
	// # > $ or % after it, or one word such as core-sw1(config), user@host:~
	// or C:\ ending in # > $ or %). Only the echo line of Last command output
	// is read, so output lines are never taken for a prompt.
	promptCommand = regexp.MustCompile(`^(?:PS [^>\n]{1,200}>|\[[^\]\n]{1,100}\][#>$%]?|[^\t\n\v\f\r #>$%\]]{1,100}[#>$%])[\t\v\f ]*([^\t\v\f ].*?)[\t\v\f ]*$`)
	labelCommand  = regexp.MustCompile(`^Output of “(.+?)” from (.+)$`)
	labelSource   = regexp.MustCompile(`^(?:Last command output|Last batch output|Selected terminal text) from (.+)$`)
	configMarker  = regexp.MustCompile(`(?mi)^(?:hostname[\t ]+[^\t\n\v\f\r ]|(?:current|running|startup) configuration|building configuration|#[\t ]*config-version=)`)
	xmlStart      = regexp.MustCompile(`^<(?:\?xml|[A-Za-z])`)
	nameInvalid   = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f\x7f]+`)
	nameSpaces    = regexp.MustCompile(`[\t\n\v\f\r ]+`)
)

// commandOf is the command typed on an echoed command line ("" when the
// first line is not a prompt followed by a command).
func commandOf(text string) string {
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		m := promptCommand.FindStringSubmatch(line)
		if m == nil {
			return ""
		}
		return clipRunes(m[1], sendCommandRunes)
	}
	return ""
}

// sendLabel is the label of text sent from a terminal: source ("Last command
// output", "Last batch output" or "Selected terminal text") from terminal,
// or "Output of “command” from terminal" when the command is known.
func sendLabel(source, command, terminal string) string {
	terminal = clipRunes(strings.TrimSpace(nameSpaces.ReplaceAllString(terminal, " ")), sendNamePartRunes)
	if terminal == "" {
		terminal = "Terminal"
	}
	command = strings.TrimSpace(nameSpaces.ReplaceAllString(command, " "))
	if command != "" && !strings.ContainsAny(command, "“”") {
		return "Output of “" + clipRunes(command, sendCommandRunes) + "” from " + terminal
	}
	return source + " from " + terminal
}

// DocumentName is the file name of a new document for text sent from a
// terminal with label: "<terminal> <command or content>.<ext>".
func DocumentName(label, text string) string {
	terminal, topic := "", ""
	if m := labelCommand.FindStringSubmatch(label); m != nil {
		topic, terminal = m[1], m[2]
	} else if m := labelSource.FindStringSubmatch(label); m != nil {
		terminal = m[1]
	}
	trimmed := strings.TrimSpace(text)
	ext := "txt"
	switch {
	case (strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") || strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]")) && json.Valid([]byte(trimmed)):
		ext = "json"
	case xmlStart.MatchString(trimmed) && strings.HasSuffix(trimmed, ">"):
		ext = "xml"
	}
	if topic == "" && ext == "txt" && configMarker.MatchString(strings.ReplaceAll(text, "\r", "\n")) {
		topic = "config"
	}
	terminal, topic = namePart(terminal), namePart(topic)
	if terminal == "" {
		terminal = "Terminal"
	}
	if topic == "" {
		topic = "output"
	}
	return terminal + " " + topic + "." + ext
}

// namePart makes s safe in a Windows file name: no reserved characters, one
// space between words, no trailing dot, at most sendNamePartRunes.
func namePart(s string) string {
	s = nameSpaces.ReplaceAllString(nameInvalid.ReplaceAllString(s, " "), " ")
	s = strings.TrimSpace(clipRunes(strings.TrimSpace(s), sendNamePartRunes))
	return strings.TrimRight(s, ". ")
}

func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
