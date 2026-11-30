//go:build darwin || linux

package actions

import (
	"strings"
	"testing"

	"github.com/ans-4175/sela/internal/localstore"
)

func TestDriveWriteInputStrictShapes(t *testing.T) {
	tests := []struct {
		action string
		in     DriveWriteInput
		valid  bool
	}{
		{"rename", DriveWriteInput{ID: "id1", Name: "new"}, true},
		{"rename", DriveWriteInput{ID: "id1", Name: "new", Role: "owner"}, false},
		{"move", DriveWriteInput{ID: "id1", DestinationID: "p1"}, true},
		{"trash", DriveWriteInput{ID: "id1", Name: "oops"}, false},
		{"mkdir", DriveWriteInput{DestinationID: "p1", Name: "new"}, true},
		{"upload", DriveWriteInput{DestinationID: "p1", Name: "new.txt", MIME: "text/plain", SourcePath: "/safe/file"}, true},
		{"upload", DriveWriteInput{DestinationID: "p1", Name: "new.txt", MIME: "text/plain", SourcePath: "../file"}, false},
		{"upload", DriveWriteInput{DestinationID: "p1", Name: "new.txt", MIME: "text/plain", SourcePath: "/safe/file", DuplicateReviewHash: strings.Repeat("a", 64)}, false},
		{"upload", DriveWriteInput{DestinationID: "p1", Name: "new.txt", MIME: "text/plain", Snapshot: &localstore.SnapshotRef{ID: strings.Repeat("a", 32), SHA256: strings.Repeat("b", 64), Size: 2}, DuplicateReviewHash: strings.Repeat("c", 64), DuplicateDecisionStatement: "Create separately"}, true},
		{"share-grant", DriveWriteInput{ID: "id1", PrincipalType: "anyone", Role: "reader"}, false},
		{"share-grant", DriveWriteInput{ID: "id1", PrincipalType: "anyone", Role: "reader", LinkApprovalStatement: "I approve this link"}, true},
		{"share-role", DriveWriteInput{ID: "id1", PermissionID: "p1", Role: "owner"}, false},
		{"delete", DriveWriteInput{ID: "id1"}, false},
	}
	for _, tc := range tests {
		err := tc.in.Validate(tc.action)
		if (err == nil) != tc.valid {
			t.Fatal(tc.action, tc.in, err)
		}
	}
}
