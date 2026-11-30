package actions

import (
	"errors"
	"strings"
)

const DriveFolderDescendantLimit = 500

type DriveFolderItem struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	MIME              string `json:"mime_type"`
	Version           string `json:"version"`
	Parent            string `json:"parent"`
	Owner             string `json:"owner"`
	Trashed           *bool  `json:"trashed"`
	ExplicitlyTrashed *bool  `json:"explicitly_trashed"`
}
type DriveFolderContents struct {
	Items []DriveFolderItem `json:"items"`
}

func (f DriveFolderContents) Validate(root string) error {
	if !driveWriteID.MatchString(root) || f.Items == nil || len(f.Items) > DriveFolderDescendantLimit {
		return errors.New("invalid or incomplete folder contents")
	}
	items := make(map[string]DriveFolderItem, len(f.Items))
	for i, item := range f.Items {
		if !driveWriteID.MatchString(item.ID) || item.ID == root || !driveName(item.Name) || strings.TrimSpace(item.MIME) == "" || !driveVersion.MatchString(item.Version) || !driveWriteID.MatchString(item.Parent) || strings.TrimSpace(item.Owner) == "" || item.Trashed == nil || item.ExplicitlyTrashed == nil || (*item.ExplicitlyTrashed && !*item.Trashed) || i > 0 && f.Items[i-1].ID >= item.ID {
			return errors.New("invalid folder item metadata")
		}
		items[item.ID] = item
	}
	for _, item := range f.Items {
		visited := map[string]bool{item.ID: true}
		parent := item.Parent
		for parent != root {
			if visited[parent] {
				return errors.New("cyclic folder contents")
			}
			visited[parent] = true
			ancestor, ok := items[parent]
			if !ok || ancestor.MIME != driveFolderMIME {
				return errors.New("folder contents have missing parent")
			}
			parent = ancestor.Parent
		}
	}
	return nil
}
