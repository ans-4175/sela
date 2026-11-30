package actions

import (
	"fmt"
	"testing"
)

func folderBool(v bool) *bool { return &v }
func folderItem(id, parent, mime string) DriveFolderItem {
	return DriveFolderItem{ID: id, Name: id, MIME: mime, Version: "1", Parent: parent, Owner: "owner@example.test", Trashed: folderBool(false), ExplicitlyTrashed: folderBool(false)}
}
func TestFolderContentsValidation(t *testing.T) {
	root := "root1"
	valid := DriveFolderContents{Items: []DriveFolderItem{folderItem("a", root, driveFolderMIME), folderItem("b", "a", "text/plain")}}
	if err := valid.Validate(root); err != nil {
		t.Fatal(err)
	}
	cases := []DriveFolderContents{{}, {Items: []DriveFolderItem{folderItem("b", "a", "text/plain")}}, {Items: []DriveFolderItem{folderItem("a", "b", driveFolderMIME), folderItem("b", "a", driveFolderMIME)}}, {Items: []DriveFolderItem{folderItem("a", root, "text/plain"), folderItem("a", root, "text/plain")}}}
	tooMany := DriveFolderContents{Items: []DriveFolderItem{}}
	for i := 0; i < 501; i++ {
		tooMany.Items = append(tooMany.Items, folderItem(fmt.Sprintf("x%03d", i), root, "text/plain"))
	}
	cases = append(cases, tooMany)
	for i, c := range cases {
		if err := c.Validate(root); err == nil {
			t.Fatalf("invalid case %d accepted", i)
		}
	}
}
