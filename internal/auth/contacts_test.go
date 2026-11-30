package auth

import (
	"strings"
	"testing"
)

func TestContactsScopeIsExplicitAndPreservesFreeBusy(t *testing.T) {
	base := ConnectionScopesWithContacts(true, true, true, false)
	if strings.Contains(strings.Join(base, " "), ContactsScope) {
		t.Fatal("contacts leaked into existing profile")
	}
	enabled := strings.Join(ConnectionScopesWithContacts(true, true, true, true), " ")
	for _, scope := range []string{ContactsScope, CalendarFreeBusyScope, MailModifyScope} {
		if !strings.Contains(enabled, scope) {
			t.Fatalf("missing %s", scope)
		}
	}
}
