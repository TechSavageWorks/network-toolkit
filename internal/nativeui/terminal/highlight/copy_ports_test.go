package highlight

import (
	"fmt"
	"testing"
)

func TestCopyPortsRetainsHeaderFor48Rows(t *testing.T) {
	lines := []string{"LocalPort | ChassisId", "----------+---------------"}
	for i := 1; i <= 48; i++ {
		lines = append(lines, fmt.Sprintf("%-12s001122-aabbcc", fmt.Sprintf("A%d", i)))
	}
	last := len(lines) - 1
	hits := CopyPorts(lines[last], func(offset int) string {
		if offset > last {
			return ""
		}
		return lines[last-offset]
	})
	if len(hits) != 1 || lines[last][hits[0].Start:hits[0].End] != "A48" {
		t.Fatalf("expected A48 under LocalPort, got %+v", hits)
	}
}
