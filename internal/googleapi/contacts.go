package googleapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/plans"
	people "google.golang.org/api/people/v1"
)

const contactSearchMask = "names,emailAddresses,phoneNumbers,organizations,metadata"
const contactDetailMask = contactSearchMask + ",biographies"

func ValidateContactSearch(query string, limit int64) error {
	if strings.TrimSpace(query) == "" || len(query) > 512 || limit < 1 || limit > 30 {
		return errors.New("contact search requires query and limit 1-30")
	}
	return nil
}
func (c *Clients) warmContacts(ctx context.Context) error {
	_, err := c.readPeople.People.SearchContacts().Query("").ReadMask(contactSearchMask).PageSize(1).Sources("READ_SOURCE_TYPE_CONTACT").Context(ctx).Do()
	return safe(err)
}
func (c *Clients) searchContacts(ctx context.Context, query string, limit int64) ([]*people.Person, error) {
	r, err := c.readPeople.People.SearchContacts().Query(query).ReadMask(contactSearchMask).PageSize(limit).Sources("READ_SOURCE_TYPE_CONTACT").Context(ctx).Do()
	if err != nil {
		return nil, safe(err)
	}
	out := make([]*people.Person, 0, len(r.Results))
	for _, item := range r.Results {
		if item != nil && item.Person != nil {
			p := item.Person
			out = append(out, &people.Person{ResourceName: p.ResourceName, Names: p.Names, EmailAddresses: p.EmailAddresses, PhoneNumbers: p.PhoneNumbers, Organizations: p.Organizations, Metadata: p.Metadata})
		}
	}
	return out, nil
}
func (c *Clients) SearchContacts(ctx context.Context, query string, limit int64) ([]*people.Person, error) {
	if err := ValidateContactSearch(query, limit); err != nil {
		return nil, err
	}
	if err := c.warmContacts(ctx); err != nil {
		return nil, err
	}
	return c.searchContacts(ctx, query, limit)
}
func (c *Clients) Contact(ctx context.Context, resource, mask string) (*people.Person, error) {
	if !actions.ValidContactResource(resource) {
		return nil, errors.New("invalid contact resource")
	}
	if mask == "" {
		mask = contactDetailMask
	}
	p, err := c.readPeople.People.Get(resource).PersonFields(mask).Sources("READ_SOURCE_TYPE_CONTACT").Context(ctx).Do()
	if err != nil {
		return nil, safe(err)
	}
	if p == nil || p.ResourceName != resource {
		return nil, errors.New("contact resource changed; select it again")
	}
	if _, _, err := ContactSource(p); err != nil {
		return nil, err
	}
	return p, nil
}
func ContactSource(p *people.Person) (string, string, error) {
	if p == nil || p.Metadata == nil {
		return "", "", errors.New("contact source metadata missing")
	}
	var found *people.Source
	for _, source := range p.Metadata.Sources {
		if source != nil && source.Type == "CONTACT" {
			if found != nil {
				return "", "", errors.New("ambiguous contact sources")
			}
			found = source
		}
	}
	if found == nil || found.Id == "" || found.Etag == "" {
		return "", "", errors.New("contact source etag missing")
	}
	return found.Id, found.Etag, nil
}
func ContactMask(f actions.ContactFields) string {
	fields := []string{}
	if f.Name != nil {
		fields = append(fields, "names")
	}
	if f.Emails != nil {
		fields = append(fields, "emailAddresses")
	}
	if f.Phones != nil {
		fields = append(fields, "phoneNumbers")
	}
	if f.Organizations != nil {
		fields = append(fields, "organizations")
	}
	if f.Notes != nil {
		fields = append(fields, "biographies")
	}
	return strings.Join(fields, ",")
}
func ContactBeforeMask(f actions.ContactFields) string { return "metadata," + ContactMask(f) }
func contactPerson(f actions.ContactFields) *people.Person {
	p := &people.Person{}
	if f.Name != nil {
		p.Names = []*people.Name{{GivenName: f.Name.Given, FamilyName: f.Name.Family}}
	}
	if f.Emails != nil {
		p.EmailAddresses = []*people.EmailAddress{}
		for _, s := range *f.Emails {
			p.EmailAddresses = append(p.EmailAddresses, &people.EmailAddress{Value: s})
		}
		p.ForceSendFields = append(p.ForceSendFields, "EmailAddresses")
	}
	if f.Phones != nil {
		p.PhoneNumbers = []*people.PhoneNumber{}
		for _, s := range *f.Phones {
			p.PhoneNumbers = append(p.PhoneNumbers, &people.PhoneNumber{Value: s})
		}
		p.ForceSendFields = append(p.ForceSendFields, "PhoneNumbers")
	}
	if f.Organizations != nil {
		p.Organizations = []*people.Organization{}
		for _, o := range *f.Organizations {
			p.Organizations = append(p.Organizations, &people.Organization{Name: o.Name, Title: o.Title})
		}
		p.ForceSendFields = append(p.ForceSendFields, "Organizations")
	}
	if f.Notes != nil {
		p.Biographies = []*people.Biography{}
		if *f.Notes != "" {
			p.Biographies = append(p.Biographies, &people.Biography{Value: *f.Notes, ContentType: "TEXT_PLAIN"})
		}
		p.ForceSendFields = append(p.ForceSendFields, "Biographies")
	}
	return p
}
func (c *Clients) DuplicateCandidates(ctx context.Context, f actions.ContactFields) ([]*people.Person, error) {
	queries := []string{}
	if f.Emails != nil {
		queries = append(queries, (*f.Emails)...)
	}
	if f.Phones != nil {
		queries = append(queries, (*f.Phones)...)
	}
	if f.Name != nil {
		queries = append(queries, strings.TrimSpace(f.Name.Given+" "+f.Name.Family))
	}
	if len(queries) == 0 {
		return nil, errors.New("duplicate search requires a name, email or phone")
	}
	if err := c.warmContacts(ctx); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := []*people.Person{}
	for _, q := range queries {
		if err := ValidateContactSearch(q, 30); err != nil {
			return nil, err
		}
		matches, err := c.searchContacts(ctx, q, 30)
		if err != nil {
			return nil, err
		}
		for _, p := range matches {
			if !actions.ValidContactResource(p.ResourceName) {
				return nil, errors.New("invalid search result resource")
			}
			if !seen[p.ResourceName] {
				seen[p.ResourceName] = true
				out = append(out, p)
			}
		}
		if len(out) > 300 {
			return nil, errors.New("too many possible matches; narrow input and review contacts first")
		}
	}
	return out, nil
}
func (c *Clients) performContact(ctx context.Context, p plans.Plan) (json.RawMessage, error) {
	var cp actions.ContactPlan
	if json.Unmarshal(p.Scope.Payload, &cp) != nil {
		return nil, errors.New("invalid contact snapshot")
	}
	action := strings.TrimPrefix(p.Scope.Action, "contacts.")
	if err := (actions.ContactInput{ResourceName: cp.ResourceName, Fields: cp.Fields}).Validate(action); err != nil {
		return nil, err
	}
	person := contactPerson(cp.Fields)
	switch action {
	case "create":
		if cp.Before != nil || cp.SourceID != "" || cp.SourceETag != "" {
			return nil, errors.New("invalid create snapshot")
		}
		r, err := c.people.People.CreateContact(person).PersonFields("metadata,names").Sources("READ_SOURCE_TYPE_CONTACT").Context(ctx).Do()
		if err != nil {
			return nil, safe(err)
		}
		if !actions.ValidContactResource(r.ResourceName) {
			return nil, errors.New("create response missing contact resource; reconcile")
		}
		id, etag, err := ContactSource(r)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]string{"resource_name": r.ResourceName, "source_id": id, "source_etag": etag})
	case "update":
		if len(cp.Before) == 0 || cp.SourceID == "" || cp.SourceETag == "" {
			return nil, errors.New("missing contact source snapshot")
		}
		person.Metadata = &people.PersonMetadata{Sources: []*people.Source{{Type: "CONTACT", Id: cp.SourceID, Etag: cp.SourceETag}}}
		r, err := c.people.People.UpdateContact(cp.ResourceName, person).UpdatePersonFields(ContactMask(cp.Fields)).PersonFields("metadata,names").Sources("READ_SOURCE_TYPE_CONTACT").Context(ctx).Do()
		if err != nil {
			return nil, safe(err)
		}
		if r.ResourceName != cp.ResourceName {
			return nil, errors.New("update response resource mismatch; reconcile")
		}
		id, etag, err := ContactSource(r)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]string{"resource_name": r.ResourceName, "source_id": id, "source_etag": etag})
	}
	return nil, fmt.Errorf("unsupported contact action")
}
