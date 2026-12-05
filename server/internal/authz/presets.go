package authz

import "slices"

const (
	RoleAdmin   = "Admin"
	RoleManager = "Manager"
	RoleCashier = "Cashier"
	RoleAuditor = "Auditor"
)

// Preset is a system role that is seeded into every new org.
type Preset struct {
	Name        string
	Description string
	Permissions []Permission
}

// SystemPresets returns the roles seeded at signup. System roles cannot be
// edited or deleted; orgs create custom roles for anything else.
func SystemPresets() []Preset {
	managerExcluded := []Permission{UsersManage, RolesManage, OrgUpdate}
	var manager []Permission
	for _, p := range All() {
		if !slices.Contains(managerExcluded, p) {
			manager = append(manager, p)
		}
	}
	return []Preset{
		{
			Name:        RoleAdmin,
			Description: "Full access to the organization",
			Permissions: All(),
		},
		{
			Name:        RoleManager,
			Description: "Manage customers, items and transactions; run reports. No user, role or org settings.",
			Permissions: manager,
		},
		{
			Name:        RoleCashier,
			Description: "Counter staff: find or create customers, record transactions, mark fulfillment",
			Permissions: []Permission{
				OrgRead, CustomersRead, CustomersCreate, ItemsRead,
				TransactionsRead, TransactionsCreate, TransactionsFulfill,
			},
		},
		{
			Name:        RoleAuditor,
			Description: "Read-only access to all data, reports and the activity log",
			Permissions: []Permission{
				OrgRead, UsersRead, CustomersRead, ItemsRead, TransactionsRead,
				ReportsRead, DashboardRead, AuditRead,
			},
		},
	}
}
