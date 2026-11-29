package launcher

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func assertWellFormedXML(t *testing.T, s string) {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(s))
	for {
		_, err := dec.Token()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatalf("malformed plist XML: %v\n%s", err, s)
		}
	}
}

func TestPlistHasLabelAndProgram(t *testing.T) {
	p := string(Plist("/usr/local/bin/localdns", 8080))
	if !strings.Contains(p, "ru.olshanskiyvv.localdns") || !strings.Contains(p, "/usr/local/bin/localdns") {
		t.Fatalf("%s", p)
	}
	assertWellFormedXML(t, p)
}

func TestProxyPlistIsWellFormedAndKeepsConfigPath(t *testing.T) {
	const cfg = "/Users/x/Library/Application Support/localdns/config.json"
	p := string(ProxyPlist("/usr/local/bin/localdns", cfg, true))
	assertWellFormedXML(t, p)
	if !strings.Contains(p, "<string>"+cfg+"</string>") {
		t.Fatalf("config path not a clean string:\n%s", p)
	}
	if !strings.Contains(p, "<string>proxy</string>") || !strings.Contains(p, "<string>--port</string>") || !strings.Contains(p, "<string>--tls</string>") {
		t.Fatalf("missing program args:\n%s", p)
	}
	if strings.Contains(p, "80</string>/") {
		t.Fatalf("config path glued to port:\n%s", p)
	}
}

func TestProxyPlistOmitsTLSWhenDisabled(t *testing.T) {
	p := string(ProxyPlist("/usr/local/bin/localdns", "/tmp/config.json", false))
	assertWellFormedXML(t, p)
	if strings.Contains(p, "<string>--tls</string>") {
		t.Fatalf("--tls present when disabled:\n%s", p)
	}
}
