package actions

import (
	"bytes"
	"encoding/base64"
	"errors"
	"mime"
	"net/mail"
	"net/textproto"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A deliberately conservative subset of RFC message IDs; unsupported values
// must not be rewritten or silently turned into standalone mail.
var threadMessageID = regexp.MustCompile(`^<[A-Za-z0-9!#$%&'*+\-/=?^_` + "`" + `{|}~.]+@[A-Za-z0-9.-]+>$`)
var gmailID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type MailParent struct {
	MessageID    string `json:"gmail_message_id"`
	ThreadID     string `json:"gmail_thread_id"`
	RFCMessageID string `json:"rfc_message_id"`
	References   string `json:"references,omitempty"`
	InReplyTo    string `json:"in_reply_to,omitempty"`
	Subject      string `json:"subject"`
}
type MailThread struct {
	Parent     MailParent `json:"parent"`
	InReplyTo  string     `json:"in_reply_to"`
	References string     `json:"references"`
	Subject    string     `json:"subject"`
}

func validRFCID(s string) bool {
	if len(s) > 512 || !threadMessageID.MatchString(s) || strings.Contains(s, "..") {
		return false
	}
	parts := strings.SplitN(s[1:len(s)-1], "@", 2)
	return !strings.HasPrefix(parts[0], ".") && !strings.HasSuffix(parts[0], ".") && !strings.HasPrefix(parts[1], ".") && !strings.HasSuffix(parts[1], ".") && !strings.HasPrefix(parts[1], "-") && !strings.HasSuffix(parts[1], "-")
}
func parseRefs(s string) ([]string, error) {
	if s == "" {
		return nil, nil
	}
	if len(s) > 8192 || strings.ContainsAny(s, "\r\n\x00") {
		return nil, errors.New("invalid reference chain")
	}
	ids := strings.Fields(s)
	if len(ids) == 0 || len(ids) > 100 {
		return nil, errors.New("invalid reference chain")
	}
	for _, id := range ids {
		if !validRFCID(id) {
			return nil, errors.New("invalid reference chain")
		}
	}
	return ids, nil
}
func BuildMailThread(p MailParent) (MailThread, error) {
	var out MailThread
	if !gmailID.MatchString(p.MessageID) || !gmailID.MatchString(p.ThreadID) || !validRFCID(p.RFCMessageID) || len(p.Subject) > 998 || strings.ContainsAny(p.Subject, "\r\n\x00") {
		return out, errors.New("invalid parent threading metadata")
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(p.Subject)
	if err != nil || !utf8.ValidString(subject) || strings.TrimSpace(subject) == "" || strings.ContainsAny(subject, "\r\n\x00\u2028\u2029") || strings.IndexFunc(subject, func(r rune) bool { return unicode.IsControl(r) && r != '\t' }) >= 0 || len(subject) > 998 {
		return out, errors.New("invalid parent subject")
	}
	refs, err := parseRefs(p.References)
	if err != nil {
		return out, err
	}
	parentReply, err := parseRefs(p.InReplyTo)
	if err != nil || len(parentReply) > 1 {
		return out, errors.New("ambiguous parent reply header")
	}
	if len(refs) == 0 && len(parentReply) == 1 {
		refs = parentReply
	}
	refs = append(refs, p.RFCMessageID)
	references := strings.Join(refs, " ")
	if len(references) > 8192 {
		return out, errors.New("reference chain too long")
	}
	return MailThread{Parent: p, InReplyTo: p.RFCMessageID, References: references, Subject: subject}, nil
}

func validateThreadMail(m Mail, raw []byte) error {
	expected, err := BuildMailThread(m.Thread.Parent)
	if err != nil || expected != *m.Thread || m.Subject != expected.Subject {
		return errors.New("invalid thread snapshot")
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return errors.New("invalid message snapshot")
	}
	for _, h := range []string{"Subject", "Message-Id", "In-Reply-To", "References"} {
		if len(textproto.MIMEHeader(msg.Header).Values(h)) != 1 {
			return errors.New("ambiguous message header")
		}
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || subject != expected.Subject || strings.TrimSpace(msg.Header.Get("In-Reply-To")) != expected.InReplyTo || strings.Join(strings.Fields(msg.Header.Get("References")), " ") != expected.References || !validRFCID(msg.Header.Get("Message-ID")) {
		return errors.New("thread headers mismatch")
	}
	return nil
}
func GeneratedMailID(m Mail) string {
	raw, err := base64.RawURLEncoding.DecodeString(m.Raw)
	if err != nil {
		return ""
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil || len(textproto.MIMEHeader(msg.Header).Values("Message-Id")) != 1 {
		return ""
	}
	return msg.Header.Get("Message-ID")
}
func ValidGmailID(s string) bool { return gmailID.MatchString(s) }
