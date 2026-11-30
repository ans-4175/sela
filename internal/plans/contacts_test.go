//go:build darwin || linux

package plans

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
)

func TestContactMutationApprovalAndUnknownAreOneAttempt(t *testing.T) {
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store := Store{Dir: filepath.Join(dir, "plans")}
	account := accounts.Account{Name: "personal", Email: "person@example.test"}
	p, err := store.Create(ctx, account, "contacts.create", map[string]any{"synthetic": true})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	fn := func(Plan) (json.RawMessage, error) { calls++; return nil, errors.New("synthetic timeout") }
	if _, err = store.Execute(ctx, p.Scope.ID, account, fn); err == nil || calls != 0 {
		t.Fatal("unapproved executed", err)
	}
	err = store.Approve(ctx, p.Scope.ID, account, ChatApproval{PlanHash: p.Hash, UserStatement: "I approve this exact contact"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Execute(ctx, p.Scope.ID, account, fn); err == nil || calls != 1 {
		t.Fatal("missing unknown outcome", err, calls)
	}
	q, err := store.Load(ctx, p.Scope.ID)
	if err != nil || q.State != "unknown" {
		t.Fatal(q.State, err)
	}
	if _, err = store.Execute(ctx, p.Scope.ID, account, fn); err == nil || calls != 1 {
		t.Fatal("unknown retried", err, calls)
	}
}
