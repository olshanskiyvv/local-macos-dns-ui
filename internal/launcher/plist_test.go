package launcher

import (
	"strings"
	"testing"
)

func TestPlistHasLabelAndProgram(t *testing.T) {
	p := string(Plist("/usr/local/bin/localdns", 8080))
	if !strings.Contains(p, "com.olshanskiyvv.localdns") {
		t.Fatalf("label missing: %s", p)
	}
	if !strings.Contains(p, "/usr/local/bin/localdns") {
		t.Fatalf("program missing: %s", p)
	}
}
