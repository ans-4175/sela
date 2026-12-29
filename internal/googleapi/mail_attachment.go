package googleapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"

	"google.golang.org/api/gmail/v1"
)

const MailAttachmentMax = 10 << 20
const mailAttachmentResponseMax = (MailAttachmentMax+2)/3*4 + 2048

// Gmail mints a new attachmentId on every message read, so callers select the stable partId.
var attachmentPartID = regexp.MustCompile(`^(root|[0-9]{1,5}(\.[0-9]{1,5}){0,15})$`)

var errAttachmentTooLarge = errors.New("Gmail attachment exceeds 10 MiB limit; nothing downloaded")

type mailAttachmentTransport struct{ base http.RoundTripper }

func (t mailAttachmentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	response, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if response == nil || response.Body == nil {
		return nil, errors.New("empty Gmail attachment response")
	}
	b, err := io.ReadAll(io.LimitReader(response.Body, mailAttachmentResponseMax+1))
	response.Body.Close()
	if err != nil || len(b) > mailAttachmentResponseMax {
		return nil, errAttachmentTooLarge
	}
	response.Body = io.NopCloser(bytes.NewReader(b))
	return response, nil
}

type MailAttachment struct {
	Part     string
	Filename string
	MIME     string
	Bytes    int
	SHA256   string
	Data     []byte
}

func ValidAttachmentPart(part string) bool { return attachmentPartID.MatchString(part) }

func messagePart(part *gmail.MessagePart, id string) *gmail.MessagePart {
	if part == nil {
		return nil
	}
	if id == "root" || part.PartId == id {
		return part
	}
	for _, child := range part.Parts {
		if found := messagePart(child, id); found != nil {
			return found
		}
	}
	return nil
}

func (c *Clients) MailAttachment(ctx context.Context, messageID, partID string) (MailAttachment, error) {
	out := MailAttachment{Part: partID}
	if !ValidAttachmentPart(partID) {
		return out, errors.New("exact message part ID required")
	}
	message, err := c.readMail.Users.Messages.Get("me", messageID).Format("full").Fields("id,payload").Context(ctx).Do()
	if err != nil {
		return out, safe(err)
	}
	part := messagePart(message.Payload, partID)
	if message.Id != messageID || part == nil {
		return out, errors.New("message part is not part of this message; nothing downloaded")
	}
	if part.Body == nil || part.Body.AttachmentId == "" {
		return out, errors.New("selected message part is not an attachment; nothing downloaded")
	}
	out.Filename, out.MIME = part.Filename, part.MimeType
	if part.Body.Size > MailAttachmentMax {
		return out, errAttachmentTooLarge
	}
	body, err := c.attachmentMail.Users.Messages.Attachments.Get("me", messageID, part.Body.AttachmentId).Context(ctx).Do()
	if errors.Is(err, errAttachmentTooLarge) {
		return out, errAttachmentTooLarge
	}
	if err != nil {
		return out, safe(err)
	}
	if body == nil || body.Data == "" {
		return out, errors.New("Gmail returned no usable attachment data; nothing downloaded")
	}
	data, err := base64.URLEncoding.WithPadding(base64.NoPadding).DecodeString(strings.TrimRight(body.Data, "="))
	size := int64(len(data))
	if err != nil || size > MailAttachmentMax || size != body.Size || size != part.Body.Size {
		return out, errors.New("attachment data is invalid or its size does not match; nothing downloaded")
	}
	sum := sha256.Sum256(data)
	out.Data, out.Bytes, out.SHA256 = data, len(data), hex.EncodeToString(sum[:])
	return out, nil
}
