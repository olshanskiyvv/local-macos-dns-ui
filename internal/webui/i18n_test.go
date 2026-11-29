package webui

import "testing"

func TestI18nDefaultsToEnglish(t *testing.T) {
	if got := T("", "nav.records"); got != "Records" {
		t.Fatalf("got %q", got)
	}
	if got := T("ru", "nav.records"); got != "Записи" {
		t.Fatalf("ru got %q", got)
	}
}
