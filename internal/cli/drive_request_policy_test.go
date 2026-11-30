package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestDriveSkillRequestConsentAndTrashConfirmation(t *testing.T) {
	out := &bytes.Buffer{}
	app := &App{Out: out}
	if err := app.Run(context.Background(), []string{"--skill", "drive"}); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{"original explicit user request can authorize", "wait for separate explicit user confirmation", "Never invent a statement", "no additional confirmation is required solely for link access", "never automatically retry"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing Drive safety guidance %q", want)
		}
	}
	if strings.Contains(text, "Only after the user approves that exact plan in chat") || strings.Contains(text, "separate explicit user statement") {
		t.Fatal("obsolete Drive approval guidance")
	}
}
