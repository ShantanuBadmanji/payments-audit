package services

import (
	"context"
	"errors"
	"strings"
	"time"

	"pams/internal/apperr"
	"pams/internal/authz"
	"pams/internal/db"
	"pams/internal/models"
	"pams/internal/store"
)

const (
	defaultOrgPage = 50
	maxOrgPage     = 200
)

// PlatformService is for platform operators (super admins). They can list
// organizations, suspend and reactivate them, and recover an organization
// whose owner lost access by moving ownership. They never see tenant data
// beyond the user list needed for that recovery.
type PlatformService struct{ admin }

func NewPlatformService(d *db.DB, st *store.Store, cache CacheInvalidator) *PlatformService {
	return &PlatformService{admin{db: d, st: st, cache: cache, now: time.Now}}
}

type OrgSummary struct {
	*models.Org
	OwnerName  string `json:"ownerName"`
	OwnerEmail string `json:"ownerEmail"`
	UserCount  int    `json:"userCount"`
}

type PlatformOrgQuery struct {
	Search string
	Status string
	After  string
	Limit  int
}

type OrgStatusInput struct {
	Status string `json:"status" validate:"required,oneof=active suspended"`
}

func (in *OrgStatusInput) Normalize() { in.Status = strings.ToLower(strings.TrimSpace(in.Status)) }

type PlatformTransferInput struct {
	NewOwnerID string `json:"newOwnerId" validate:"required,objectid"`
}

func (in *PlatformTransferInput) Normalize() {
	in.NewOwnerID = strings.ToLower(strings.TrimSpace(in.NewOwnerID))
}

// ListOrgs returns organizations newest first, with their owner and size.
func (s *PlatformService) ListOrgs(ctx context.Context, q PlatformOrgQuery) (*Page[OrgSummary], error) {
	fields := map[string]string{}
	sq := store.OrgQuery{Search: strings.TrimSpace(q.Search)}
	switch q.Status {
	case "", models.OrgActive, models.OrgSuspended:
		sq.Status = q.Status
	default:
		fields["status"] = "must be one of: active, suspended"
	}
	if q.After != "" {
		c, err := store.ParseTimeCursor(q.After)
		if err != nil {
			fields["after"] = "is not a valid cursor"
		}
		sq.After = c
	}
	if len(fields) > 0 {
		return nil, apperr.Invalid(fields)
	}
	limit := clampLimit(q.Limit, defaultOrgPage, maxOrgPage)
	sq.Limit = limit + 1
	rows, err := s.st.Orgs.List(ctx, sq)
	if err != nil {
		return nil, err
	}
	page := pageOf(rows, limit, func(o models.Org) string { return store.TimeCursor{At: o.CreatedAt, ID: o.ID}.String() })

	orgIDs := make([]models.ID, len(page.Items))
	ownerIDs := make([]models.ID, len(page.Items))
	for i, o := range page.Items {
		orgIDs[i], ownerIDs[i] = o.ID, o.OwnerID
	}
	counts, err := s.st.Users.CountByOrg(ctx, orgIDs)
	if err != nil {
		return nil, err
	}
	owners, err := s.st.Users.PlatformByIDs(ctx, ownerIDs)
	if err != nil {
		return nil, err
	}
	byID := make(map[models.ID]models.User, len(owners))
	for _, u := range owners {
		byID[u.ID] = u
	}
	out := &Page[OrgSummary]{Items: make([]OrgSummary, len(page.Items)), NextCursor: page.NextCursor}
	for i := range page.Items {
		o := &page.Items[i]
		owner := byID[o.OwnerID]
		out.Items[i] = OrgSummary{Org: o, OwnerName: owner.DisplayName, OwnerEmail: owner.Email, UserCount: counts[o.ID]}
	}
	return out, nil
}

// SetStatus suspends or reactivates an organization. Suspension blocks every
// request of its users at once; their sessions resume on reactivation.
func (s *PlatformService) SetStatus(ctx context.Context, p *authz.Principal, orgID models.ID, in OrgStatusInput) (*models.Org, error) {
	var out *models.Org
	err := s.db.WithTxn(ctx, func(ctx context.Context) error {
		cur, err := s.st.Orgs.ByID(ctx, orgID)
		if errors.Is(err, store.ErrNotFound) {
			return errOrgNotFound
		}
		if err != nil {
			return err
		}
		if cur.Status == in.Status {
			out = cur
			return nil
		}
		now := s.now().UTC()
		next := *cur
		next.Status, next.UpdatedAt, next.UpdatedBy = in.Status, now, p.UserID
		if err := s.st.Orgs.Replace(ctx, &next); err != nil {
			return err
		}
		action, summary := models.AuditSuspend, "organization suspended by the platform"
		if in.Status == models.OrgActive {
			action, summary = models.AuditReactivate, "organization reactivated by the platform"
		}
		if err := s.st.Audit.Insert(ctx, platformActor(p, orgID).entry(action, models.EntityOrg, orgID, summary, cur, &next, now)); err != nil {
			return err
		}
		out = &next
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.cache.InvalidateOrg(orgID)
	return out, nil
}

// OrgUsers lists an organization's users, to pick a new owner.
func (s *PlatformService) OrgUsers(ctx context.Context, orgID models.ID) (*Page[UserView], error) {
	org, err := s.st.Orgs.ByID(ctx, orgID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errOrgNotFound
	}
	if err != nil {
		return nil, err
	}
	users, err := s.st.Users.List(ctx, orgID)
	if err != nil {
		return nil, err
	}
	out := &Page[UserView]{Items: make([]UserView, len(users)), Truncated: len(users) == store.MaxOrgUsers}
	for i := range users {
		out.Items[i] = viewOf(&users[i], org)
	}
	return out, nil
}

// TransferOwnership is the recovery path when an owner has lost access.
func (s *PlatformService) TransferOwnership(ctx context.Context, p *authz.Principal, orgID models.ID, in PlatformTransferInput) (*models.Org, error) {
	return s.transferOwnership(ctx, platformActor(p, orgID), orgID, in.NewOwnerID)
}
