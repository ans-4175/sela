package plans

import (
	"bytes"
	"encoding/json"
	"io"

	"github.com/ans-4175/sela/internal/actions"
)

type MailUnknownReceipt struct {
	GeneratedRFCMessageID string `json:"generated_rfc_message_id"`
	GmailMessageID        string `json:"gmail_message_id,omitempty"`
	Stage                 string `json:"stage"`
}

func safeMailUnknownReceipt(p Plan, data json.RawMessage) json.RawMessage {
	if p.Scope.Action != "mail.send" || p.Hash != Digest(p.Scope) || len(data) == 0 || len(data) > 2048 {
		return nil
	}
	var m actions.Mail
	if json.Unmarshal(p.Scope.Payload, &m) != nil || m.Thread == nil || m.Validate(p.Scope.Account) != nil {
		return nil
	}
	check := json.NewDecoder(bytes.NewReader(data))
	tok, err := check.Token()
	if err != nil || tok != json.Delim('{') {
		return nil
	}
	seen := map[string]bool{}
	for check.More() {
		key, err := check.Token()
		if err != nil {
			return nil
		}
		name, ok := key.(string)
		if !ok || seen[name] {
			return nil
		}
		seen[name] = true
		var value string
		if check.Decode(&value) != nil {
			return nil
		}
	}
	if _, err = check.Token(); err != nil {
		return nil
	}
	var trailing any
	if check.Decode(&trailing) != io.EOF {
		return nil
	}
	var r MailUnknownReceipt
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil {
		return nil
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return nil
	}
	if r.GeneratedRFCMessageID == "" || r.GeneratedRFCMessageID != actions.GeneratedMailID(m) {
		return nil
	}
	switch r.Stage {
	case "preflight_failed", "send_attempted":
		if r.GmailMessageID != "" {
			return nil
		}
	case "send_response_received", "readback_failed":
		if !actions.ValidGmailID(r.GmailMessageID) {
			return nil
		}
	default:
		return nil
	}
	b, _ := json.Marshal(r)
	return b
}
