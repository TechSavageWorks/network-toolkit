package highlight

import (
	"regexp"
	"strconv"
	"strings"
)

// Keep the copy-only port rules in sync with Classic's copyPorts. Require
// an explicit label or a recognizable nearby column, not a device profile.
const portLabel = `(?:(?:local|remote|source|destination|src|dst|dest|listen|tcp|udp)[ _-]*)?(?:port(?:[ _-]*id)?|intf|interface)`

var (
	portField             = regexp.MustCompile(`(?i)\b` + portLabel + `[ \t]*[:=][ \t]*([^\s|,;]+)`)
	portColumn            = regexp.MustCompile(`(?i)\b` + portLabel + `\b`)
	portColumnDescription = regexp.MustCompile(`(?i)^[ _-](?:description|descr|name|channel)\b`)
	portTableContext      = regexp.MustCompile(`(?i)\b(?:chassis[ _-]*id|device[ _-]*id|neighbor|switch|state|status|speed|duplex|vlan|link|protocol|proto|address)\b`)
	portAtom              = regexp.MustCompile(`[^ \t|,;]+`)
	portValue             = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,47}(?::[0-9]{1,3})?$`)
	portDigit             = regexp.MustCompile(`[0-9]`)
	portNumeric           = regexp.MustCompile(`^[0-9.]+$`)
)

func copyPortValue(value string) bool {
	if !portValue.MatchString(value) || !portDigit.MatchString(value) || strings.Contains(value, ":") && !strings.Contains(value, "/") {
		return false
	}
	if portNumeric.MatchString(value) {
		n, err := strconv.Atoi(value)
		return err == nil && n <= 65535
	}
	return true
}

// CopyPorts returns exact, visible-range candidates. The caller protects
// hidden cells and maps the result to the active terminal's display columns.
func CopyPorts(text string, previous func(int) string) []Hit {
	if len(text) == 0 || len(text) > 512 || !portDigit.MatchString(text) {
		return nil
	}
	var result []Hit
	for _, m := range portField.FindAllStringSubmatchIndex(text, 12) {
		if copyPortValue(text[m[2]:m[3]]) {
			if hit := copyIdentityRange(text, m[2], m[3], "port-value"); hit != nil {
				result = append(result, *hit)
			}
		}
	}
	if len(result) > 0 || previous == nil || !isASCII(text) || strings.ContainsAny(text, "#>=[]") {
		return result
	}
	var data []string
	valueAt := func(row string, field []int) (Hit, bool) {
		for _, a := range portAtom.FindAllStringIndex(row, -1) {
			if a[0] >= field[0] && a[0] < field[1] && copyPortValue(row[a[0]:a[1]]) {
				return Hit{a[0], a[1], "port-value"}, true
			}
		}
		return Hit{}, false
	}
	separator := false
	for offset := 1; offset <= 24; offset++ {
		row := previous(offset)
		if len(row) > 512 || !isASCII(row) || strings.TrimSpace(row) == "" {
			break
		}
		if !portDigit.MatchString(row) {
			columns := portColumn.FindAllStringIndex(row, 12)
			keep := columns[:0]
			for _, field := range columns {
				if !portColumnDescription.MatchString(row[field[1]:]) {
					keep = append(keep, field)
				}
			}
			columns = keep
			if len(columns) > 0 && (separator || len(columns) > 1 || portTableContext.MatchString(row)) {
				for _, line := range data {
					valid := false
					for _, field := range columns {
						if _, ok := valueAt(line, field); ok {
							valid = true
							break
						}
					}
					if !valid {
						return result
					}
				}
				for _, field := range columns {
					if hit, ok := valueAt(text, field); ok {
						result = append(result, hit)
					}
				}
				break
			}
			if !separator && copySeparator.MatchString(row) && strings.ContainsAny(row, "-=") {
				separator = true
				continue
			}
			break
		}
		if separator || strings.ContainsAny(row, "#>=[]") {
			break
		}
		data = append(data, row)
	}
	return result
}
