package googleapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"strings"
	"time"

	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/plans"
	"google.golang.org/api/gmail/v1"
)

func (c *Clients) MailParent(ctx context.Context, id string) (actions.MailParent, error) {
	var out actions.MailParent
	if !actions.ValidGmailID(id) {
		return out, errors.New("exact Gmail message ID required")
	}
	msg, err := c.readMail.Users.Messages.Get("me", id).Format("metadata").MetadataHeaders("Message-ID", "In-Reply-To", "References", "Subject").Fields("id,threadId,payload/headers").Context(ctx).Do()
	if err != nil || msg == nil || msg.Id != id || !actions.ValidGmailID(msg.ThreadId) || msg.Payload == nil {
		return out, errors.New("parent metadata unavailable or mismatched")
	}
	values := map[string]string{}
	for _, h := range msg.Payload.Headers {
		if h == nil {
			return out, errors.New("invalid header")
		}
		name := strings.ToLower(h.Name)
		switch name {
		case "message-id", "in-reply-to", "references", "subject":
			if _, ok := values[name]; ok {
				return out, errors.New("duplicate parent header")
			}
			if strings.TrimSpace(h.Value) == "" {
				return out, errors.New("empty parent header")
			}
			values[name] = h.Value
		default:
			return out, errors.New("unexpected parent header")
		}
	}
	out = actions.MailParent{MessageID: id, ThreadID: msg.ThreadId, RFCMessageID: values["message-id"], References: values["references"], InReplyTo: values["in-reply-to"], Subject: values["subject"]}
	if _, err = actions.BuildMailThread(out); err != nil {
		return actions.MailParent{}, err
	}
	return out, nil
}
func mailReceipt(m actions.Mail, id, stage string) json.RawMessage {
	b, _ := json.Marshal(plans.MailUnknownReceipt{GeneratedRFCMessageID: actions.GeneratedMailID(m), GmailMessageID: id, Stage: stage})
	return b
}
func (c *Clients) performThreadMail(ctx context.Context, p plans.Plan, m actions.Mail) (json.RawMessage, error) {
	receipt := func(id, stage string) json.RawMessage { return mailReceipt(m, id, stage) }
	parent, err := c.MailParent(ctx, m.Thread.Parent.MessageID)
	if err != nil || parent != m.Thread.Parent {
		return receipt("", "preflight_failed"), errors.New("parent changed or unavailable")
	}
	if !time.Now().Before(p.Scope.Expires) {
		return receipt("", "preflight_failed"), errors.New("plan expired before send")
	}
	result, err := c.writeMail.Users.Messages.Send("me", &gmail.Message{Raw: m.Raw, ThreadId: m.Thread.Parent.ThreadID}).Context(ctx).Do()
	if err != nil {
		return receipt("", "send_attempted"), errors.New("send outcome unknown")
	}
	if result == nil || !actions.ValidGmailID(result.Id) {
		return receipt("", "send_attempted"), errors.New("send response invalid")
	}
	r := receipt(result.Id, "send_response_received")
	if result.ThreadId != m.Thread.Parent.ThreadID {
		return r, errors.New("sent thread mismatch")
	}
	sent, err := c.readMail.Users.Messages.Get("me", result.Id).Format("metadata").MetadataHeaders("Subject", "In-Reply-To", "References").Fields("id,threadId,payload/headers").Context(ctx).Do()
	if err != nil || sent == nil || sent.Id != result.Id || sent.ThreadId != m.Thread.Parent.ThreadID || sent.Payload == nil {
		return receipt(result.Id, "readback_failed"), errors.New("sent thread readback unavailable")
	}
	h := map[string]string{}
	for _, v := range sent.Payload.Headers {
		if v == nil {
			return r, errors.New("invalid readback")
		}
		name := strings.ToLower(v.Name)
		if _, ok := h[name]; ok {
			return r, errors.New("duplicate readback header")
		}
		h[name] = v.Value
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(h["subject"])
	if err != nil || subject != m.Thread.Subject || strings.TrimSpace(h["in-reply-to"]) != m.Thread.InReplyTo || strings.Join(strings.Fields(h["references"]), " ") != m.Thread.References {
		return receipt(result.Id, "readback_failed"), errors.New("sent header readback mismatch")
	}
	return json.Marshal(map[string]any{"message_id": result.Id, "thread_id": result.ThreadId, "thread_readback_verified": true, "warning": fmt.Sprint("Sender-side verification only; recipient grouping and delivery not verified.")})
}
