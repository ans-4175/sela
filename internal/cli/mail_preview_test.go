//go:build darwin || linux

package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/plans"
)

type fakeMailParent struct{ calls int }

func (f *fakeMailParent) MailParent(_ context.Context, id string) (actions.MailParent, error) {
	f.calls++
	return actions.MailParent{MessageID: id, ThreadID: "thread1", RFCMessageID: "<parent@example.test>", Subject: "Hello"}, nil
}
func TestThreadMailPreviewAndDraftGate(t *testing.T) {
	a, out, creds := fixture(t)
	ctx := context.Background()
	acct := accounts.Account{Name: "personal", Email: "person@example.test"}
	if err := accounts.Add(ctx, a.RegistryPath, acct); err != nil {
		t.Fatal(err)
	}
	in := actions.MailInput{To: []string{"recipient@example.test"}, Body: "reply", ReplyToMessage: "parent1"}
	fake := &fakeMailParent{}
	if err := a.mailPreviewWithClient(ctx, acct, "send", in, fake); err != nil {
		t.Fatal(err)
	}
	var p plans.Plan
	var m actions.Mail
	if err := json.Unmarshal(out.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal(p.Scope.Payload, &m) != nil || p.Scope.Action != "mail.send" || m.Thread == nil || m.Thread.Parent.ThreadID != "thread1" || m.Validate(acct) != nil || fake.calls != 1 {
		t.Fatal("invalid threaded plan")
	}
	out.Reset()
	if err := a.mailPreviewWithClient(ctx, acct, "draft-create", in, fake); err == nil || fake.calls != 1 {
		t.Fatal("threaded draft accepted")
	}
	input := filepath.Join(filepath.Dir(a.RegistryPath), "mail.json")
	if err := os.WriteFile(input, []byte(`{"to":["recipient@example.test"],"body":"reply","reply_to_message":"parent1"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.Run(ctx, []string{"mail", "preview", "--account", "personal", "--action", "draft-create", "--file", input}); err == nil || creds.calls != 0 {
		t.Fatal("CLI threaded draft reached credentials", err)
	}
	out.Reset()
	in.ReplyToMessage = ""
	in.Subject = "new"
	if err := a.mailPreviewWithClient(ctx, acct, "send", in, fake); err != nil || fake.calls != 1 {
		t.Fatal("standalone changed", err)
	}
}
