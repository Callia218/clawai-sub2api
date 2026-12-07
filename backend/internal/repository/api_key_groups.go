package repository

import (
	"context"
	"errors"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/apikey"
	"github.com/Wei-Shaw/sub2api/ent/predicate"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// The scalar B-tree covers legacy keys and the partial GIN covers membership
// in an explicitly ordered selection. A key can match only once.
func apiKeySelectsGroup(id int64) predicate.APIKey {
	return apikey.Or(apikey.GroupIDEQ(id), func(s *entsql.Selector) {
		s.Where(sqljson.ValueContains(s.C(apikey.FieldGroupIds), id))
	})
}

// Administrative migration/removal edits just the selected group, not any other
// members. Lock keys in stable order to avoid overwriting a concurrent key edit.
// A caller-provided transaction (e.g. ReplaceUserGroup) owns the commit.
func (r *apiKeyRepository) rewriteGroupSelections(ctx context.Context, oldID, newID int64, userID *int64) (int64, error) {
	if oldID <= 0 || newID < 0 || (userID != nil && (*userID <= 0 || newID == 0)) {
		return 0, service.ErrInvalidAPIKeyGroups
	}
	client := clientFromContext(ctx, r.client)
	tx, err := client.Tx(ctx)
	if err != nil && !errors.Is(err, dbent.ErrTxStarted) {
		return 0, err
	}
	if tx != nil {
		defer func() { _ = tx.Rollback() }()
		client = tx.Client()
	}
	q := client.APIKey.Query().Where(apikey.DeletedAtIsNil(), apiKeySelectsGroup(oldID)).
		Order(dbent.Asc(apikey.FieldID))
	if userID != nil {
		q.Where(apikey.UserIDEQ(*userID))
	}
	if client.Driver().Dialect() == dialect.Postgres {
		q.ForUpdate()
	}
	keys, err := q.Select(apikey.FieldID, apikey.FieldGroupID, apikey.FieldGroupIds).All(ctx)
	if err != nil {
		return 0, err
	}
	for _, key := range keys {
		selection := service.APIKey{GroupID: key.GroupID, GroupIDs: key.GroupIds}
		ids := selection.SelectedGroupIDs()
		updated := ids[:0]
		seenNew := false
		for _, id := range ids {
			if id == oldID {
				id = newID
			}
			if id == 0 {
				continue
			}
			if id == newID {
				if seenNew {
					continue
				}
				seenNew = true
			}
			updated = append(updated, id)
		}
		if err := selection.SetGroupSelection(nil, updated); err != nil {
			return 0, err
		}
		update := client.APIKey.Update().Where(apikey.IDEQ(key.ID), apikey.DeletedAtIsNil())
		setAPIKeyGroupColumns(update, &selection)
		if _, err := update.Save(ctx); err != nil {
			return 0, err
		}
	}
	if tx != nil {
		if err := tx.Commit(); err != nil {
			return 0, err
		}
	}
	return int64(len(keys)), nil
}
