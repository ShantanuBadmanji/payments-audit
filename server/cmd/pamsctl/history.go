package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pams/internal/authz"
	"pams/internal/db"
	"pams/internal/models"
	"pams/internal/store"
	"pams/internal/utils"
)

// seedHistory backfills `days` days of settled sales before today, so the
// dashboard and reports have something to show. It is deterministic, and
// inserts in bulk (with a matching audit entry per sale) because going
// through the service one sale at a time would take minutes against Atlas.
func seedHistory(ctx context.Context, d *db.DB, st *store.Store, owner *authz.Principal,
	items []models.Item, customers []models.CustomerRef, days int) (int, error) {
	org, err := st.Orgs.ByID(ctx, owner.OrgID)
	if err != nil {
		return 0, err
	}
	loc, err := utils.LoadTimezone(org.Timezone)
	if err != nil {
		return 0, err
	}
	rng := rand.New(rand.NewPCG(2026, 12))
	today := time.Now().In(loc)
	var txns, audits []any
	for back := days; back >= 1; back-- {
		date := time.Date(today.Year(), today.Month(), today.Day()-back, 0, 0, 0, 0, loc)
		count := 3 + rng.IntN(6)
		if wd := date.Weekday(); wd == time.Saturday || wd == time.Sunday {
			count += 4
		}
		for range count {
			// Opening hours 08:00–20:00, staff settle each order within minutes.
			at := date.Add(time.Duration(8*60+rng.IntN(12*60)) * time.Minute).UTC()
			settled := at.Add(time.Duration(2+rng.IntN(10)) * time.Minute)
			var lines []models.LineItem
			var total int64
			var parts []string
			for _, i := range rng.Perm(len(items))[:1+rng.IntN(3)] {
				it := items[i]
				qty := int64(1 + rng.IntN(3))
				status := models.LineFulfilled
				if rng.IntN(12) == 0 {
					status = models.LineFailed
				}
				lines = append(lines, models.LineItem{
					LineID: bson.NewObjectID(), ItemID: it.ID, Name: it.Name, Price: it.Price,
					Group: it.Group, Tags: append([]string{}, it.Tags...), Quantity: qty,
					FulfillmentStatus: status, UpdatedAt: settled, UpdatedBy: owner.UserID, UpdatedByName: owner.Name,
				})
				total += it.Price * qty
				parts = append(parts, fmt.Sprintf("%s ×%d", it.Name, qty))
			}
			// Most customers pay by UPI.
			method := models.PaymentUPI
			if rng.IntN(100) < 35 {
				method = models.PaymentCash
			}
			t := &models.Transaction{
				ID: bson.NewObjectID(), OrgID: org.ID, Customer: customers[rng.IntN(len(customers))],
				LineItems: lines, Currency: org.Currency, Total: total, PaymentMethod: method, Version: 2,
				CreatedAt: at, CreatedBy: owner.UserID, CreatedByName: owner.Name,
				UpdatedAt: settled, UpdatedBy: owner.UserID, UpdatedByName: owner.Name,
			}
			txns = append(txns, t)
			audits = append(audits, &models.AuditLog{
				ID: bson.NewObjectID(), OrgID: org.ID, ActorID: owner.UserID, ActorName: owner.Name,
				Action: models.AuditCreate, Entity: models.EntityTransaction, EntityID: t.ID, At: at, After: t,
				Summary: fmt.Sprintf("%s: %s (%s), %s by %s", t.Customer.DisplayName, strings.Join(parts, ", "),
					utils.FormatMinor(total, t.Currency), utils.FormatMinor(total, t.Currency), map[string]string{models.PaymentCash: "cash", models.PaymentUPI: "UPI"}[method]),
			})
		}
	}
	if _, err := d.Coll(db.CollTransactions).InsertMany(ctx, txns); err != nil {
		return 0, fmt.Errorf("history: %w", err)
	}
	if _, err := d.Coll(db.CollAuditLogs).InsertMany(ctx, audits); err != nil {
		return 0, fmt.Errorf("history audit: %w", err)
	}
	return len(txns), nil
}

// seedHistoryCmd backfills sales into an existing org (e.g. one seeded
// before history was part of seed-demo), using its own items and customers.
func seedHistoryCmd(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("seed-history", flag.ExitOnError)
	email := fs.String("owner", "", "email of the org's owner (sales are recorded as theirs)")
	days := fs.Int("days", 29, "number of days before today to fill (1-365)")
	_ = fs.Parse(args)
	if *email == "" || *days < 1 || *days > 365 {
		return errors.New("usage: seed-history -owner EMAIL [-days 1-365]")
	}
	return withDB(ctx, func(d *db.DB) error {
		st := store.New(d)
		u, err := st.Users.ByEmailForLogin(ctx, utils.NormalizeEmail(*email))
		if err != nil {
			return fmt.Errorf("owner %s: %w", *email, err)
		}
		if u.OrgID.IsZero() {
			return errors.New("that user belongs to no organization")
		}
		items, err := st.Items.List(ctx, u.OrgID, store.ItemQuery{ListQuery: store.ListQuery{Limit: 200}})
		if err != nil {
			return err
		}
		customers, err := st.Customers.List(ctx, u.OrgID, store.ListQuery{Limit: 50})
		if err != nil {
			return err
		}
		if len(items) == 0 || len(customers) == 0 {
			return errors.New("the org needs at least one item and one customer")
		}
		refs := make([]models.CustomerRef, len(customers))
		for i := range customers {
			refs[i] = customers[i].Ref()
		}
		owner := &authz.Principal{UserID: u.ID, OrgID: u.OrgID, Name: u.DisplayName}
		n, err := seedHistory(ctx, d, st, owner, items, refs, *days)
		if err != nil {
			return err
		}
		fmt.Printf("added %d settled sales over the %d days before today\n", n, *days)
		return nil
	})
}
