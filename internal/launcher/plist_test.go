package launcher

import (
	"strings"
	"testing"
)

func TestPlistHasLabelAndProgram(t *testing.T) {
	p := string(Plist("/usr/local/bin/localdns", 8080))
	if !strings.Contains(p, "ru.olshanskiyvv.localdns") {
		t.Fatalf("label missing: %s", p)
	}
	if !strings.Contains(p, "/usr/local/bin/localdns") {
		t.Fatalf("program missing: %s", p)
	}
}

func TestProxyPlistHasLabelAndProxyArg(t *testing.T) {
	p := string(ProxyPlist("/usr/local/bin/localdns", "/tmp/config.json", true))
	if !strings.Contains(p, "ru.olshanskiyvv.localdns.proxy") || !strings.Contains(p, "<string>proxy</string>") || !strings.Contains(p, "<string>--port</string>") || !strings.Contains(p, "<string>--tls</string>") {
		t.Fatalf("%s", p)
	}
}
