package store

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"pams/internal/models"
)

type mongoFindOpt = options.Lister[options.FindOptions]

// ---- Orgs ----

type OrgStore struct{ c *mongo.Collection }

func (s *OrgStore) Insert(ctx context.Context, o *models.Org) error {
	_, err := s.c.InsertOne(ctx, o)
	return mapErr(err)
}

func (s *OrgStore) ByID(ctx context.Context, orgID models.ID) (*models.Org, error) {
	return findOne[models.Org](ctx, s.c, bson.D{{Key: "_id", Value: orgID}})
}

func (s *OrgStore) Replace(ctx context.Context, o *models.Org) error {
	res, err := s.c.ReplaceOne(ctx, bson.D{{Key: "_id", Value: o.ID}}, o)
	if err != nil {
		return mapErr(err)
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// OrgQuery filters the platform's organization list.
type OrgQuery struct {
	Search string // case-insensitive part of the name
	Status string // empty means any
	After  *TimeCursor
	Limit  int
}

// List returns organizations newest first. It is for platform admins only:
// the one deliberate listing across tenants.
func (s *OrgStore) List(ctx context.Context, q OrgQuery) ([]models.Org, error) {
	f := bson.D{}
	if q.Search != "" {
		f = append(f, bson.E{Key: "name", Value: bson.Regex{Pattern: regexp.QuoteMeta(q.Search), Options: "i"}})
	}
	if q.Status != "" {
		f = append(f, bson.E{Key: "status", Value: q.Status})
	}
	if q.After != nil {
		f = append(f, olderThan("createdAt", q.After))
	}
	return findAll[models.Org](ctx, s.c, f, newestFirst("createdAt", q.Limit))
}

// ---- Users ----

type UserStore struct{ c *mongo.Collection }

func (s *UserStore) Insert(ctx context.Context, u *models.User) error {
	if u.RoleIDs == nil {
		u.RoleIDs = []models.ID{}
	}
	_, err := s.c.InsertOne(ctx, u)
	return mapErr(err)
}

// ByEmailForLogin is the one deliberate cross-tenant lookup: login takes only
// an email, and emails are unique platform-wide.
func (s *UserStore) ByEmailForLogin(ctx context.Context, email string) (*models.User, error) {
	return findOne[models.User](ctx, s.c, bson.D{{Key: "email", Value: email}})
}

func (s *UserStore) ByID(ctx context.Context, orgID, id models.ID) (*models.User, error) {
	if orgID.IsZero() {
		return nil, fmt.Errorf("users.ByID: empty orgId")
	}
	return findOne[models.User](ctx, s.c, bson.D{{Key: "_id", Value: id}, {Key: "orgId", Value: orgID}})
}

// ByIDs loads users of the org; ids from other orgs are ignored.
func (s *UserStore) ByIDs(ctx context.Context, orgID models.ID, ids []models.ID) ([]models.User, error) {
	if err := requireOrg("users.ByIDs", orgID); err != nil {
		return nil, err
	}
	return findAll[models.User](ctx, s.c, bson.D{{Key: "orgId", Value: orgID}, {Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}})
}

// MaxOrgUsers bounds the users list; staff lists are small.
const MaxOrgUsers = 1000

// List returns the org's users, sorted by name.
func (s *UserStore) List(ctx context.Context, orgID models.ID) ([]models.User, error) {
	if err := requireOrg("users.List", orgID); err != nil {
		return nil, err
	}
	users, err := findAll[models.User](ctx, s.c, bson.D{{Key: "orgId", Value: orgID}},
		options.Find().SetLimit(MaxOrgUsers).SetSort(bson.D{{Key: "displayName", Value: 1}}))
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(users, func(a, b models.User) int {
		return strings.Compare(strings.ToLower(a.DisplayName), strings.ToLower(b.DisplayName))
	})
	return users, nil
}

func (s *UserStore) Replace(ctx context.Context, orgID models.ID, u *models.User) error {
	if err := requireOrg("users.Replace", orgID); err != nil {
		return err
	}
	if u.OrgID != orgID {
		return fmt.Errorf("users.Replace: user belongs to another org")
	}
	return replaceInOrg(ctx, s.c, orgID, u.ID, u)
}

// CountByRole returns how many of the org's users hold each role.
func (s *UserStore) CountByRole(ctx context.Context, orgID models.ID) (map[models.ID]int, error) {
	if err := requireOrg("users.CountByRole", orgID); err != nil {
		return nil, err
	}
	cur, err := s.c.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.D{{Key: "orgId", Value: orgID}}}},
		{{Key: "$unwind", Value: "$roleIds"}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$roleIds"}, {Key: "n", Value: bson.D{{Key: "$sum", Value: 1}}}}}},
	})
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID models.ID `bson:"_id"`
		N  int       `bson:"n"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make(map[models.ID]int, len(rows))
	for _, r := range rows {
		out[r.ID] = r.N
	}
	return out, nil
}

// CountByOrg returns how many users each of the given orgs has (platform
// view; disabled users included).
func (s *UserStore) CountByOrg(ctx context.Context, orgIDs []models.ID) (map[models.ID]int, error) {
	cur, err := s.c.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.D{{Key: "orgId", Value: bson.D{{Key: "$in", Value: orgIDs}}}}}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$orgId"}, {Key: "n", Value: bson.D{{Key: "$sum", Value: 1}}}}}},
	})
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID models.ID `bson:"_id"`
		N  int       `bson:"n"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make(map[models.ID]int, len(rows))
	for _, r := range rows {
		out[r.ID] = r.N
	}
	return out, nil
}

// PlatformByIDs loads users of any org by id. It is for platform admins
// only (e.g. to show each organization's owner).
func (s *UserStore) PlatformByIDs(ctx context.Context, ids []models.ID) ([]models.User, error) {
	return findAll[models.User](ctx, s.c, bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}})
}

// SuperAdminByID loads a platform super admin (who has no org).
func (s *UserStore) SuperAdminByID(ctx context.Context, id models.ID) (*models.User, error) {
	return findOne[models.User](ctx, s.c, bson.D{
		{Key: "_id", Value: id},
		{Key: "superAdmin", Value: true},
		{Key: "orgId", Value: bson.D{{Key: "$exists", Value: false}}},
	})
}

// ---- Roles ----

type RoleStore struct{ c *mongo.Collection }

func (s *RoleStore) InsertMany(ctx context.Context, orgID models.ID, roles []models.Role) error {
	docs := make([]any, len(roles))
	for i := range roles {
		if roles[i].OrgID != orgID {
			return fmt.Errorf("roles.InsertMany: role %q belongs to another org", roles[i].Name)
		}
		docs[i] = roles[i]
	}
	_, err := s.c.InsertMany(ctx, docs)
	return mapErr(err)
}

func (s *RoleStore) ByIDs(ctx context.Context, orgID models.ID, ids []models.ID) ([]models.Role, error) {
	if len(ids) == 0 {
		return []models.Role{}, nil
	}
	return findAll[models.Role](ctx, s.c, bson.D{
		{Key: "orgId", Value: orgID},
		{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}},
	})
}

func (s *RoleStore) ByName(ctx context.Context, orgID models.ID, name string) (*models.Role, error) {
	return findOne[models.Role](ctx, s.c, bson.D{{Key: "orgId", Value: orgID}, {Key: "name", Value: name}})
}

// ByNameFold finds a role by name ignoring case and accents, so "admin"
// can't sit next to "Admin".
func (s *RoleStore) ByNameFold(ctx context.Context, orgID models.ID, name string) (*models.Role, error) {
	if err := requireOrg("roles.ByNameFold", orgID); err != nil {
		return nil, err
	}
	var out models.Role
	err := s.c.FindOne(ctx, bson.D{{Key: "orgId", Value: orgID}, {Key: "name", Value: name}},
		options.FindOne().SetCollation(&options.Collation{Locale: "en", Strength: 1})).Decode(&out)
	if err != nil {
		return nil, mapErr(err)
	}
	return &out, nil
}

func (s *RoleStore) ByID(ctx context.Context, orgID, id models.ID) (*models.Role, error) {
	if err := requireOrg("roles.ByID", orgID); err != nil {
		return nil, err
	}
	return findOne[models.Role](ctx, s.c, bson.D{{Key: "_id", Value: id}, {Key: "orgId", Value: orgID}})
}

// List returns every role of the org.
func (s *RoleStore) List(ctx context.Context, orgID models.ID) ([]models.Role, error) {
	if err := requireOrg("roles.List", orgID); err != nil {
		return nil, err
	}
	return findAll[models.Role](ctx, s.c, bson.D{{Key: "orgId", Value: orgID}})
}

func (s *RoleStore) Insert(ctx context.Context, r *models.Role) error {
	if err := requireOrg("roles.Insert", r.OrgID); err != nil {
		return err
	}
	_, err := s.c.InsertOne(ctx, r)
	return mapErr(err)
}

func (s *RoleStore) Replace(ctx context.Context, orgID models.ID, r *models.Role) error {
	if err := requireOrg("roles.Replace", orgID); err != nil {
		return err
	}
	if r.OrgID != orgID {
		return fmt.Errorf("roles.Replace: role belongs to another org")
	}
	return replaceInOrg(ctx, s.c, orgID, r.ID, r)
}

func (s *RoleStore) Delete(ctx context.Context, orgID, id models.ID) error {
	if err := requireOrg("roles.Delete", orgID); err != nil {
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

// ---- Sessions ----

// SessionStore lookups are keyed by session ID or token hash, which are
// unguessable and bound to one user; the resolver then checks the org.
type SessionStore struct{ c *mongo.Collection }

func (s *SessionStore) Insert(ctx context.Context, sess *models.Session) error {
	_, err := s.c.InsertOne(ctx, sess)
	return mapErr(err)
}

func (s *SessionStore) ByID(ctx context.Context, id models.ID) (*models.Session, error) {
	return findOne[models.Session](ctx, s.c, bson.D{{Key: "_id", Value: id}})
}

func (s *SessionStore) ByTokenHash(ctx context.Context, hash string) (*models.Session, error) {
	return findOne[models.Session](ctx, s.c, bson.D{{Key: "tokenHash", Value: hash}})
}

func (s *SessionStore) ByPrevTokenHash(ctx context.Context, hash string) (*models.Session, error) {
	return findOne[models.Session](ctx, s.c, bson.D{{Key: "prevTokenHash", Value: hash}})
}

// Rotate swaps the session's token hash only if it still equals oldHash, so
// two concurrent refreshes with the same token cannot both succeed.
func (s *SessionStore) Rotate(ctx context.Context, id models.ID, oldHash, newHash string, expiresAt, now time.Time) (bool, error) {
	res, err := s.c.UpdateOne(ctx,
		bson.D{{Key: "_id", Value: id}, {Key: "tokenHash", Value: oldHash}},
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "tokenHash", Value: newHash},
			{Key: "prevTokenHash", Value: oldHash},
			{Key: "rotatedAt", Value: now},
			{Key: "expiresAt", Value: expiresAt},
		}}})
	if err != nil {
		return false, mapErr(err)
	}
	return res.ModifiedCount == 1, nil
}

func (s *SessionStore) Delete(ctx context.Context, id models.ID) error {
	_, err := s.c.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}})
	return err
}

// DeleteByUser revokes every session of a user (disable, password reset).
func (s *SessionStore) DeleteByUser(ctx context.Context, userID models.ID) error {
	_, err := s.c.DeleteMany(ctx, bson.D{{Key: "userId", Value: userID}})
	return err
}

// DeleteOthers revokes every session of a user except keep (the one that
// just changed the password).
func (s *SessionStore) DeleteOthers(ctx context.Context, userID, keep models.ID) ([]models.ID, error) {
	f := bson.D{{Key: "userId", Value: userID}, {Key: "_id", Value: bson.D{{Key: "$ne", Value: keep}}}}
	rows, err := findAll[struct {
		ID models.ID `bson:"_id"`
	}](ctx, s.c, f, options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	if _, err := s.c.DeleteMany(ctx, f); err != nil {
		return nil, err
	}
	ids := make([]models.ID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids, nil
}

// ---- authz.Loader adapter ----

// AuthzLoader adapts the store to the authz.Loader interface.
type AuthzLoader struct{ S *Store }

func (l AuthzLoader) Session(ctx context.Context, id models.ID) (*models.Session, error) {
	return l.S.Sessions.ByID(ctx, id)
}

func (l AuthzLoader) User(ctx context.Context, orgID, id models.ID) (*models.User, error) {
	return l.S.Users.ByID(ctx, orgID, id)
}

func (l AuthzLoader) SuperAdmin(ctx context.Context, id models.ID) (*models.User, error) {
	return l.S.Users.SuperAdminByID(ctx, id)
}

func (l AuthzLoader) Org(ctx context.Context, id models.ID) (*models.Org, error) {
	return l.S.Orgs.ByID(ctx, id)
}

func (l AuthzLoader) Roles(ctx context.Context, orgID models.ID, ids []models.ID) ([]models.Role, error) {
	return l.S.Roles.ByIDs(ctx, orgID, ids)
}
