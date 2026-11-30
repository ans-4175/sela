package googleapi

import (
	"strings"
	"testing"
)

func TestResumableLocationAllowlistAndRedaction(t *testing.T) {
	valid := "https://www.googleapis.com/upload/drive/v3/files?upload_id=SYNTHETIC_SECRET"
	if _, err := resumableLocation(valid); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		"http://www.googleapis.com/upload/drive/v3/files?upload_id=SYNTHETIC_SECRET",
		"https://evil.example/upload/drive/v3/files?upload_id=SYNTHETIC_SECRET",
		"https://www.googleapis.com.evil.example/upload/drive/v3/files?upload_id=SYNTHETIC_SECRET",
		"https://u@www.googleapis.com/upload/drive/v3/files?upload_id=SYNTHETIC_SECRET",
		"https://www.googleapis.com:443/upload/drive/v3/files?upload_id=SYNTHETIC_SECRET",
		"https://www.googleapis.com/upload/drive/v3/files/other?upload_id=SYNTHETIC_SECRET",
		"https://www.googleapis.com/upload/drive/v3/%66iles?upload_id=SYNTHETIC_SECRET",
		"https://www.googleapis.com/upload/drive/v3/files?upload_id=SYNTHETIC_SECRET&upload_id=x",
		"https://www.googleapis.com/upload/drive/v3/files?upload_id=SYNTHETIC_SECRET#x",
	} {
		_, err := resumableLocation(raw)
		if err == nil || strings.Contains(err.Error(), "SYNTHETIC_SECRET") {
			t.Fatal("unsafe URL accepted or leaked")
		}
	}
}
