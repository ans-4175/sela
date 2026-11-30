package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"

	"github.com/ans-4175/sela/internal/accounts"
	"github.com/ans-4175/sela/internal/actions"
	"github.com/ans-4175/sela/internal/googleapi"
	people "google.golang.org/api/people/v1"
)

type contactsClient interface {
	SearchContacts(context.Context, string, int64) ([]*people.Person, error)
	Contact(context.Context, string, string) (*people.Person, error)
	DuplicateCandidates(context.Context, actions.ContactFields) ([]*people.Person, error)
}

func (a *App) requireContacts(account accounts.Account) error {
	conn, _, err := a.connection(account)
	if err != nil {
		return err
	}
	if !conn.Contacts {
		return errors.New("contacts requires explicit --contacts --reauth and Google consent; nothing attempted")
	}
	return nil
}

func (a *App) contactsCommand(ctx context.Context, account accounts.Account, cmd, query, id, action, file string, limit int64, duplicatesHash string) error {
	var input actions.ContactInput
	if cmd == "preview" {
		if duplicatesHash != "" && action != "create" {
			return errors.New("--duplicates-hash applies only to create")
		}
		if err := readInput(file, &input); err != nil {
			return err
		}
		if err := input.Validate(action); err != nil {
			return err
		}
	}
	if err := a.requireContacts(account); err != nil {
		return err
	}
	client, conn, err := a.client(ctx, account)
	if err != nil {
		return err
	}
	if !conn.Contacts {
		return errors.New("contacts consent changed; nothing attempted")
	}
	return a.contactsWithClient(ctx, account, client, cmd, query, id, action, input, limit, duplicatesHash)
}

func (a *App) contactsWithClient(ctx context.Context, account accounts.Account, client contactsClient, cmd, query, id, action string, input actions.ContactInput, limit int64, duplicatesHash string) error {
	switch cmd {
	case "search":
		result, err := client.SearchContacts(ctx, query, limit)
		if err != nil {
			return err
		}
		return encode(a.Out, map[string]any{"account": account, "untrusted_remote_data": true, "results": result, "note": "Prefix search can miss matches; notes excluded. Search index may lag."})
	case "get":
		result, err := client.Contact(ctx, id, "")
		if err != nil {
			return err
		}
		return encode(a.Out, map[string]any{"account": account, "untrusted_remote_data": true, "data": result})
	case "preview":
		plan := actions.ContactPlan{ResourceName: input.ResourceName, Fields: input.Fields}
		if action == "create" {
			candidates, err := client.DuplicateCandidates(ctx, input.Fields)
			if err != nil {
				return err
			}
			sort.Slice(candidates, func(i, j int) bool { return candidates[i].ResourceName < candidates[j].ResourceName })
			raw, err := json.Marshal(candidates)
			if err != nil {
				return errors.New("cannot encode duplicate candidates")
			}
			plan.DuplicateCandidates = raw
			binding, err := json.Marshal(struct {
				Account    accounts.Account      `json:"account"`
				Fields     actions.ContactFields `json:"fields"`
				Candidates json.RawMessage       `json:"candidates"`
			}{account, input.Fields, raw})
			if err != nil {
				return errors.New("cannot bind duplicate review")
			}
			digest := sha256.Sum256(binding)
			currentHash := hex.EncodeToString(digest[:])
			if (len(candidates) > 0 || duplicatesHash != "") && duplicatesHash != currentHash {
				return encode(a.Out, map[string]any{"account": account, "untrusted_remote_data": true, "duplicate_candidates": candidates, "duplicate_review_hash": currentHash, "plan_created": false, "next": "Ask the user whether to create a separate contact after showing these matches. Only if approved, repeat preview with --duplicates-hash and the returned hash; approval of the final exact plan is still required.", "warning": "Search is prefix-based, capped and may miss existing contacts. A changed input or match list requires a fresh decision."})
			}
			plan.DuplicateDecision = duplicatesHash != ""
		} else {
			before, err := client.Contact(ctx, input.ResourceName, googleapi.ContactBeforeMask(input.Fields))
			if err != nil {
				return err
			}
			if input.Fields.Name != nil && len(before.Names) > 1 || input.Fields.Notes != nil && len(before.Biographies) > 1 {
				return errors.New("multiple singleton contact fields; manual reconciliation required")
			}
			source, etag, err := googleapi.ContactSource(before)
			if err != nil {
				return err
			}
			raw, err := json.Marshal(before)
			if err != nil {
				return errors.New("cannot encode before snapshot")
			}
			plan.Before = raw
			plan.SourceID = source
			plan.SourceETag = etag
		}
		store, err := a.planStore()
		if err != nil {
			return err
		}
		p, err := store.Create(ctx, account, "contacts."+action, plan)
		if err != nil {
			return err
		}
		return encode(a.Out, map[string]any{"plan": p, "untrusted_remote_data": true, "warning": "Edited fields replace their complete lists. Duplicate detection is incomplete and may lag. Confirm the exact plan before one attempt."})
	}
	return errors.New("unsupported contacts operation")
}
