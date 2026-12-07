package highlight

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Keep these bounded, role-specific copy targets in sync with copyIdentity in
// terminal-highlight.js. They do not add syntax colors or recognize plain prose.
var (
	namedCopyField = regexp.MustCompile(`(?i)^[ \t]*(system[ \t]+name|sysname|vlan[ \t]+name|host[ \t]*name)[ \t]*[:=][ \t]*`)
	lldpCopyHeader = regexp.MustCompile(`(?i)^[ \t]*(?:local[ \t]*port|local[ \t]+intf).*\b(?:chassis[ \t]*id|device[ \t]*id)\b.*\b(?:sys[ \t]*name|system[ \t]+name)[ \t]*$`)
	lldpCopyName   = regexp.MustCompile(`(?i)\b(?:sys[ \t]*name|system[ \t]+name)[ \t]*$`)
	lldpCopyRow    = regexp.MustCompile(`^[ \t]*\S+[ \t]+([a-fA-F0-9.:-]+)[ \t]+`)
	vlanCopyHeader = regexp.MustCompile(`(?i)^[ \t]*vlan(?:[ \t]+id)?[ \t]+(name)(?:[ \t]+(status|state|type|ports)\b|[ \t]*$)`)
	vlanCopyRow    = regexp.MustCompile(`^[ \t]*[0-9]{1,4}[ \t]+`)
	shortCopyMAC   = regexp.MustCompile(`(?i)^[0-9a-f]{6}-[0-9a-f]{6}$`)
	copySeparator  = regexp.MustCompile(`^[ \t+|=-]+$`)
)

// CopyIdentity recognizes explicit fields, prompt names, and named table
// columns. previous supplies at most 24 preceding rendered rows.
func CopyIdentity(text string, previous func(int) string) *Hit {
	if len(text) == 0 || len(text) > 512 {
		return nil
	}
	if m := namedCopyField.FindStringSubmatchIndex(text); m != nil {
		label := strings.ToLower(text[m[2]:m[3]])
		kind := "hostname"
		switch strings.Fields(label)[0] {
		case "system", "sysname":
			kind = "system-name"
		case "vlan":
			kind = "vlan-name"
		}
		return copyIdentityRange(text, m[1], len(text), kind)
	}
	runes := []rune(text)
	if name := promptName(runes, syntaxContext(runes).prompt); name != nil {
		return &Hit{name.start, name.end, "hostname"}
	}
	if previous == nil {
		return nil
	}
	hw, vlan := lldpCopyRow.FindStringSubmatchIndex(text), vlanCopyRow.MatchString(text)
	if hw == nil && !vlan {
		return nil
	}
	for offset := 1; offset <= 24; offset++ {
		row := previous(offset)
		if strings.TrimSpace(row) == "" || len(row) > 512 {
			break
		}
		// Visible CLI table headers are ASCII; slice columns only on boundaries.
		if hw != nil && lldpCopyHeader.MatchString(row) {
			m := lldpCopyName.FindStringIndex(row)
			if m[0] >= hw[1] {
				return copyIdentityRange(text, m[0], len(text), "system-name")
			}
			return nil
		}
		if vlan {
			if m := vlanCopyHeader.FindStringSubmatchIndex(row); m != nil {
				end := len(text)
				if m[4] >= 0 {
					end = min(end, m[4])
				}
				return copyIdentityRange(text, m[2], end, "vlan-name")
			}
		}
		if !copySeparator.MatchString(row) && !vlanCopyRow.MatchString(row) && lldpCopyRow.FindStringSubmatchIndex(row) == nil {
			break
		}
	}
	return nil
}

func copyIdentityRange(text string, start, end int, kind string) *Hit {
	if start < 0 || start >= end || end > len(text) || !utf8.RuneStart(text[start]) ||
		(end < len(text) && !utf8.RuneStart(text[end])) || !isASCII(text[:start]) {
		return nil
	}
	value := strings.TrimSpace(text[start:end])
	if value == "" || value == "-" || value == "--" || len(value) > 128 {
		return nil
	}
	start += strings.Index(text[start:end], value)
	return &Hit{utf8.RuneCountInString(text[:start]), utf8.RuneCountInString(text[:start+len(value)]), kind}
}

func isASCII(s string) bool {
	return len(s) == utf8.RuneCountInString(s)
}
