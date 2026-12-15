package resultexport

import (
	"strings"
	"testing"
)

func TestTextTableAlignsSelectedIPAndMACColumns(t *testing.T) {
	report := Report{Title: "Not an extra column", Scope: "Filtered results", Tables: []Table{{
		ID: "private-table-id", Title: "Devices",
		Columns: []Column{{ID: "ip", Label: "IP address"}, {ID: "mac", Label: "MAC address"}},
		Rows: []Row{
			{ID: "private-row-id", Values: []string{"192.0.2.1", "02:00:00:00:00:01"}},
			{Values: []string{"192.0.2.100", "Not available"}},
			{Values: []string{"192.0.2.100", "Not available"}},
			{Values: []string{"192.0.2.22", ""}},
		},
	}}}
	want := "IP address   MAC address\r\n" +
		"-----------  -----------------\r\n" +
		"192.0.2.1    02:00:00:00:00:01\r\n" +
		"192.0.2.100  Not available\r\n" +
		"192.0.2.100  Not available\r\n" +
		"192.0.2.22\r\n"
	for _, format := range []string{"txt", "copy"} {
		data, err := Encode(report, format)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != want {
			t.Fatalf("%s table:\n%q\nwant:\n%q", format, data, want)
		}
	}
}

func TestTextTableKeepsMultilineCellsInTheirColumns(t *testing.T) {
	report := Report{Tables: []Table{{
		Columns: []Column{{Label: "ID"}, {Label: "Detail"}, {Label: "State"}},
		Rows: []Row{
			{Values: []string{"a", "first\r\nsecond\rthird\n", "ok"}},
			{Values: []string{"b", "x\ty", ""}},
			{Values: []string{"", "  kept  ", "end"}},
			{Values: []string{"", "", ""}},
		},
	}}}
	want := "ID  Detail    State\r\n" +
		"--  --------  -----\r\n" +
		"a   first     ok\r\n" +
		"    second\r\n" +
		"    third\r\n" +
		"\r\n" +
		"b   x   y\r\n" +
		"      kept    end\r\n" +
		"\r\n"
	data, err := Encode(report, "txt")
	if err != nil || string(data) != want {
		t.Fatalf("multiline cells moved or lost content:\n%q\nwant:\n%q\n%v", data, want, err)
	}
}

func TestTextTableMeasuresDisplayedUnicodeClusters(t *testing.T) {
	report := Report{Tables: []Table{{Columns: []Column{{Label: "Name"}, {Label: "Result"}}}}}
	for _, name := range []string{"Å", "A\u030a", "東京", "界A", "𠮷", "👩‍💻", "🇺🇸", "👍🏽"} {
		report.Tables[0].Rows = append(report.Tables[0].Rows, Row{Values: []string{name, "ok"}})
	}
	want := "Name  Result\r\n" +
		"----  ------\r\n" +
		"Å     ok\r\n" +
		"A\u030a     ok\r\n" +
		"東京  ok\r\n" +
		"界A   ok\r\n" +
		"𠮷    ok\r\n" +
		"👩‍💻    ok\r\n" +
		"🇺🇸    ok\r\n" +
		"👍🏽    ok\r\n"
	data, err := Encode(report, "txt")
	if err != nil || string(data) != want {
		t.Fatalf("Unicode values lost alignment or content:\n%q\nwant:\n%q\n%v", data, want, err)
	}
}

func TestTextTableSeparatesSchemasAndMultilineHeaders(t *testing.T) {
	report := Report{Tables: []Table{
		{Title: "Devices", Columns: []Column{{Label: "IP\naddress"}, {Label: "MAC"}}, Rows: []Row{{Values: []string{"host", ""}}}},
		{Title: "Empty details", Columns: []Column{{Label: "Field"}, {Label: "Value"}}},
	}}
	want := "Devices\r\n" +
		"IP       MAC\r\n" +
		"address\r\n" +
		"-------  ---\r\n" +
		"host\r\n" +
		"\r\n" +
		"Empty details\r\n" +
		"Field  Value\r\n" +
		"-----  -----\r\n"
	data, err := Encode(report, "txt")
	if err != nil || string(data) != want {
		t.Fatalf("schema blocks changed:\n%q\nwant:\n%q\n%v", data, want, err)
	}
}

func TestTextRowPreservesTextAndShowsControls(t *testing.T) {
	values := []string{"=ordinary\nsecond", "a\tb", "\x1b[31m", "last  "}
	want := "=ordinary  a   b  \\x1b[31m  last  \r\nsecond\r\n"
	if got := string(EncodeRow(values)); got != want {
		t.Fatalf("header-free row:\n%q\nwant:\n%q", got, want)
	}
	if got := EncodeRow(nil); len(got) != 0 {
		t.Fatalf("empty row invented values: %q", got)
	}
	if got := string(EncodeRow([]string{""})); got != "\r\n" {
		t.Fatalf("empty value was dropped: %q", got)
	}
}

func TestTextRowKeepsUnicodeSeparatorsAndDirectionControlsInTheirCells(t *testing.T) {
	values := []string{"one\u0085two\u2028three\u2029four", "\u202eabc\u2066", "end"}
	want := "one    \\u202eabc\\u2066  end\r\ntwo\r\nthree\r\nfour\r\n"
	if got := string(EncodeRow(values)); got != want {
		t.Fatalf("Unicode separators or direction controls moved columns:\n%q\nwant:\n%q", got, want)
	}
}

func TestTextTableMeasuresAllRowsWithoutTruncation(t *testing.T) {
	report := Report{Tables: []Table{{Columns: []Column{{Label: "Name"}, {Label: "Value"}}}}}
	for range 1100 {
		report.Tables[0].Rows = append(report.Tables[0].Rows, Row{Values: []string{"short", "kept"}})
	}
	long := strings.Repeat("L", 512)
	report.Tables[0].Rows = append(report.Tables[0].Rows, Row{Values: []string{long, "last"}})
	data, err := Encode(report, "txt")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\r\n"), "\r\n")
	if len(lines) != 1103 || lines[2] != "short"+strings.Repeat(" ", 509)+"kept" || lines[1102] != long+"  last" {
		t.Fatalf("text was paged, truncated or sized from early rows: %d lines", len(lines))
	}
}
