package googleapi

import (
	"errors"
	"net/url"
	"strings"
)

// resumableLocation accepts only the documented Drive upload-create endpoint.
// Callers must never include this secret URL in logs, plans or errors.
func resumableLocation(raw string) (*url.URL, error) {
	bad := func() (*url.URL, error) {
		return nil, errors.New("Drive upload session location is unsafe or unavailable")
	}
	if len(raw) == 0 || len(raw) > 8192 || strings.ContainsAny(raw, "\r\n") {
		return bad()
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "www.googleapis.com" || u.User != nil || u.Fragment != "" || u.Opaque != "" || u.RawPath != "" || u.Path != "/upload/drive/v3/files" {
		return bad()
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q["upload_id"]) != 1 || q.Get("upload_id") == "" {
		return bad()
	}
	return u, nil
}
