// Command pamsctl is the operator CLI: index setup, platform super admin
// creation and demo data seeding. It talks to MongoDB directly and is never
// exposed over HTTP.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/joho/godotenv"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"golang.org/x/term"

	"pams/internal/auth"
	"pams/internal/authz"
	"pams/internal/db"
	"pams/internal/models"
	"pams/internal/services"
	"pams/internal/store"
	"pams/internal/utils"
)

const usage = `pamsctl <command> [flags]

Commands:
  ensure-indexes                      create collections and indexes
  create-superadmin -email E -name N  create a platform super admin
  upgrade                             bring existing data up to date after an update (runs sync-roles, fills in derived fields)
  sync-roles                          bring every org's system roles up to date (permissions, descriptions, new presets)
  seed-demo                           create a demo org with one user per system role
  seed-history -owner EMAIL [-days N] backfill N days (default 29) of settled sales into an org
  purge-test-dbs                      empty leftover pams_test_* / pams_e2e_* databases

Environment: MONGODB_URI (required), MONGODB_DB (default "pams").
Passwords are read from PAMS_PASSWORD or prompted for.
`

func main() {
	_ = godotenv.Load()
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	var err error
	switch os.Args[1] {
	case "ensure-indexes":
		err = withDB(ctx, func(*db.DB) error { fmt.Println("collections and indexes are up to date"); return nil })
	case "create-superadmin":
		err = createSuperAdmin(ctx, os.Args[2:])
	case "upgrade":
		// Runs on every container start (see the Dockerfile), during a
		// deploy while the old version is still serving. Every step must therefore be additive
		// (the old code ignores unknown fields and permissions) and safe to
		// rerun. Removing or renaming a field takes two deploys: first stop
		// using it, then clean it up.
		err = withDB(ctx, func(d *db.DB) error {
			if err := syncRoles(ctx, d); err != nil {
				return err
			}
			return splitCredit(ctx, d)
		})
	case "sync-roles":
		err = withDB(ctx, func(d *db.DB) error { return syncRoles(ctx, d) })
	case "seed-demo":
		err = seedDemo(ctx, os.Args[2:])
	case "seed-history":
		err = seedHistoryCmd(ctx, os.Args[2:])
	case "purge-test-dbs":
		err = withDB(ctx, func(d *db.DB) error {
			purged, err := db.PurgeThrowawayDBs(ctx, d.Client)
			fmt.Printf("purged %d database(s): %v\n", len(purged), purged)
			return err
		})
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func withDB(ctx context.Context, fn func(*db.DB) error) error {
	uri := os.Getenv("MONGODB_URI")
	if uri == "" {
		return errors.New("MONGODB_URI is not set")
	}
	name := os.Getenv("MONGODB_DB")
	if name == "" {
		name = "pams"
	}
	d, err := db.Connect(ctx, uri, name)
	if err != nil {
		return err
	}
	defer d.Close(context.Background())
	if err := d.EnsureIndexes(ctx); err != nil {
		return err
	}
	return fn(d)
}

func createSuperAdmin(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("create-superadmin", flag.ExitOnError)
	email := fs.String("email", "", "login email (required)")
	name := fs.String("name", "Platform Admin", "display name")
	_ = fs.Parse(args)
	if *email == "" {
		return errors.New("-email is required")
	}
	pw, err := readPassword()
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	return withDB(ctx, func(d *db.DB) error {
		now := time.Now().UTC()
		u := &models.User{
			ID: bson.NewObjectID(), Email: utils.NormalizeEmail(*email), PasswordHash: hash,
			DisplayName: utils.CollapseSpaces(*name), SuperAdmin: true, RoleIDs: []models.ID{},
			CreatedAt: now, UpdatedAt: now,
		}
		if err := store.New(d).Users.Insert(ctx, u); err != nil {
			if errors.Is(err, store.ErrDuplicate) {
				return fmt.Errorf("a user with email %s already exists", u.Email)
			}
			return err
		}
		fmt.Printf("created super admin %s (%s)\n", u.Email, u.ID.Hex())
		return nil
	})
}

// seedDemo creates "Demo Café" via the normal signup path, then adds one
// staff user per non-admin system role. All share the same password.
func seedDemo(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("seed-demo", flag.ExitOnError)
	domain := fs.String("domain", "demo.pams.local", "email domain for demo users")
	_ = fs.Parse(args)
	pw, err := readPassword()
	if err != nil {
		return err
	}
	return withDB(ctx, func(d *db.DB) error {
		st := store.New(d)
		// The token issuer is only used to mint a session we discard.
		tokens := auth.NewTokenIssuer([]byte(strings.Repeat("x", 32)), time.Minute)
		svc := services.NewAuthService(d, st, tokens, time.Minute, noopCache{})
		res, err := svc.Signup(ctx, services.SignupInput{
			OrgName: "Demo Café", Currency: "USD", Timezone: "Asia/Kolkata",
			DisplayName: "Olivia Owner", Email: "owner@" + *domain, Password: pw,
		}, services.ClientMeta{UserAgent: "pamsctl"})
		if err != nil {
			return fmt.Errorf("create demo org: %w", err)
		}
		org := res.Profile.Org
		hash, err := auth.HashPassword(pw)
		if err != nil {
			return err
		}
		staff := []struct{ role, name, local string }{
			{authz.RoleManager, "Manny Manager", "manager"},
			{authz.RoleCashier, "Cass Cashier", "cashier"},
			{authz.RoleAuditor, "Audrey Auditor", "auditor"},
		}
		now := time.Now().UTC()
		fmt.Printf("org %q (%s)\n  owner@%s (Owner, Admin)\n", org.Name, org.ID.Hex(), *domain)
		for _, s := range staff {
			role, err := st.Roles.ByName(ctx, org.ID, s.role)
			if err != nil {
				return fmt.Errorf("find role %s: %w", s.role, err)
			}
			u := &models.User{
				ID: bson.NewObjectID(), OrgID: org.ID, Email: s.local + "@" + *domain,
				PasswordHash: hash, DisplayName: s.name, RoleIDs: []models.ID{role.ID},
				CreatedAt: now, CreatedBy: org.OwnerID, UpdatedAt: now, UpdatedBy: org.OwnerID,
			}
			if err := st.Users.Insert(ctx, u); err != nil {
				return fmt.Errorf("create %s: %w", u.Email, err)
			}
			fmt.Printf("  %s (%s)\n", u.Email, s.role)
		}
		return seedCatalog(ctx, d, st, &authz.Principal{UserID: org.OwnerID, OrgID: org.ID, Name: "Olivia Owner"})
	})
}

// seedCatalog adds sample items and customers through the normal services,
// so they get slugs, snapshots and audit entries like real data.
func seedCatalog(ctx context.Context, d *db.DB, st *store.Store, owner *authz.Principal) error {
	items := services.NewItemService(d, st)
	for _, it := range []struct {
		name, group string
		price       int64
		tags        []string
	}{
		{"Espresso", "coffee", 300, []string{"hot", "caffeinated"}},
		{"Cappuccino", "coffee", 450, []string{"hot", "caffeinated", "milk"}},
		{"Iced Latte", "cold-drinks", 500, []string{"iced", "caffeinated", "milk"}},
		{"Fresh Lime Soda", "cold-drinks", 250, []string{"iced"}},
		{"Butter Croissant", "bakery", 350, []string{"breakfast"}},
		{"Blueberry Muffin", "bakery", 300, []string{"breakfast"}},
		{"Club Sandwich", "sandwiches", 850, []string{"lunch"}},
		{"Paneer Wrap", "sandwiches", 700, []string{"lunch", "vegetarian"}},
	} {
		price := it.price
		if _, err := items.Create(ctx, owner, services.ItemInput{Name: it.name, Price: &price, Group: it.group, Tags: it.tags}); err != nil {
			return fmt.Errorf("item %s: %w", it.name, err)
		}
	}
	customers := services.NewCustomerService(d, st)
	bob, err := customers.Create(ctx, owner, services.CustomerInput{DisplayName: "Bob Smith", Tags: []string{"regular"}})
	if err != nil {
		return fmt.Errorf("customer: %w", err)
	}
	custIDs := []string{bob.ID.Hex()}
	refs := []models.CustomerRef{bob.Ref()}
	for _, c := range []services.CustomerInput{
		{DisplayName: "Alice Smith", Tags: []string{"vip"}, AssociationIDs: []string{bob.ID.Hex()}},
		{DisplayName: "Priya Patel"},
		{DisplayName: "Walk-in"},
	} {
		created, err := customers.Create(ctx, owner, c)
		if err != nil {
			return fmt.Errorf("customer %s: %w", c.DisplayName, err)
		}
		custIDs = append(custIDs, created.ID.Hex())
		refs = append(refs, created.Ref())
	}

	page, err := items.List(ctx, owner.OrgID, services.ItemQuery{})
	if err != nil {
		return err
	}
	bySlug := map[string]string{}
	for _, it := range page.Items {
		bySlug[it.Slug] = it.ID.Hex()
	}
	txns := services.NewTransactionService(d, st)
	for i, order := range [][]services.LineInput{
		{{ItemID: bySlug["espresso"], Quantity: 2}, {ItemID: bySlug["butter-croissant"], Quantity: 1}},
		{{ItemID: bySlug["iced-latte"], Quantity: 1}, {ItemID: bySlug["club-sandwich"], Quantity: 1}},
		{{ItemID: bySlug["cappuccino"], Quantity: 3}},
		{{ItemID: bySlug["paneer-wrap"], Quantity: 2}, {ItemID: bySlug["fresh-lime-soda"], Quantity: 2}},
	} {
		in := services.TransactionInput{CustomerID: custIDs[i%len(custIDs)], Lines: order,
			PaymentMethod: models.PaymentMethods[i%len(models.PaymentMethods)]}
		if _, err := txns.Create(ctx, owner, in); err != nil {
			return fmt.Errorf("transaction %d: %w", i+1, err)
		}
	}
	n, err := seedHistory(ctx, d, st, owner, page.Items, refs, 29)
	if err != nil {
		return err
	}
	fmt.Printf("  + 8 sample items, 4 sample customers, 4 sales today and %d over the previous 29 days\n", n)
	return nil
}

type noopCache struct{}

func (noopCache) InvalidateSession(models.ID) {}

func readPassword() (string, error) {
	if pw := os.Getenv("PAMS_PASSWORD"); pw != "" {
		return pw, nil
	}
	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		fmt.Fprint(os.Stderr, "Password: ")
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", errors.New("no password given (set PAMS_PASSWORD or pipe it on stdin)")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// splitCredit fills in each line's share of the credit used on its order
// (models.Transaction.SplitCredit) for orders saved before shares were
// stored. It only touches derived fields, so versions and the audit log are
// left alone. Safe to run again.
func splitCredit(ctx context.Context, d *db.DB) error {
	cur, err := d.Coll(db.CollTransactions).Find(ctx, bson.D{{Key: "creditApplied", Value: bson.D{{Key: "$gt", Value: 0}}}})
	if err != nil {
		return err
	}
	var txns []models.Transaction
	if err := cur.All(ctx, &txns); err != nil {
		return err
	}
	var updated, changed int
	for i := range txns {
		t := &txns[i]
		if !t.SplitCredit() {
			continue
		}
		// Guarded by version: an order changed meanwhile already has its
		// shares, set by the change.
		res, err := d.Coll(db.CollTransactions).UpdateOne(ctx,
			bson.D{{Key: "_id", Value: t.ID}, {Key: "orgId", Value: t.OrgID}, {Key: "version", Value: t.Version}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "lineItems", Value: t.LineItems}}}})
		if err != nil {
			return fmt.Errorf("transaction %s: %w", t.ID.Hex(), err)
		}
		if res.ModifiedCount == 1 {
			updated++
		} else {
			changed++
		}
	}
	fmt.Printf("%d order(s) paid with credit: %d credit split(s) filled in", len(txns), updated)
	if changed > 0 {
		fmt.Printf(", %d changed meanwhile (run again)", changed)
	}
	fmt.Println()
	return nil
}

// syncRoles makes each org's system roles match the current presets: roles
// get the current permissions and descriptions, and presets added since the
// org signed up are created. Custom roles are never touched. Safe to run again.
func syncRoles(ctx context.Context, d *db.DB) error {
	st := store.New(d)
	cur, err := d.Coll(db.CollOrgs).Find(ctx, bson.D{}, options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return err
	}
	var orgs []struct {
		ID models.ID `bson:"_id"`
	}
	if err := cur.All(ctx, &orgs); err != nil {
		return err
	}
	now := time.Now().UTC()
	var updated, created, skipped int
	for _, o := range orgs {
		for _, p := range authz.SystemPresets() {
			want := make([]string, len(p.Permissions))
			for i, perm := range p.Permissions {
				want[i] = string(perm)
			}
			r, err := st.Roles.ByNameFold(ctx, o.ID, p.Name)
			switch {
			case errors.Is(err, store.ErrNotFound):
				err = st.Roles.Insert(ctx, &models.Role{
					ID: bson.NewObjectID(), OrgID: o.ID, Name: p.Name, Description: p.Description,
					Permissions: want, System: true, CreatedAt: now, UpdatedAt: now,
				})
				created++
			case err != nil:
			case !r.System:
				fmt.Printf("org %s: custom role %q has a preset's name; left alone\n", o.ID.Hex(), r.Name)
				skipped++
			case !slices.Equal(r.Permissions, want) || r.Description != p.Description:
				r.Permissions, r.Description, r.UpdatedAt = want, p.Description, now
				err = st.Roles.Replace(ctx, o.ID, r)
				updated++
			}
			if err != nil {
				return fmt.Errorf("org %s, role %s: %w", o.ID.Hex(), p.Name, err)
			}
		}
	}
	fmt.Printf("%d org(s): %d role(s) updated, %d created, %d skipped\n", len(orgs), updated, created, skipped)
	return nil
}
