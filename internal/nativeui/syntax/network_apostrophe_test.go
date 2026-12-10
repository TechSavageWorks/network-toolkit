package syntax

import (
	"strings"
	"testing"
)

func TestArubaUnquotedApostrophe(t *testing.T) {
	for _, name := range []string{"Office VM's", "Operators'"} {
		text := "! Version AOS-CX 10.10\nvlan 100\n name " + name + "\nvlan 101\n name 'Guest room'\n"
		auto := Detect("switch.cfg", text)
		if auto != "network-aruba-cx" {
			t.Fatalf("detected %q", auto)
		}
		for _, lang := range []string{auto, "network-aruba-cx"} {
			spans, reason := NetworkPaint(text, lang)
			if reason != "" {
				t.Fatal(reason)
			}
			quoted := false
			for _, s := range spans {
				if s.Kind == "string" {
					if strings.Contains(text[s.From:s.To], "101") || s.From < strings.Index(text, "vlan 101") {
						t.Fatal("apostrophe opened a string", s)
					}
					if text[s.From:s.To] == "'Guest room'" {
						quoted = true
					}
				}
			}
			if !quoted {
				t.Fatal("quoted name lost highlighting")
			}
		}
	}
}
