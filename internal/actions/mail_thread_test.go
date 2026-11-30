package actions

import (
	"github.com/ans-4175/sela/internal/accounts"
	"testing"
)

func threadParent() MailParent {
	return MailParent{MessageID: "ab123", ThreadID: "thread123", RFCMessageID: "<parent@example.test>", Subject: "Re: Hello"}
}
func TestBuildMailThreadReferences(t *testing.T) {
	p := threadParent()
	p.References = "<root@example.test> <older@example.test>"
	p.InReplyTo = "<older@example.test>"
	v, err := BuildMailThread(p)
	if err != nil || v.InReplyTo != p.RFCMessageID || v.References != "<root@example.test> <older@example.test> <parent@example.test>" || v.Subject != "Re: Hello" {
		t.Fatal(v, err)
	}
	p.References = ""
	v, err = BuildMailThread(p)
	if err != nil || v.References != "<older@example.test> <parent@example.test>" {
		t.Fatal(v, err)
	}
	p.InReplyTo = ""
	v, err = BuildMailThread(p)
	if err != nil || v.References != "<parent@example.test>" {
		t.Fatal(v, err)
	}
}
func TestThreadMailBoundAndSubject(t *testing.T) {
	acct := accounts.Account{Name: "test", Email: "sender@example.test"}
	p := threadParent()
	p.Subject = "=?UTF-8?B?SGFsw7M=?="
	in := MailInput{To: []string{"to@example.test"}, ReplyToMessage: p.MessageID, Body: "reply"}
	m, err := BuildThreadMail(acct, in, p)
	if err != nil || m.Subject != "Haló" || m.Validate(acct) != nil {
		t.Fatal(m.Subject, err)
	}
	m.Thread.References = "<different@example.test>"
	if m.Validate(acct) == nil {
		t.Fatal("thread tampering accepted")
	}
	in.Subject = "Different"
	if _, err = BuildThreadMail(acct, in, p); err == nil {
		t.Fatal("unmatched subject accepted")
	}
	if _, err = BuildMail(acct, in); err == nil {
		t.Fatal("reply silently became standalone")
	}
}
func TestBuildMailThreadRejectsInvalidMetadata(t *testing.T) {
	for _, change := range []func(*MailParent){
		func(p *MailParent) { p.RFCMessageID = "<.invalid@example.test>" },
		func(p *MailParent) { p.RFCMessageID = "<p@example.test>\r\nBcc: x" },
		func(p *MailParent) { p.ThreadID = "" },
		func(p *MailParent) { p.Subject = "" },
		func(p *MailParent) { p.Subject = "bad\x7fsubject" },
		func(p *MailParent) { p.Subject = "bad\u2028subject" },
		func(p *MailParent) { p.Subject = "=?UTF-8?Q?bad=01subject?=" },
		func(p *MailParent) { p.References = "<one@example.test> nonsense" },
		func(p *MailParent) { p.InReplyTo = "<one@example.test> <two@example.test>" },
	} {
		p := threadParent()
		change(&p)
		if _, err := BuildMailThread(p); err == nil {
			t.Fatal("invalid metadata accepted", p)
		}
	}
}
