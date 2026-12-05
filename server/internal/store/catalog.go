package store

import (
	"context"
	"fmt"
	"regexp"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"pams/internal/models"
)

// ---- search helpers ----

// wordPrefixPattern matches strings in which token starts a hyphen-separated
// word: "smi" matches "alice-smith" but not "blacksmith".
func wordPrefixPattern(token string) string {
	return `(?:^|-)` + regexp.QuoteMeta(token)
}

// allWordPrefixes is a filter value that requires every token to start a
// word of the field, in any order ("smi ali" finds "alice-smith").
func allWordPrefixes(tokens []string) bson.D {
	res := make(bson.A, len(tokens))
	for i, t := range tokens {
		res[i] = bson.Regex{Pattern: wordPrefixPattern(t)}
	}
	return bson.D{{Key: "$all", Value: res}}
}

// slugFamilyPattern matches base and its numbered variants (base-2, base-3...).
func slugFamilyPattern(base string) string {
	return `^` + regexp.QuoteMeta(base) + `(?:-[0-9]+)?$`
}

// ListQuery is a keyset-paginated list request, ordered by slug.
type ListQuery struct {
	Tokens []string // search tokens; empty lists everything
	After  string   // slug of the last row of the previous page
	Limit  int
}

func pageOpts(limit int) *options.FindOptionsBuilder {
	return options.Find().SetSort(bson.D{{Key: "slug", Value: 1}}).SetLimit(int64(limit))
}

func requireOrg(op string, orgID models.ID) error {
	if orgID.IsZero() {
		return fmt.Errorf("%s: empty orgId", op)
	}
	return nil
}

// replaceInOrg replaces the document with the given id in orgID's tenant.
func replaceInOrg(ctx context.Context, c *mongo.Collection, orgID, id models.ID, doc any) error {
	res, err := c.ReplaceOne(ctx, bson.D{{Key: "_id", Value: id}, {Key: "orgId", Value: orgID}}, doc)
	if err != nil {
		return mapErr(err)
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// slugsLike returns base and every base-N slug in use in the org.
func slugsLike(ctx context.Context, c *mongo.Collection, orgID models.ID, base string) ([]string, error) {
	cur, err := c.Find(ctx,
		bson.D{{Key: "orgId", Value: orgID}, {Key: "slug", Value: bson.Regex{Pattern: slugFamilyPattern(base)}}},
		options.Find().SetProjection(bson.D{{Key: "slug", Value: 1}, {Key: "_id", Value: 0}}))
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Slug string `bson:"slug"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Slug
	}
	return out, nil
}

// ---- Customers ----

type CustomerStore struct{ c *mongo.Collection }

func (s *CustomerStore) Insert(ctx context.Context, c *models.Customer) error {
	if err := requireOrg("customers.Insert", c.OrgID); err != nil {
		return err
	}
	_, err := s.c.InsertOne(ctx, c)
	return mapErr(err)
}

func (s *CustomerStore) ByID(ctx context.Context, orgID, id models.ID) (*models.Customer, error) {
	if err := requireOrg("customers.ByID", orgID); err != nil {
		return nil, err
	}
	return findOne[models.Customer](ctx, s.c, bson.D{{Key: "_id", Value: id}, {Key: "orgId", Value: orgID}})
}

func (s *CustomerStore) ByIDs(ctx context.Context, orgID models.ID, ids []models.ID) ([]models.Customer, error) {
	if err := requireOrg("customers.ByIDs", orgID); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []models.Customer{}, nil
	}
	return findAll[models.Customer](ctx, s.c, bson.D{
		{Key: "orgId", Value: orgID},
		{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}},
	})
}

func (s *CustomerStore) BySlug(ctx context.Context, orgID models.ID, slug string) (*models.Customer, error) {
	if err := requireOrg("customers.BySlug", orgID); err != nil {
		return nil, err
	}
	return findOne[models.Customer](ctx, s.c, bson.D{{Key: "orgId", Value: orgID}, {Key: "slug", Value: slug}})
}

func (s *CustomerStore) Replace(ctx context.Context, orgID models.ID, c *models.Customer) error {
	if err := requireOrg("customers.Replace", orgID); err != nil {
		return err
	}
	if c.OrgID != orgID {
		return fmt.Errorf("customers.Replace: customer belongs to another org")
	}
	return replaceInOrg(ctx, s.c, orgID, c.ID, c)
}

// SlugsLike returns base and every base-N slug in use, for picking a free one.
func (s *CustomerStore) SlugsLike(ctx context.Context, orgID models.ID, base string) ([]string, error) {
	if err := requireOrg("customers.SlugsLike", orgID); err != nil {
		return nil, err
	}
	return slugsLike(ctx, s.c, orgID, base)
}

// List returns customers whose slug or name matches every token (all
// customers when there are none), ordered by slug.
func (s *CustomerStore) List(ctx context.Context, orgID models.ID, q ListQuery) ([]models.Customer, error) {
	if err := requireOrg("customers.List", orgID); err != nil {
		return nil, err
	}
	f := bson.D{{Key: "orgId", Value: orgID}}
	if len(q.Tokens) > 0 {
		m := allWordPrefixes(q.Tokens)
		f = append(f, bson.E{Key: "$or", Value: bson.A{
			bson.D{{Key: "slug", Value: m}},
			bson.D{{Key: "nameKey", Value: m}},
		}})
	}
	if q.After != "" {
		f = append(f, bson.E{Key: "slug", Value: bson.D{{Key: "$gt", Value: q.After}}})
	}
	return findAll[models.Customer](ctx, s.c, f, pageOpts(q.Limit))
}

// ByAssociation returns customers with an association whose slug matches
// every token, skipping the ids in exclude. It powers "Alice (assoc of Bob)"
// results when searching for "bob".
func (s *CustomerStore) ByAssociation(ctx context.Context, orgID models.ID, tokens []string, exclude []models.ID, limit int) ([]models.Customer, error) {
	if err := requireOrg("customers.ByAssociation", orgID); err != nil {
		return nil, err
	}
	if len(tokens) == 0 || limit <= 0 {
		return []models.Customer{}, nil
	}
	f := bson.D{
		{Key: "orgId", Value: orgID},
		{Key: "associations", Value: bson.D{{Key: "$elemMatch", Value: bson.D{{Key: "slug", Value: allWordPrefixes(tokens)}}}}},
	}
	if len(exclude) > 0 {
		f = append(f, bson.E{Key: "_id", Value: bson.D{{Key: "$nin", Value: exclude}}})
	}
	return findAll[models.Customer](ctx, s.c, f, pageOpts(limit))
}

// RefreshAssociationSnapshots rewrites the embedded snapshot of ref in every
// customer of the org that is associated with it.
func (s *CustomerStore) RefreshAssociationSnapshots(ctx context.Context, orgID models.ID, ref models.CustomerRef) error {
	if err := requireOrg("customers.RefreshAssociationSnapshots", orgID); err != nil {
		return err
	}
	_, err := s.c.UpdateMany(ctx,
		bson.D{{Key: "orgId", Value: orgID}, {Key: "associations._id", Value: ref.ID}},
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "associations.$[a].displayName", Value: ref.DisplayName},
			{Key: "associations.$[a].slug", Value: ref.Slug},
		}}},
		options.UpdateMany().SetArrayFilters([]any{bson.D{{Key: "a._id", Value: ref.ID}}}),
	)
	return err
}

// ---- Items ----

type ItemStore struct{ c *mongo.Collection }

// ItemQuery filters the item list. Group and Tag match exactly.
type ItemQuery struct {
	ListQuery
	Group string
	Tag   string
}

func (s *ItemStore) Insert(ctx context.Context, it *models.Item) error {
	if err := requireOrg("items.Insert", it.OrgID); err != nil {
		return err
	}
	_, err := s.c.InsertOne(ctx, it)
	return mapErr(err)
}

func (s *ItemStore) ByID(ctx context.Context, orgID, id models.ID) (*models.Item, error) {
	if err := requireOrg("items.ByID", orgID); err != nil {
		return nil, err
	}
	return findOne[models.Item](ctx, s.c, bson.D{{Key: "_id", Value: id}, {Key: "orgId", Value: orgID}})
}

func (s *ItemStore) ByIDs(ctx context.Context, orgID models.ID, ids []models.ID) ([]models.Item, error) {
	if err := requireOrg("items.ByIDs", orgID); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []models.Item{}, nil
	}
	return findAll[models.Item](ctx, s.c, bson.D{
		{Key: "orgId", Value: orgID},
		{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}},
	})
}

func (s *ItemStore) BySlug(ctx context.Context, orgID models.ID, slug string) (*models.Item, error) {
	if err := requireOrg("items.BySlug", orgID); err != nil {
		return nil, err
	}
	return findOne[models.Item](ctx, s.c, bson.D{{Key: "orgId", Value: orgID}, {Key: "slug", Value: slug}})
}

func (s *ItemStore) Replace(ctx context.Context, orgID models.ID, it *models.Item) error {
	if err := requireOrg("items.Replace", orgID); err != nil {
		return err
	}
	if it.OrgID != orgID {
		return fmt.Errorf("items.Replace: item belongs to another org")
	}
	return replaceInOrg(ctx, s.c, orgID, it.ID, it)
}

func (s *ItemStore) Delete(ctx context.Context, orgID, id models.ID) error {
	if err := requireOrg("items.Delete", orgID); err != nil {
		return err
	}
	res, err := s.c.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}, {Key: "orgId", Value: orgID}})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// List returns items whose name, group or a tag matches every search token,
// narrowed by group and tag, ordered by slug.
func (s *ItemStore) List(ctx context.Context, orgID models.ID, q ItemQuery) ([]models.Item, error) {
	if err := requireOrg("items.List", orgID); err != nil {
		return nil, err
	}
	f := bson.D{{Key: "orgId", Value: orgID}}
	if q.Group != "" {
		f = append(f, bson.E{Key: "group", Value: q.Group})
	}
	if q.Tag != "" {
		f = append(f, bson.E{Key: "tags", Value: q.Tag})
	}
	if len(q.Tokens) > 0 {
		// Each token may match the name, the group or any tag.
		and := make(bson.A, len(q.Tokens))
		for i, t := range q.Tokens {
			re := bson.Regex{Pattern: wordPrefixPattern(t)}
			and[i] = bson.D{{Key: "$or", Value: bson.A{
				bson.D{{Key: "slug", Value: re}},
				bson.D{{Key: "group", Value: re}},
				bson.D{{Key: "tags", Value: re}},
			}}}
		}
		f = append(f, bson.E{Key: "$and", Value: and})
	}
	if q.After != "" {
		f = append(f, bson.E{Key: "slug", Value: bson.D{{Key: "$gt", Value: q.After}}})
	}
	return findAll[models.Item](ctx, s.c, f, pageOpts(q.Limit))
}

// Facet is a distinct group or tag with the number of items that have it.
type Facet struct {
	Name  string `bson:"_id" json:"name"`
	Count int    `bson:"count" json:"count"`
}

type ItemFacets struct {
	Groups []Facet `bson:"groups" json:"groups"`
	Tags   []Facet `bson:"tags" json:"tags"`
}

// Facets lists the org's item groups and tags with counts, sorted by name.
func (s *ItemStore) Facets(ctx context.Context, orgID models.ID) (*ItemFacets, error) {
	if err := requireOrg("items.Facets", orgID); err != nil {
		return nil, err
	}
	countBy := func(field string) bson.A {
		return bson.A{
			bson.D{{Key: "$group", Value: bson.D{{Key: "_id", Value: field}, {Key: "count", Value: bson.D{{Key: "$sum", Value: 1}}}}}},
			bson.D{{Key: "$sort", Value: bson.D{{Key: "_id", Value: 1}}}},
		}
	}
	tags := append(bson.A{bson.D{{Key: "$unwind", Value: "$tags"}}}, countBy("$tags")...)
	cur, err := s.c.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.D{{Key: "orgId", Value: orgID}}}},
		{{Key: "$project", Value: bson.D{{Key: "group", Value: 1}, {Key: "tags", Value: 1}}}},
		{{Key: "$facet", Value: bson.D{{Key: "groups", Value: countBy("$group")}, {Key: "tags", Value: tags}}}},
	})
	if err != nil {
		return nil, err
	}
	var out []ItemFacets
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	res := &ItemFacets{Groups: []Facet{}, Tags: []Facet{}}
	if len(out) == 1 {
		if out[0].Groups != nil {
			res.Groups = out[0].Groups
		}
		if out[0].Tags != nil {
			res.Tags = out[0].Tags
		}
	}
	return res, nil
}

// ---- Audit log ----

type AuditStore struct{ c *mongo.Collection }

func (s *AuditStore) Insert(ctx context.Context, e *models.AuditLog) error {
	if err := requireOrg("audit.Insert", e.OrgID); err != nil {
		return err
	}
	_, err := s.c.InsertOne(ctx, e)
	return mapErr(err)
}

// ForEntity returns an entity's history, newest first.
func (s *AuditStore) ForEntity(ctx context.Context, orgID models.ID, entity string, id models.ID) ([]models.AuditLog, error) {
	if err := requireOrg("audit.ForEntity", orgID); err != nil {
		return nil, err
	}
	return findAll[models.AuditLog](ctx, s.c,
		bson.D{{Key: "orgId", Value: orgID}, {Key: "entity", Value: entity}, {Key: "entityId", Value: id}},
		options.Find().SetSort(bson.D{{Key: "at", Value: -1}}))
}
