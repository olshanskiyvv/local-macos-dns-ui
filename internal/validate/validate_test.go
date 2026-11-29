package validate

import (
	"strings"
	"testing"
)

func TestReservedTLD(t *testing.T) {
	for _, bad := range []string{"local", "localhost", "localdomain"} {
		if !ReservedTLD(bad) {
			t.Errorf("%q should be reserved", bad)
		}
	}
	if ReservedTLD("internal") {
		t.Error("internal must be allowed")
	}
}

func TestCheckZoneBlocksReserved(t *testing.T) {
	issues := CheckZone("local")
	if len(issues) == 0 || issues[0].Severity != SeverityBlock {
		t.Fatalf("issues=%v", issues)
	}
	if !strings.Contains(issues[0].Message, "zone") {
		t.Fatalf("message=%q", issues[0].Message)
	}
}
