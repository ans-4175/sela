package googleapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/plans"
)

func threadMetadata(id, thread, subject, ref, reply string) string {
	headers := []map[string]string{{"name": "Message-ID", "value": "<parent@example.test>"}, {"name": "Subject", "value": subject}}
	if ref != "" {
		headers = append(headers, map[string]string{"name": "References", "value": ref})
	}
	if reply != "" {
		headers = append(headers, map[string]string{"name": "In-Reply-To", "value": reply})
	}
	b, _ := json.Marshal(map[string]any{"id": id, "threadId": thread, "payload": map[string]any{"headers": headers}})
	return string(b)
}
func TestThreadSendOneShotAndReadback(t *testing.T) {
	for _, scenario := range []string{"success", "drift", "foreign-thread", "readback-mismatch", "timeout"} {
		t.Run(scenario, func(t *testing.T) {
			writes := 0
			parentReads := 0
			c, err := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
				switch {
				case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/messages/parent1"):
					parentReads++
					subject := "Hello"
					if scenario == "drift" && parentReads > 1 {
						subject = "Changed"
					}
					return reply(200, threadMetadata("parent1", "thread1", subject, "", "")), nil
				case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/messages/send"):
					writes++
					b, _ := io.ReadAll(r.Body)
					var body struct {
						Raw      string `json:"raw"`
						ThreadID string `json:"threadId"`
					}
					if json.Unmarshal(b, &body) != nil || body.ThreadID != "thread1" || body.Raw == "" {
						t.Fatal("missing bound message", string(b))
					}
					if scenario == "timeout" {
						return nil, fmt.Errorf("timeout")
					}
					thread := "thread1"
					if scenario == "foreign-thread" {
						thread = "other"
					}
					return reply(200, fmt.Sprintf(`{"id":"sent1","threadId":%q}`, thread)), nil
				case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/messages/sent1"):
					ref := "<parent@example.test>"
					if scenario == "readback-mismatch" {
						ref = "<other@example.test>"
					}
					return reply(200, fmt.Sprintf(`{"id":"sent1","threadId":"thread1","payload":{"headers":[{"name":"Subject","value":"Hello"},{"name":"In-Reply-To","value":"<parent@example.test>"},{"name":"References","value":%q}]}}`, ref)), nil
				default:
					t.Fatalf("unexpected request %s %s", r.Method, r.URL.String())
					return nil, nil
				}
			})})
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			parent, err := c.MailParent(ctx, "parent1")
			if err != nil {
				t.Fatal(err)
			}
			acct := accounts.Account{Name: "test", Email: "sender@example.test"}
			m, err := actions.BuildThreadMail(acct, actions.MailInput{To: []string{"to@example.test"}, Body: "reply", ReplyToMessage: "parent1"}, parent)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(m)
			p := plans.Plan{Scope: plans.Scope{Account: acct, Action: "mail.send", Payload: b, Expires: time.Now().Add(time.Minute)}}
			_, err = c.Perform(ctx, p)
			if scenario == "success" {
				if err != nil || writes != 1 {
					t.Fatal(err, writes)
				}
			} else if scenario == "drift" {
				if err == nil || writes != 0 {
					t.Fatal(err, writes)
				}
			} else if err == nil || writes != 1 {
				t.Fatal(err, writes)
			}
		})
	}
}
