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
	defaultItemPage = 200
	maxItemPage     = 500
	// MaxPrice is the largest price in minor units (1e11: a billion dollars,
	// far below JavaScript's safe-integer limit).
	MaxPrice = 100_000_000_000
)

var errItemNotFound = apperr.NotFound("item not found")

type ItemService struct{ catalog }

func NewItemService(d *db.DB, st *store.Store) *ItemService {
	return &ItemService{catalog{db: d, st: st, now: time.Now}}
}

// ItemInput creates an item. The slug is always derived from the name, so
// "Espresso" and "espresso!" are the same item name.
type ItemInput struct {
	Name  string   `json:"name" validate:"required,max=100"`
	Price *int64   `json:"price" validate:"required,gte=0,lte=100000000000"`
	Group string   `json:"group" validate:"required,slug,max=40"`
	Tags  []string `json:"tags" validate:"max=20,dive,max=40"`
}

func (in *ItemInput) Normalize() {
	in.Name = utils.CollapseSpaces(in.Name)
	in.Group = normalizeKebabInput(in.Group)
	in.Tags = utils.NormalizeTags(in.Tags)
}

// ItemPatch updates an item; nil fields are left unchanged.
type ItemPatch struct {
	Name  *string   `json:"name" validate:"omitnil,min=1,max=100"`
	Price *int64    `json:"price" validate:"omitnil,gte=0,lte=100000000000"`
	Group *string   `json:"group" validate:"omitnil,slug,max=40"`
	Tags  *[]string `json:"tags" validate:"omitnil,max=20,dive,max=40"`
}

func (in *ItemPatch) Normalize() {
	if in.Name != nil {
		*in.Name = utils.CollapseSpaces(*in.Name)
	}
	if in.Group != nil {
		*in.Group = normalizeKebabInput(*in.Group)
	}
	if in.Tags != nil {
		*in.Tags = utils.NormalizeTags(*in.Tags)
	}
}

type ItemQuery struct {
	Search string
	Group  string
	Tag    string
	After  string
	Limit  int
}

func (s *ItemService) List(ctx context.Context, orgID models.ID, q ItemQuery) (*Page[models.Item], error) {
	limit := clampLimit(q.Limit, defaultItemPage, maxItemPage)
	rows, err := s.st.Items.List(ctx, orgID, store.ItemQuery{
		ListQuery: store.ListQuery{Tokens: utils.SearchTokens(q.Search), After: q.After, Limit: limit + 1},
		Group:     utils.Kebab(q.Group),
		Tag:       utils.Kebab(q.Tag),
	})
	if err != nil {
		return nil, err
	}
	return pageOf(rows, limit, func(it models.Item) string { return it.Slug }), nil
}

func (s *ItemService) Facets(ctx context.Context, orgID models.ID) (*store.ItemFacets, error) {
	return s.st.Items.Facets(ctx, orgID)
}

func (s *ItemService) Get(ctx context.Context, orgID, id models.ID) (*models.Item, error) {
	it, err := s.st.Items.ByID(ctx, orgID, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errItemNotFound
	}
	return it, err
}

func (s *ItemService) Create(ctx context.Context, p *authz.Principal, in ItemInput) (*models.Item, error) {
	slug := utils.TruncateSlug(utils.Kebab(in.Name), utils.MaxSlugLen)
	if slug == "" {
		return nil, errNoLettersOrDigits("name")
	}
	now := s.now().UTC()
	it := &models.Item{
		ID: bson.NewObjectID(), OrgID: p.OrgID, Name: in.Name, Slug: slug,
		Price: *in.Price, Group: in.Group, Tags: in.Tags,
		CreatedAt: now, CreatedBy: p.UserID, UpdatedAt: now, UpdatedBy: p.UserID,
	}
	err := s.db.WithTxn(ctx, func(ctx context.Context) error {
		if err := s.st.Items.Insert(ctx, it); err != nil {
			return err
		}
		return s.st.Audit.Insert(ctx, s.auditEntry(p, models.AuditCreate, models.EntityItem, it.ID, it.Name, nil, it, now))
	})
	if errors.Is(err, store.ErrDuplicate) {
		return nil, s.nameConflict(ctx, p.OrgID, slug)
	}
	if err != nil {
		return nil, err
	}
	return it, nil
}

func (s *ItemService) Update(ctx context.Context, p *authz.Principal, id models.ID, in ItemPatch) (*models.Item, error) {
	var out *models.Item
	var triedSlug string
	err := s.db.WithTxn(ctx, func(ctx context.Context) error {
		cur, err := s.st.Items.ByID(ctx, p.OrgID, id)
		if errors.Is(err, store.ErrNotFound) {
			return errItemNotFound
		}
		if err != nil {
			return err
		}
		next := *cur
		if in.Name != nil {
			next.Name = *in.Name
			if next.Slug = utils.TruncateSlug(utils.Kebab(next.Name), utils.MaxSlugLen); next.Slug == "" {
				return errNoLettersOrDigits("name")
			}
		}
		if in.Price != nil {
			next.Price = *in.Price
		}
		if in.Group != nil {
			next.Group = *in.Group
		}
		if in.Tags != nil {
			next.Tags = *in.Tags
		}
		if next.Name == cur.Name && next.Price == cur.Price && next.Group == cur.Group && slices.Equal(next.Tags, cur.Tags) {
			out = cur
			return nil
		}
		now := s.now().UTC()
		next.UpdatedAt, next.UpdatedBy = now, p.UserID
		triedSlug = next.Slug
		if err := s.st.Items.Replace(ctx, p.OrgID, &next); err != nil {
			return err
		}
		if err := s.st.Audit.Insert(ctx, s.auditEntry(p, models.AuditUpdate, models.EntityItem, id, next.Name, cur, &next, now)); err != nil {
			return err
		}
		out = &next
		return nil
	})
	if errors.Is(err, store.ErrDuplicate) {
		return nil, s.nameConflict(ctx, p.OrgID, triedSlug)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Delete removes an item for good. Past transactions keep their own copy of
// the item, and the audit log keeps the deleted document.
func (s *ItemService) Delete(ctx context.Context, p *authz.Principal, id models.ID) error {
	return s.db.WithTxn(ctx, func(ctx context.Context) error {
		cur, err := s.st.Items.ByID(ctx, p.OrgID, id)
		if errors.Is(err, store.ErrNotFound) {
			return errItemNotFound
		}
		if err != nil {
			return err
		}
		if err := s.st.Items.Delete(ctx, p.OrgID, id); err != nil {
			return err
		}
		return s.st.Audit.Insert(ctx, s.auditEntry(p, models.AuditDelete, models.EntityItem, id, cur.Name, cur, nil, s.now().UTC()))
	})
}

func (s *ItemService) nameConflict(ctx context.Context, orgID models.ID, slug string) error {
	e := apperr.Conflict("an item with this name already exists").WithField("name", "matches an existing item")
	if other, err := s.st.Items.BySlug(ctx, orgID, slug); err == nil {
		e.WithField("name", "matches an existing item: "+other.Name)
	}
	return e
}
