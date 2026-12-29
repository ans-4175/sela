package googleapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

const attachmentMessage = `{"id":"m1","payload":{"mimeType":"multipart/mixed","body":{"size":0},"parts":[` +
	`{"partId":"0","mimeType":"text/plain","body":{"size":5,"data":"SGVsbG8"}},` +
	`{"partId":"1","mimeType":"multipart/alternative","parts":[` +
	`{"partId":"1.0","mimeType":"image/png","body":{"attachmentId":"FRESH-2","size":3}},` +
	`{"partId":"1.1","mimeType":"application/pdf","filename":"invoice.pdf","body":{"attachmentId":"FRESH-1","size":11}}]}]}}`

const topAttachmentMessage = `{"id":"m2","payload":{"mimeType":"application/pdf","filename":"top.pdf","body":{"attachmentId":"FRESH-9","size":5}}}`

func attachmentBody(id, content string, padded bool) string {
	encoded := base64.RawURLEncoding.EncodeToString([]byte(content))
	if padded {
		encoded = base64.URLEncoding.EncodeToString([]byte(content))
	}
	return fmt.Sprintf(`{"size":%d,"attachmentId":%q,"data":"%s"}`, len(content), id, encoded)
}

func TestMailAttachmentReadsSelectedPartWithFreshAttachmentID(t *testing.T) {
	for _, tc := range []struct {
		messageID, message, part, fresh, name, mime, content string
		padded                                               bool
	}{
		{"m1", attachmentMessage, "1.1", "FRESH-1", "invoice.pdf", "application/pdf", "hello bytes", false},
		{"m1", attachmentMessage, "1.0", "FRESH-2", "", "image/png", "png", false},
		{"m2", topAttachmentMessage, "root", "FRESH-9", "top.pdf", "application/pdf", "hello", true},
	} {
		calls := 0
		c, err := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Method != "GET" {
				t.Fatal("unexpected write", r.Method)
			}
			switch calls {
			case 1:
				if r.URL.Path != "/gmail/v1/users/me/messages/"+tc.messageID || r.URL.Query().Get("format") != "full" {
					t.Fatal("message read", r.URL.String())
				}
				return reply(200, tc.message), nil
			case 2:
				if r.URL.Path != "/gmail/v1/users/me/messages/"+tc.messageID+"/attachments/"+tc.fresh {
					t.Fatal("attachment request did not use the ID from this read", r.URL.String())
				}
				return reply(200, attachmentBody("", tc.content, tc.padded)), nil
			}
			t.Fatal("unexpected extra request", r.URL.String())
			return nil, nil
		})})
		if err != nil {
			t.Fatal(err)
		}
		out, err := c.MailAttachment(context.Background(), tc.messageID, tc.part)
		sum := sha256.Sum256([]byte(tc.content))
		if err != nil || calls != 2 || string(out.Data) != tc.content || out.Filename != tc.name || out.MIME != tc.mime || out.Bytes != len(tc.content) || out.SHA256 != fmt.Sprintf("%x", sum) || out.Part != tc.part {
			t.Fatal("attachment contract", tc.part, out, err, calls)
		}
	}
}

func TestMailAttachmentRefusesBeforeAttachmentRequest(t *testing.T) {
	oversize := strings.Replace(attachmentMessage, `"size":11`, `"size":`+fmt.Sprint(MailAttachmentMax+1), 1)
	for _, tc := range []struct {
		message, part, want string
	}{
		{attachmentMessage, "9", "not part of this message"},
		{attachmentMessage, "1.1.0", "not part of this message"},
		{strings.Replace(attachmentMessage, `"id":"m1"`, `"id":"m9"`, 1), "1.1", "not part of this message"},
		{attachmentMessage, "0", "not an attachment"},
		{attachmentMessage, "1", "not an attachment"},
		{oversize, "1.1", "exceeds 10 MiB"},
	} {
		calls := 0
		c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(*http.Request) (*http.Response, error) {
			calls++
			return reply(200, tc.message), nil
		})})
		out, err := c.MailAttachment(context.Background(), "m1", tc.part)
		if err == nil || !strings.Contains(err.Error(), tc.want) || calls != 1 || out.Data != nil {
			t.Fatal("refusal reached the attachment request", tc.part, err, calls)
		}
	}
	for _, part := range []string{"", "../1", "1..2", "a", "1x", "ROOT", " ", strings.Repeat("1.", 500) + "1"} {
		calls := 0
		c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(*http.Request) (*http.Response, error) {
			calls++
			return reply(200, "{}"), nil
		})})
		if _, err := c.MailAttachment(context.Background(), "m1", part); err == nil || !strings.Contains(err.Error(), "exact message part ID") || calls != 0 {
			t.Fatal("invalid part ID accepted", part, err, calls)
		}
	}
}

func TestMailAttachmentRefusesUnusableOrInconsistentData(t *testing.T) {
	huge := strings.Repeat("A", mailAttachmentResponseMax+1)
	for _, tc := range []struct {
		body, want string
		status     int
	}{
		{attachmentBody("FRESH-1", "hello", false), "size does not match", 200},
		{`{"size":0,"data":"aGVsbG8"}`, "size does not match", 200},
		{`{"size":11,"attachmentId":"FRESH-1","data":"not*base64*"}`, "invalid or its size", 200},
		{`{"size":11,"attachmentId":"FRESH-1","data":""}`, "no usable attachment data", 200},
		{`{"size":` + fmt.Sprint(MailAttachmentMax+1) + `,"data":"` + huge + `"}`, "exceeds 10 MiB", 200},
		{"", "HTTP 302", 302},
		{`{"error":{"message":"PRIVATE_PROVIDER_DETAIL"}}`, "HTTP 403", 403},
	} {
		calls := 0
		c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return reply(200, attachmentMessage), nil
			}
			if r.URL.Path != "/gmail/v1/users/me/messages/m1/attachments/FRESH-1" {
				t.Fatal("unexpected request", r.URL.String())
			}
			res := reply(tc.status, tc.body)
			if tc.status == 302 {
				res.Header.Set("Location", "https://untrusted.example.test/steal")
			}
			return res, nil
		})})
		out, err := c.MailAttachment(context.Background(), "m1", "1.1")
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "PRIVATE") || calls != 2 || out.Data != nil {
			t.Fatal("unusable data accepted", tc.status, err, calls)
		}
	}
}

func TestMailAttachmentSanitizesMessageReadFailure(t *testing.T) {
	calls := 0
	c, _ := NewWithHTTP(context.Background(), &http.Client{Transport: roundtrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != "/gmail/v1/users/me/messages/m1" {
			t.Fatal("unexpected request", r.URL.String())
		}
		return reply(404, `{"error":{"message":"PRIVATE_PROVIDER_DETAIL"}}`), nil
	})})
	if _, err := c.MailAttachment(context.Background(), "m1", "1.1"); err == nil || !strings.Contains(err.Error(), "HTTP 404") || strings.Contains(err.Error(), "PRIVATE") || calls != 1 {
		t.Fatal("message read failure not sanitized", err, calls)
	}
}
