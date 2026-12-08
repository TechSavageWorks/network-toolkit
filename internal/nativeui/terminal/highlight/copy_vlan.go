package highlight

import (
	"regexp"
	"strconv"
	"strings"
)

// CopyVLAN mirrors Classic's copyVLAN. Only recognized fields/columns and
// a bare VLAN-number configuration line confer a VLAN meaning.
var (
	vlanValueField  = regexp.MustCompile(`(?i)^[ \t]*(vlan[ _-]*id|vid|vlan)[ \t]*[:=][ \t]*`)
	vlanValueConfig = regexp.MustCompile(`(?i)^[ \t]*vlan(?:[ _-]*id)?[ \t]+([0-9]{1,4})[ \t]*$`)
	vlanValueColumn = regexp.MustCompile(`(?i)\b(?:vlan(?:[ _-]*id)?|vid)\b`)
	vlanOtherColumn = regexp.MustCompile(`(?i)\b(?:name|id|vid|index|status|state|type|tagged|untagged|ports?|interface|ip[ \t]+address|std|local|proxy[ \t]+arp|mtu|mode)\b`)
	vlanValueDigits = regexp.MustCompile(`^[0-9]{1,4}$`)
	vlanValueName   = regexp.MustCompile(`^[\pL0-9_][\pL0-9 ._/-]{0,63}$`)
)

func vlanValueHit(text string, start, end int, idOnly bool) *Hit {
	if start < 0 || start >= end || end > len(text) {
		return nil
	}
	value := strings.TrimSpace(text[start:end])
	if vlanValueDigits.MatchString(value) {
		n, _ := strconv.Atoi(value)
		if n >= 1 && n <= 4094 {
			return copyIdentityRange(text, start, end, "vlan-id")
		}
		return nil
	}
	if !idOnly && vlanValueName.MatchString(value) && !portNumeric.MatchString(value) && !strings.EqualFold(value, "N/A") {
		return copyIdentityRange(text, start, end, "vlan-name")
	}
	return nil
}

func CopyVLAN(text string, previous func(int) string) []Hit {
	if len(text) == 0 || len(text) > 512 {
		return nil
	}
	var hits []Hit
	push := func(hit *Hit) {
		if hit != nil {
			hits = append(hits, *hit)
		}
	}
	if f := vlanValueField.FindStringSubmatchIndex(text); f != nil {
		push(vlanValueHit(text, f[1], len(text), !strings.EqualFold(text[f[2]:f[3]], "vlan")))
		return hits
	}
	if f := vlanValueConfig.FindStringSubmatchIndex(text); f != nil {
		push(vlanValueHit(text, f[2], f[3], true))
		return hits
	}
	if previous == nil || strings.ContainsAny(text, "#>=[]:") {
		return nil
	}
	sep := false
	for offset := 1; offset <= 96; offset++ {
		row := previous(offset)
		if len(row) > 512 || !isASCII(row) || strings.TrimSpace(row) == "" {
			break
		}
		if cols := vlanValueColumn.FindAllStringIndex(row, 8); len(cols) > 0 && (sep || len(cols) > 1 || vlanOtherColumn.MatchString(row[cols[0][1]:])) {
			for i, col := range cols {
				if col[0] >= len(text) {
					continue
				}
				end := len(text)
				if next := vlanOtherColumn.FindStringIndex(row[col[1]:]); next != nil {
					end = min(end, col[1]+next[0])
				}
				if i+1 < len(cols) {
					end = min(end, cols[i+1][0])
				}
				if bar := strings.Index(text[col[0]:], "|"); bar >= 0 {
					end = min(end, col[0]+bar)
				}
				idOnly := !strings.EqualFold(row[col[0]:col[1]], "vlan")
				push(vlanValueHit(text, col[0], end, idOnly))
			}
			break
		}
		if !sep && copySeparator.MatchString(row) && strings.ContainsAny(row, "-=") {
			sep = true
			continue
		}
		if sep || strings.ContainsAny(row, "#>=[]:") {
			break
		}
	}
	return hits
}
