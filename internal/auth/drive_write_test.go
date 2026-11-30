package auth

import (
	"strings"
	"testing"
)

func TestDriveWriteScopeIsExplicitSuperset(t *testing.T) {
	old := strings.Join(ConnectionScopesWithDriveWrite(true, true, true, true, true, false), " ")
	if strings.Contains(" "+old+" ", " "+DriveWriteScope+" ") || !strings.Contains(old, DriveReadonlyScope) {
		t.Fatal("existing readonly scope changed")
	}
	full := strings.Join(ConnectionScopesWithDriveWrite(true, true, true, true, true, true), " ")
	for _, s := range []string{DriveWriteScope, ContactsScope, CalendarFreeBusyScope, MailModifyScope, "https://www.googleapis.com/auth/calendar.events"} {
		if !strings.Contains(full, s) {
			t.Fatal("missing scope", s)
		}
	}
	if strings.Contains(full, DriveReadonlyScope) {
		t.Fatal("redundant readonly scope requested")
	}
	back := strings.Join(ConnectionScopesWithDriveWrite(true, true, true, true, true, false), " ")
	if !strings.Contains(back, DriveReadonlyScope) || strings.Contains(" "+back+" ", " "+DriveWriteScope+" ") {
		t.Fatal("downgrade did not preserve selected readonly")
	}
}
