package googleapi

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"google.golang.org/api/drive/v3"
)

const driveTextMax = 1 << 20
const driveBinaryMax = 10 << 20

type driveContentTransport struct{ base http.RoundTripper }

func (t driveContentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	response, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if response == nil || response.Body == nil {
		return nil, errors.New("empty Drive response")
	}
	b, err := io.ReadAll(io.LimitReader(response.Body, driveBinaryMax+1))
	response.Body.Close()
	if err != nil || len(b) > driveBinaryMax {
		return nil, errors.New("Drive content exceeds safe limit or is unavailable")
	}
	response.Body = io.NopCloser(bytes.NewReader(b))
	return response, nil
}

type DriveContent struct {
	Data    []byte
	MIME    string
	Warning string
	File    *drive.File
}

func (c *Clients) DriveRead(ctx context.Context, id, format string) (DriveContent, error) {
	var out DriveContent
	if format != "" && format != "text" && format != "pdf" && format != "csv" && format != "download" {
		return out, errors.New("unsupported Drive read format")
	}
	file, err := c.DriveMetadata(ctx, id)
	if err != nil {
		return out, err
	}
	if file.Capabilities == nil || !file.Capabilities.CanDownload {
		return out, errors.New("Drive download not permitted or unavailable")
	}
	var response *http.Response
	switch file.MimeType {
	case "application/vnd.google-apps.document":
		if format == "" || format == "text" {
			out.MIME = "text/plain"
		} else if format == "pdf" {
			out.MIME = "application/pdf"
		} else {
			return out, errors.New("Google Docs supports text or explicitly requested PDF")
		}
		response, err = c.contentDrive.Files.Export(id, out.MIME).Context(ctx).Download()
	case "application/vnd.google-apps.spreadsheet":
		if format != "csv" {
			return out, errors.New("Google Sheets requires explicit CSV; export contains only the first sheet")
		}
		out.MIME = "text/csv"
		out.Warning = "CSV export contains the first sheet only"
		response, err = c.contentDrive.Files.Export(id, out.MIME).Context(ctx).Download()
	default:
		if strings.HasPrefix(file.MimeType, "application/vnd.google-apps.") {
			return out, errors.New("Google Workspace type unsupported for v1 export")
		}
		if format != "download" {
			return out, errors.New("stored files require explicit download format")
		}
		out.MIME = file.MimeType
		response, err = c.contentDrive.Files.Get(id).Context(ctx).Download()
	}
	if err != nil {
		return DriveContent{}, safe(err)
	}
	if response == nil || response.Body == nil {
		return DriveContent{}, errors.New("empty Drive content response")
	}
	defer response.Body.Close()
	limit := int64(driveBinaryMax)
	if out.MIME == "text/plain" || out.MIME == "text/csv" {
		limit = driveTextMax
	}
	if response.ContentLength > limit {
		return DriveContent{}, errors.New("Drive content exceeds safe size limit")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return DriveContent{}, errors.New("Drive content unavailable or exceeds safe size limit")
	}
	if (out.MIME == "text/plain" || out.MIME == "text/csv") && !utf8.Valid(data) {
		return DriveContent{}, errors.New("Drive text is not valid UTF-8")
	}
	out.Data = data
	out.File = file
	return out, nil
}
