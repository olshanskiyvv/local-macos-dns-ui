// Package validate holds conflict checks for zones, records and tool settings.
package validate

import (
	"fmt"
	"strings"

	"github.com/olshanskiyvv/local-macos-dns-ui/internal/config"
)

type Severity int

const (
	SeverityBlock Severity = iota
	SeverityWarn
)

type Issue struct {
	Field    string   `json:"field"`
	Message  string   `json:"message"`
	Severity Severity `json:"severity"`
}

var reservedTLDs = map[string]bool{
	"local": true, "localhost": true, "localdomain": true, "invalid": true, "example": true,
}

var realGTLDs = map[string]bool{
	"dev": true, "app": true, "com": true, "org": true, "net": true, "io": true,
}

func norm(tld string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(tld), "."))
}

// ReservedTLD reports whether the TLD is system/special-use and must not be registered.
func ReservedTLD(tld string) bool {
	return reservedTLDs[norm(tld)]
}

// CheckZone validates one zone TLD, naming the setting to change on block.
func CheckZone(tld string) []Issue {
	t := norm(tld)
	if ReservedTLD(t) {
		return []Issue{{Field: "zone", Message: fmt.Sprintf("zone %q is a reserved/system domain; change the zone setting", tld), Severity: SeverityBlock}}
	}
	if realGTLDs[t] {
		return []Issue{{Field: "zone", Message: fmt.Sprintf("zone %q is a real public gTLD; choose a private zone such as .internal", tld), Severity: SeverityWarn}}
	}
	return nil
}

// CheckConfig runs zone checks for every configured zone.
func CheckConfig(cfg config.Config) []Issue {
	var out []Issue
	for _, z := range cfg.Zones {
		out = append(out, CheckZone(z.TLD)...)
	}
	return out
}
