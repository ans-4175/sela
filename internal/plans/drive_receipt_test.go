//go:build darwin || linux

package plans

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestDriveUnknownReceiptPersistsOnlyAllowlistedEvidence(t *testing.T) {
	ctx := context.Background()
	s := store(t)
	tests := []struct {
		action, receipt string
		want            bool
	}{
		{"drive.upload", `{"file_id":"new1","stage":"create_response_received"}`, true},
		{"drive.share-grant", `{"file_id":"file1","permission_id":"p1","stage":"permission_response_received"}`, true},
		{"drive.share-revoke", `{"file_id":"file1","permission_id":"p1","stage":"permission_response_received"}`, true},
		{"drive.share-revoke", `{"file_id":"file1","stage":"permission_response_received"}`, false},
		{"drive.share-revoke", `{"file_id":"file1","permission_id":"other","stage":"permission_response_received"}`, false},
		{"drive.share-grant", `{"file_id":"other","permission_id":"p1","stage":"permission_response_received"}`, false},
		{"drive.upload", `{"file_id":"new1","stage":"create_response_received","secret":"SYNTHETIC_SECRET"}`, false},
		{"drive.upload", `{"file_id":"../bad","stage":"create_response_received"}`, false},
		{"drive.rename", `{"file_id":"new1","stage":"create_response_received"}`, false},
		{"mail.send", `{"file_id":"new1","stage":"create_response_received"}`, false},
	}
	for _, tc := range tests {
		p, err := s.Create(ctx, fixture, tc.action, map[string]any{"before": map[string]any{"id": "file1"}, "permission_id": "p1"})
		if err != nil {
			t.Fatal(err)
		}
		if err = s.Approve(ctx, p.Scope.ID, fixture, ChatApproval{PlanHash: p.Hash, UserStatement: "I approve a synthetic action"}); err != nil {
			t.Fatal(err)
		}
		got, err := s.Execute(ctx, p.Scope.ID, fixture, func(Plan) (json.RawMessage, error) {
			return json.RawMessage(tc.receipt), errors.New("SYNTHETIC_SECRET")
		})
		if err == nil || strings.Contains(err.Error(), "SYNTHETIC_SECRET") || got.State != "unknown" || (len(got.Result) > 0) != tc.want {
			t.Fatal(tc.action, got.State, string(got.Result), err)
		}
		persisted, err := s.Load(ctx, p.Scope.ID)
		var gotCompact, storedCompact bytes.Buffer
		if len(got.Result) > 0 {
			_ = json.Compact(&gotCompact, got.Result)
		}
		if len(persisted.Result) > 0 {
			_ = json.Compact(&storedCompact, persisted.Result)
		}
		if err != nil || gotCompact.String() != storedCompact.String() {
			t.Fatal("receipt not durable", err)
		}
		if strings.Contains(string(got.Result), "SYNTHETIC_SECRET") {
			t.Fatal("secret persisted")
		}
	}
}
