package services

import (
	"context"
	"errors"
	"strings"
	"time"

	"pams/internal/apperr"
	"pams/internal/auth"
	"pams/internal/authz"
	"pams/internal/db"
	"pams/internal/models"
	"pams/internal/store"
	"pams/internal/utils"
)

// OrgService reads and changes the caller's organization settings.
type OrgService struct{ admin }

func NewOrgService(d *db.DB, st *store.Store, cache CacheInvalidator) *OrgService {
	return &OrgService{admin{db: d, st: st, cache: cache, now: time.Now}}
}

// OrgPatch changes org settings; nil fields are left unchanged. Changing the
// currency doesn't convert anything: existing item prices are then read in
// the new currency, and past transactions keep the currency they were sold in.
type OrgPatch struct {
	Name     *string `json:"name" validate:"omitnil,min=2,max=100"`
	Currency *string `json:"currency" validate:"omitnil,currency"`
	Timezone *string `json:"timezone" validate:"omitnil,iana_tz"`
}

func (in *OrgPatch) Normalize() {
	if in.Name != nil {
		*in.Name = utils.CollapseSpaces(*in.Name)
	}
	if in.Currency != nil {
		*in.Currency = strings.ToUpper(strings.TrimSpace(*in.Currency))
	}
	if in.Timezone != nil {
		*in.Timezone = strings.TrimSpace(*in.Timezone)
	}
}

// TransferInput hands the org to another user; the owner confirms with
// their password.
type TransferInput struct {
	NewOwnerID string `json:"newOwnerId" validate:"required,objectid"`
	Password   string `json:"password" validate:"required,max=72"`
}

func (in *TransferInput) Normalize() {
	in.NewOwnerID = strings.ToLower(strings.TrimSpace(in.NewOwnerID))
}

func (s *OrgService) Get(ctx context.Context, orgID models.ID) (*models.Org, error) {
	return s.st.Orgs.ByID(ctx, orgID)
}

func (s *OrgService) Update(ctx context.Context, p *authz.Principal, in OrgPatch) (*models.Org, error) {
	var out *models.Org
	err := s.db.WithTxn(ctx, func(ctx context.Context) error {
		cur, err := s.st.Orgs.ByID(ctx, p.OrgID)
		if err != nil {
			return err
		}
		next := *cur
		var parts []string
		change := func(label string, field *string, v *string) {
			if v != nil && *v != *field {
				parts = append(parts, label+" "+*field+" → "+*v)
				*field = *v
			}
		}
		change("name", &next.Name, in.Name)
		change("currency", &next.Currency, in.Currency)
		change("timezone", &next.Timezone, in.Timezone)
		if len(parts) == 0 {
			out = cur
			return nil
		}
		now := s.now().UTC()
		next.UpdatedAt, next.UpdatedBy = now, p.UserID
		if err := s.st.Orgs.Replace(ctx, &next); err != nil {
			return err
		}
		if err := s.st.Audit.Insert(ctx, tenantActor(p).entry(models.AuditUpdate, models.EntityOrg, p.OrgID,
			"settings: "+strings.Join(parts, "; "), cur, &next, now)); err != nil {
			return err
		}
		out = &next
		return nil
	})
	return out, err
}

// TransferOwnership is for the owner only, who confirms with their password.
func (s *OrgService) TransferOwnership(ctx context.Context, p *authz.Principal, in TransferInput) (*models.Org, error) {
	if !p.IsOwner {
		return nil, apperr.Forbidden("only the owner can transfer ownership")
	}
	owner, err := s.st.Users.ByID(ctx, p.OrgID, p.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errUserNotFound
	}
	if err != nil {
		return nil, err
	}
	if !auth.CheckPassword(owner.PasswordHash, in.Password) {
		return nil, apperr.Invalid(map[string]string{"password": "is incorrect"})
	}
	return s.transferOwnership(ctx, tenantActor(p), p.OrgID, in.NewOwnerID)
}
