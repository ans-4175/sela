package googleapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"time"

	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/plans"
)

const multipartLimit = 5_000_000

func decodeDriveCreatePlan(p plans.Plan) (actions.DriveCreatePlan, error) {
	var v actions.DriveCreatePlan
	if p.State != "executing" || p.AttemptedAt == nil || p.ApprovedAt == nil || p.Approval == nil || p.Approval.Method != "agent_attested_chat" || p.Approval.Validate() != nil || p.Approval.PlanHash != p.Hash || p.Hash != plans.Digest(p.Scope) || p.Scope.Account.Validate() != nil || p.Scope.Expires.Sub(p.Scope.Created) != 15*time.Minute || !time.Now().Before(p.Scope.Expires) {
		return v, errors.New("invalid, unapproved or expired consumed plan")
	}
	d := json.NewDecoder(bytes.NewReader(p.Scope.Payload))
	d.DisallowUnknownFields()
	if d.Decode(&v) != nil {
		return v, errors.New("invalid Drive create payload")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return v, errors.New("invalid Drive create payload")
	}
	if err := v.Validate(p.Scope.Account, p.Scope.Action); err != nil {
		return v, err
	}
	return v, nil
}
func createMetadata(v actions.DriveCreatePlan) ([]byte, error) {
	return json.Marshal(map[string]any{"name": v.Name, "mimeType": v.MIME, "parents": []string{v.Destination.ID}})
}
func readDriveCreateResult(res *http.Response) (string, error) {
	if res == nil || res.Body == nil {
		return "", errors.New("Drive create outcome unknown; response withheld")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", fmt.Errorf("Drive create rejected or unknown (HTTP %d); response withheld", res.StatusCode)
	}
	var body struct {
		ID string `json:"id"`
	}
	d := json.NewDecoder(res.Body)
	if d.Decode(&body) != nil || !ValidDriveID(body.ID) || body.ID == "root" {
		return "", errors.New("Drive create response ambiguous; reconcile")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return "", errors.New("Drive create response ambiguous; reconcile")
	}
	return body.ID, nil
}
func (c *Clients) driveCreateRequest(ctx context.Context, method string, u *url.URL, body io.Reader, contentType string, headers map[string]string) (*http.Response, error) {
	if c.writeDriveHTTP == nil {
		return nil, errors.New("Drive client unavailable")
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, errors.New("cannot construct Drive request")
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	req.Close = true
	res, err := c.writeDriveHTTP.Do(req)
	if err != nil {
		return nil, errors.New("Drive create outcome unknown; response withheld")
	}
	return res, nil
}

// DrivePerformCreate requires a durably consumed plan and, for uploads, bytes
// obtained from a held private snapshot lease. No write retries or redirects.
func (c *Clients) DrivePerformCreate(ctx context.Context, p plans.Plan, snapshotBytes []byte) (json.RawMessage, error) {
	v, err := decodeDriveCreatePlan(p)
	if err != nil {
		return nil, err
	}
	if p.Scope.Action != "drive.mkdir" && p.Scope.Action != "drive.upload" {
		return nil, errors.New("unsupported Drive create action")
	}
	var data []byte
	if p.Scope.Action == "drive.upload" {
		if int64(len(snapshotBytes)) != v.Snapshot.Size {
			return nil, errors.New("snapshot size mismatch; nothing attempted")
		}
		data = bytes.Clone(snapshotBytes)
		digest := sha256.Sum256(data)
		expected, err := hex.DecodeString(v.Snapshot.SHA256)
		if err != nil || subtle.ConstantTimeCompare(digest[:], expected) != 1 {
			return nil, errors.New("snapshot digest mismatch; nothing attempted")
		}
	} else if snapshotBytes != nil {
		return nil, errors.New("folder action cannot include content")
	}
	bounded, cancel := context.WithDeadline(ctx, p.Scope.Expires)
	defer cancel()
	if err = c.DriveCreateRecheck(bounded, p.Scope.Account, p.Scope.Action, v); err != nil {
		return nil, err
	}
	if bounded.Err() != nil || !time.Now().Before(p.Scope.Expires) {
		return nil, errors.New("Drive plan expired before request")
	}
	meta, err := createMetadata(v)
	if err != nil {
		return nil, errors.New("invalid Drive create metadata")
	}
	var id string
	if p.Scope.Action == "drive.mkdir" {
		u := url.URL{Scheme: "https", Host: "www.googleapis.com", Path: "/drive/v3/files", RawQuery: "fields=id&supportsAllDrives=false"}
		res, e := c.driveCreateRequest(bounded, http.MethodPost, &u, bytes.NewReader(meta), "application/json", nil)
		if e != nil {
			return nil, e
		}
		id, err = readDriveCreateResult(res)
	} else if len(data) <= multipartLimit {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		mh := textproto.MIMEHeader{}
		mh.Set("Content-Type", "application/json; charset=UTF-8")
		part, e := w.CreatePart(mh)
		if e != nil {
			return nil, errors.New("cannot construct upload")
		}
		if _, e = part.Write(meta); e != nil {
			return nil, errors.New("cannot construct upload")
		}
		dh := textproto.MIMEHeader{}
		dh.Set("Content-Type", v.MIME)
		part, e = w.CreatePart(dh)
		if e != nil {
			return nil, errors.New("cannot construct upload")
		}
		if _, e = part.Write(data); e != nil {
			return nil, errors.New("cannot construct upload")
		}
		if w.Close() != nil {
			return nil, errors.New("cannot construct upload")
		}
		u := url.URL{Scheme: "https", Host: "www.googleapis.com", Path: "/upload/drive/v3/files", RawQuery: "uploadType=multipart&fields=id&supportsAllDrives=false"}
		res, e := c.driveCreateRequest(bounded, http.MethodPost, &u, &body, "multipart/related; boundary="+w.Boundary(), nil)
		if e != nil {
			return nil, e
		}
		id, err = readDriveCreateResult(res)
	} else {
		u := url.URL{Scheme: "https", Host: "www.googleapis.com", Path: "/upload/drive/v3/files", RawQuery: "uploadType=resumable&fields=id&supportsAllDrives=false"}
		headers := map[string]string{"X-Upload-Content-Type": v.MIME, "X-Upload-Content-Length": strconv.Itoa(len(data))}
		res, e := c.driveCreateRequest(bounded, http.MethodPost, &u, bytes.NewReader(meta), "application/json", headers)
		if e != nil {
			return nil, e
		}
		if res == nil || res.Body == nil {
			return nil, errors.New("Drive upload initiation outcome unknown")
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			res.Body.Close()
			return nil, fmt.Errorf("Drive upload initiation rejected or unknown (HTTP %d); response withheld", res.StatusCode)
		}
		location := res.Header.Get("Location")
		res.Body.Close()
		session, e := resumableLocation(location)
		if e != nil {
			return nil, e
		}
		location = ""
		if bounded.Err() != nil || !time.Now().Before(p.Scope.Expires) {
			return nil, errors.New("Drive upload session created but deadline expired; reconcile")
		}
		res, e = c.driveCreateRequest(bounded, http.MethodPut, session, bytes.NewReader(data), v.MIME, nil)
		session = nil
		if e != nil {
			return nil, e
		}
		id, err = readDriveCreateResult(res)
	}
	if err != nil {
		return nil, err
	}
	receipt := driveUnknownReceipt(id, "", "create_response_received")
	created, err := c.DriveChangeMetadata(bounded, id)
	if err != nil {
		return receipt, errors.New("Drive create readback unavailable; reconcile")
	}
	if created.Name != v.Name || created.MIME != v.MIME || created.Trashed == nil || *created.Trashed || created.DriveID != "" || len(created.Parents) != 1 || created.Parents[0] != v.Destination.ID {
		return receipt, errors.New("Drive create readback differs; reconcile")
	}
	return json.Marshal(map[string]any{"file_id": id, "action": p.Scope.Action, "provider_write_succeeded": true, "metadata_readback_verified": true, "warning": "Metadata readback does not prove content or prevent concurrent changes."})
}
