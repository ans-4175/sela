//go:build darwin || linux

package plans

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
)

func TestThreadMailUnknownReceiptBoundAndConsumed(t *testing.T) {
	acct := accounts.Account{Name: "test", Email: "sender@example.test"}
	m, err := actions.BuildThreadMail(acct, actions.MailInput{To: []string{"to@example.test"}, Body: "reply", ReplyToMessage: "parent1"}, actions.MailParent{MessageID: "parent1", ThreadID: "thread1", RFCMessageID: "<parent@example.test>", Subject: "Hello"})
	if err != nil {
		t.Fatal(err)
	}
	s := store(t)
	ctx := context.Background()
	p, err := s.Create(ctx, acct, "mail.send", m)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Approve(ctx, p.Scope.ID, acct, ChatApproval{PlanHash: p.Hash, UserStatement: "send this reply"}); err != nil {
		t.Fatal(err)
	}
	receipt := MailUnknownReceipt{GeneratedRFCMessageID: actions.GeneratedMailID(m), GmailMessageID: "sent1", Stage: "readback_failed"}
	b, _ := json.Marshal(receipt)
	calls := 0
	_, err = s.Execute(ctx, p.Scope.ID, acct, func(Plan) (json.RawMessage, error) { calls++; return b, errors.New("unknown") })
	if err == nil {
		t.Fatal("accepted uncertain send")
	}
	got, err := s.Load(ctx, p.Scope.ID)
	if err != nil || got.State != "unknown" || len(got.Result) == 0 {
		t.Fatal(got, err)
	}
	_, _ = s.Execute(ctx, p.Scope.ID, acct, func(Plan) (json.RawMessage, error) { calls++; return nil, nil })
	if calls != 1 {
		t.Fatal("retry occurred")
	}
	for _, invalid := range []string{`{"generated_rfc_message_id":"wrong","stage":"send_attempted"}`, `{"generated_rfc_message_id":"x","stage":"send_attempted","body":"secret"}`, `{"generated_rfc_message_id":"x","stage":"other"}`, string(b) + ` {}`} {
		if safeMailUnknownReceipt(got, json.RawMessage(invalid)) != nil {
			t.Fatal("invalid receipt accepted", invalid)
		}
	}
}
