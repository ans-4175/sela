package actions

import (
	"encoding/json"
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"unicode/utf8"
)

var contactResource = regexp.MustCompile(`^people/[A-Za-z0-9_-]{1,200}$`)

type ContactName struct {
	Given  string `json:"given"`
	Family string `json:"family"`
}
type ContactOrganization struct {
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
}
type ContactFields struct {
	Name          *ContactName           `json:"name,omitempty"`
	Emails        *[]string              `json:"emails,omitempty"`
	Phones        *[]string              `json:"phones,omitempty"`
	Organizations *[]ContactOrganization `json:"organizations,omitempty"`
	Notes         *string                `json:"notes,omitempty"`
}
type ContactInput struct {
	ResourceName string        `json:"resource_name,omitempty"`
	Fields       ContactFields `json:"fields"`
}
type ContactPlan struct {
	ResourceName        string          `json:"resource_name,omitempty"`
	Fields              ContactFields   `json:"fields"`
	Before              json.RawMessage `json:"before,omitempty"`
	SourceID            string          `json:"source_id,omitempty"`
	SourceETag          string          `json:"source_etag,omitempty"`
	DuplicateCandidates json.RawMessage `json:"duplicate_candidates,omitempty"`
	DuplicateDecision   bool            `json:"duplicate_decision,omitempty"`
}

func ValidContactResource(id string) bool {
	return id != "people/me" && contactResource.MatchString(id)
}
func boundedText(s string, max int) bool {
	return utf8.ValidString(s) && len(s) <= max && !strings.ContainsRune(s, '\x00')
}
func (f ContactFields) Validate() error {
	if f.Name == nil && f.Emails == nil && f.Phones == nil && f.Organizations == nil && f.Notes == nil {
		return errors.New("at least one contact field is required")
	}
	if f.Name != nil && (!boundedText(f.Name.Given, 512) || !boundedText(f.Name.Family, 512) || strings.TrimSpace(f.Name.Given+f.Name.Family) == "") {
		return errors.New("valid nonempty contact name required")
	}
	if f.Emails != nil {
		if len(*f.Emails) > 20 {
			return errors.New("maximum 20 email addresses")
		}
		for _, e := range *f.Emails {
			a, err := mail.ParseAddress(e)
			if err != nil || a.Address != e || len(e) > 320 || strings.ContainsAny(e, "\r\n") {
				return errors.New("invalid contact email")
			}
		}
	}
	if f.Phones != nil {
		if len(*f.Phones) > 20 {
			return errors.New("maximum 20 phone numbers")
		}
		for _, p := range *f.Phones {
			if !boundedText(p, 128) || strings.TrimSpace(p) == "" || strings.ContainsAny(p, "\r\n") {
				return errors.New("invalid contact phone")
			}
		}
	}
	if f.Organizations != nil {
		if len(*f.Organizations) > 20 {
			return errors.New("maximum 20 organizations")
		}
		for _, o := range *f.Organizations {
			if !boundedText(o.Name, 512) || !boundedText(o.Title, 512) || strings.TrimSpace(o.Name) == "" {
				return errors.New("invalid organization")
			}
		}
	}
	if f.Notes != nil && !boundedText(*f.Notes, 16384) {
		return errors.New("invalid or oversized contact notes")
	}
	return nil
}
func (in ContactInput) Validate(action string) error {
	if err := in.Fields.Validate(); err != nil {
		return err
	}
	switch action {
	case "create":
		if in.ResourceName != "" {
			return errors.New("create does not accept a resource name")
		}
		if in.Fields.Name == nil && (in.Fields.Emails == nil || len(*in.Fields.Emails) == 0) && (in.Fields.Phones == nil || len(*in.Fields.Phones) == 0) {
			return errors.New("create requires a name, email or phone")
		}
	case "update":
		if !ValidContactResource(in.ResourceName) {
			return errors.New("update requires exact people/{id} resource name")
		}
	default:
		return errors.New("contacts action must be create or update")
	}
	return nil
}
