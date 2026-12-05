package store

import (
	"context"
	"fmt"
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

// DeleteByUser revokes every session of a user (disable, password change).
func (s *SessionStore) DeleteByUser(ctx context.Context, userID models.ID) error {
	_, err := s.c.DeleteMany(ctx, bson.D{{Key: "userId", Value: userID}})
	return err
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
