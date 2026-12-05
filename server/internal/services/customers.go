package services

import (
	"context"
	"errors"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/apperr"
	"pams/internal/authz"
	"pams/internal/db"
	"pams/internal/models"
	"pams/internal/store"
	"pams/internal/utils"
)

const (
	defaultCustomerPage  = 50
	maxCustomerPage      = 100
	defaultSearchResults = 20
	// slugAttempts bounds retries when an auto-picked slug is taken by a
	// concurrent insert between choosing it and writing it.
	slugAttempts = 5
)

var errCustomerNotFound = apperr.NotFound("customer not found")

type CustomerService struct{ catalog }

func NewCustomerService(d *db.DB, st *store.Store) *CustomerService {
	return &CustomerService{catalog{db: d, st: st, now: time.Now}}
}

// CustomerInput creates a customer. Slug is optional: when omitted the
// server derives one from the name and appends -2, -3... if it is taken
// (counter quick-add); when given it must be free or the request fails
// with 409 and a suggestion.
type CustomerInput struct {
	DisplayName    string   `json:"displayName" validate:"required,max=100"`
	Slug           string   `json:"slug" validate:"omitempty,slug,max=120"`
	Tags           []string `json:"tags" validate:"max=20,dive,max=40"`
	AssociationIDs []string `json:"associationIds" validate:"max=10,dive,objectid"`
}

func (in *CustomerInput) Normalize() {
	in.DisplayName = utils.CollapseSpaces(in.DisplayName)
	in.Slug = normalizeKebabInput(in.Slug)
	in.Tags = utils.NormalizeTags(in.Tags)
	in.AssociationIDs = normalizeIDs(in.AssociationIDs)
}

// CustomerPatch updates a customer; nil fields are left unchanged. When the
// name changes and no slug is given, the slug is re-derived from the name.
type CustomerPatch struct {
	DisplayName    *string   `json:"displayName" validate:"omitnil,min=1,max=100"`
	Slug           *string   `json:"slug" validate:"omitnil,slug,max=120"`
	Tags           *[]string `json:"tags" validate:"omitnil,max=20,dive,max=40"`
	AssociationIDs *[]string `json:"associationIds" validate:"omitnil,max=10,dive,objectid"`
}

func (in *CustomerPatch) Normalize() {
	if in.DisplayName != nil {
		*in.DisplayName = utils.CollapseSpaces(*in.DisplayName)
	}
	if in.Slug != nil {
		*in.Slug = normalizeKebabInput(*in.Slug)
	}
	if in.Tags != nil {
		*in.Tags = utils.NormalizeTags(*in.Tags)
	}
	if in.AssociationIDs != nil {
		*in.AssociationIDs = normalizeIDs(*in.AssociationIDs)
	}
}

type CustomerQuery struct {
	Search string
	After  string
	Limit  int
}

// List pages through customers by slug or, with a search, returns direct
// name/slug matches first and then customers associated with a match
// (so "bob" also finds "Alice Smith (assoc of Bob Smith)").
func (s *CustomerService) List(ctx context.Context, orgID models.ID, q CustomerQuery) (*Page[models.Customer], error) {
	tokens := utils.SearchTokens(q.Search)
	if len(tokens) == 0 {
		limit := clampLimit(q.Limit, defaultCustomerPage, maxCustomerPage)
		rows, err := s.st.Customers.List(ctx, orgID, store.ListQuery{After: q.After, Limit: limit + 1})
		if err != nil {
			return nil, err
		}
		return pageOf(rows, limit, func(c models.Customer) string { return c.Slug }), nil
	}

	limit := clampLimit(q.Limit, defaultSearchResults, maxCustomerPage)
	rows, err := s.st.Customers.List(ctx, orgID, store.ListQuery{Tokens: tokens, Limit: limit + 1})
	if err != nil {
		return nil, err
	}
	if len(rows) > limit {
		return &Page[models.Customer]{Items: rows[:limit], Truncated: true}, nil
	}
	exclude := make([]models.ID, len(rows))
	for i := range rows {
		exclude[i] = rows[i].ID
	}
	room := limit - len(rows)
	assoc, err := s.st.Customers.ByAssociation(ctx, orgID, tokens, exclude, room+1)
	if err != nil {
		return nil, err
	}
	page := &Page[models.Customer]{}
	if len(assoc) > room {
		assoc, page.Truncated = assoc[:room], true
	}
	page.Items = append(rows, assoc...)
	return page, nil
}

func (s *CustomerService) Get(ctx context.Context, orgID, id models.ID) (*models.Customer, error) {
	c, err := s.st.Customers.ByID(ctx, orgID, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errCustomerNotFound
	}
	return c, err
}

func (s *CustomerService) Create(ctx context.Context, p *authz.Principal, in CustomerInput) (*models.Customer, error) {
	nameKey := utils.Kebab(in.DisplayName)
	explicit := in.Slug != ""
	if nameKey == "" && !explicit {
		return nil, errNoLettersOrDigits("displayName")
	}
	assoc, err := s.associationSnapshots(ctx, p.OrgID, models.ID{}, in.AssociationIDs)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	c := &models.Customer{
		ID: bson.NewObjectID(), OrgID: p.OrgID, DisplayName: in.DisplayName, NameKey: nameKey,
		Associations: assoc, Tags: in.Tags,
		CreatedAt: now, CreatedBy: p.UserID, UpdatedAt: now, UpdatedBy: p.UserID,
	}
	base := utils.TruncateSlug(nameKey, utils.MaxSlugBase)
	for range slugAttempts {
		if explicit {
			c.Slug = in.Slug
		} else if c.Slug, err = s.freeSlug(ctx, p.OrgID, base, ""); err != nil {
			return nil, err
		}
		err = s.db.WithTxn(ctx, func(ctx context.Context) error {
			if err := s.st.Customers.Insert(ctx, c); err != nil {
				return err
			}
			return s.st.Audit.Insert(ctx, s.auditEntry(p, models.AuditCreate, models.EntityCustomer, c.ID, c.DisplayName, nil, c, now))
		})
		switch {
		case err == nil:
			return c, nil
		case !errors.Is(err, store.ErrDuplicate):
			return nil, err
		case explicit:
			return nil, s.slugConflict(ctx, p.OrgID, c.Slug, "")
		}
		// An auto-picked slug was taken concurrently: pick again.
	}
	return nil, apperr.Conflict("could not pick a unique slug, please try again")
}

func (s *CustomerService) Update(ctx context.Context, p *authz.Principal, id models.ID, in CustomerPatch) (*models.Customer, error) {
	var (
		out       *models.Customer
		triedSlug string
		ownSlug   string
	)
	err := s.db.WithTxn(ctx, func(ctx context.Context) error {
		cur, err := s.st.Customers.ByID(ctx, p.OrgID, id)
		if errors.Is(err, store.ErrNotFound) {
			return errCustomerNotFound
		}
		if err != nil {
			return err
		}
		ownSlug = cur.Slug
		next := *cur
		if in.DisplayName != nil {
			next.DisplayName = *in.DisplayName
			next.NameKey = utils.Kebab(next.DisplayName)
		}
		switch {
		case in.Slug != nil:
			next.Slug = *in.Slug
		case next.NameKey != cur.NameKey:
			// Re-derive only when the words changed, so fixing capitalization
			// or spacing keeps a hand-edited slug.
			if next.NameKey == "" {
				return errNoLettersOrDigits("displayName")
			}
			next.Slug = utils.TruncateSlug(next.NameKey, utils.MaxSlugBase)
		}
		if in.Tags != nil {
			next.Tags = *in.Tags
		}
		if in.AssociationIDs != nil {
			if next.Associations, err = s.associationSnapshots(ctx, p.OrgID, id, *in.AssociationIDs); err != nil {
				return err
			}
		}
		if customerUnchanged(cur, &next) {
			out = cur
			return nil
		}

		now := s.now().UTC()
		next.UpdatedAt, next.UpdatedBy = now, p.UserID
		triedSlug = next.Slug
		if err := s.st.Customers.Replace(ctx, p.OrgID, &next); err != nil {
			return err
		}
		if next.DisplayName != cur.DisplayName || next.Slug != cur.Slug {
			if err := s.st.Customers.RefreshAssociationSnapshots(ctx, p.OrgID, next.Ref()); err != nil {
				return err
			}
		}
		if err := s.st.Audit.Insert(ctx, s.auditEntry(p, models.AuditUpdate, models.EntityCustomer, id, next.DisplayName, cur, &next, now)); err != nil {
			return err
		}
		out = &next
		return nil
	})
	if errors.Is(err, store.ErrDuplicate) {
		return nil, s.slugConflict(ctx, p.OrgID, triedSlug, ownSlug)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

func customerUnchanged(a, b *models.Customer) bool {
	return a.DisplayName == b.DisplayName && a.Slug == b.Slug &&
		slices.Equal(a.Tags, b.Tags) && slices.Equal(a.Associations, b.Associations)
}

// associationSnapshots resolves association ids (in input order) to
// snapshots of customers in the same org.
func (s *CustomerService) associationSnapshots(ctx context.Context, orgID, self models.ID, hexIDs []string) ([]models.CustomerRef, error) {
	refs := make([]models.CustomerRef, 0, len(hexIDs))
	if len(hexIDs) == 0 {
		return refs, nil
	}
	ids := make([]models.ID, len(hexIDs))
	for i, h := range hexIDs {
		id, err := bson.ObjectIDFromHex(h)
		if err != nil {
			return nil, apperr.Invalid(map[string]string{"associationIds": "must contain valid ids"})
		}
		if id == self {
			return nil, apperr.Invalid(map[string]string{"associationIds": "a customer cannot be associated with itself"})
		}
		ids[i] = id
	}
	found, err := s.st.Customers.ByIDs(ctx, orgID, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[models.ID]*models.Customer, len(found))
	for i := range found {
		byID[found[i].ID] = &found[i]
	}
	for _, id := range ids {
		c, ok := byID[id]
		if !ok {
			return nil, apperr.Invalid(map[string]string{"associationIds": "contains a customer that does not exist"})
		}
		refs = append(refs, c.Ref())
	}
	return refs, nil
}

// freeSlug picks base or the first free base-N. ownSlug (the slug of the
// customer being edited) counts as free.
func (s *CustomerService) freeSlug(ctx context.Context, orgID models.ID, base, ownSlug string) (string, error) {
	taken, err := s.st.Customers.SlugsLike(ctx, orgID, base)
	if err != nil {
		return "", err
	}
	if ownSlug != "" {
		taken = slices.DeleteFunc(taken, func(t string) bool { return t == ownSlug })
	}
	return utils.NextSlug(base, taken), nil
}

// slugConflict builds the 409 for a taken slug: who has it, and a free
// alternative the UI can offer.
func (s *CustomerService) slugConflict(ctx context.Context, orgID models.ID, slug, ownSlug string) error {
	e := apperr.Conflict("this slug is already in use").WithField("slug", "is already in use")
	if other, err := s.st.Customers.BySlug(ctx, orgID, slug); err == nil {
		e.WithField("slug", "is already used by "+other.DisplayName)
	}
	if next, err := s.freeSlug(ctx, orgID, utils.TruncateSlug(slug, utils.MaxSlugBase), ownSlug); err == nil && next != slug {
		e.WithDetail("suggestion", next)
	}
	return e
}
