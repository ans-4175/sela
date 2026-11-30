package auth

import (
	"strings"
	"testing"
)

func TestDriveReadonlyExplicitOptIn(t *testing.T) {
	base := ConnectionScopesWithDrive(true, true, true, true, false)
	if strings.Contains(strings.Join(base, " "), DriveReadonlyScope) {
		t.Fatal("Drive scope in existing profile")
	}
	enabled := strings.Join(ConnectionScopesWithDrive(true, true, true, true, true), " ")
	for _, s := range []string{DriveReadonlyScope, ContactsScope, CalendarFreeBusyScope, MailModifyScope, "https://www.googleapis.com/auth/calendar.events"} {
		if !strings.Contains(enabled, s) {
			t.Fatalf("lost scope %s", s)
		}
	}
	if strings.Contains(" "+enabled+" ", " https://www.googleapis.com/auth/drive ") {
		t.Fatal("write scope added")
	}
}
