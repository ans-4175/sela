package actions

import (
	"encoding/json"
	"testing"
)

func TestContactInputValidationAndSingletons(t *testing.T) {
	valid := ContactInput{ResourceName: "people/c123", Fields: ContactFields{Name: &ContactName{Given: "Ann"}}}
	if err := valid.Validate("update"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"people/me", "people/../x", "https://evil/people/x", "people/a?x=1"} {
		valid.ResourceName = id
		if valid.Validate("update") == nil {
			t.Fatalf("accepted resource %s", id)
		}
	}
	for _, raw := range []string{`{"fields":{"name":[{"given":"A"},{"given":"B"}]}}`, `{"fields":{"notes":["A","B"]}}`} {
		var input ContactInput
		if json.Unmarshal([]byte(raw), &input) == nil {
			t.Fatal("accepted multiple singleton values")
		}
	}
}
