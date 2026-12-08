// Package authz implements permission-based access control.
//
// Code checks permissions, never role names. A role is an org-scoped bundle
// of permissions. A user's effective permissions are the union of their
// roles. The org Owner always holds every permission. Platform super admins
// hold no tenant permissions; they can reach only /platform routes.
package authz

import "slices"

type Permission string

const (
	OrgRead   Permission = "org:read"
	OrgUpdate Permission = "org:update"

	UsersRead   Permission = "users:read"
	UsersManage Permission = "users:manage"
	RolesManage Permission = "roles:manage"

	CustomersRead   Permission = "customers:read"
	CustomersCreate Permission = "customers:create"
	CustomersUpdate Permission = "customers:update"
	CustomersCredit Permission = "customers:credit"

	ItemsRead   Permission = "items:read"
	ItemsWrite  Permission = "items:write"
	ItemsDelete Permission = "items:delete"

	TransactionsRead      Permission = "transactions:read"
	TransactionsCreate    Permission = "transactions:create"
	TransactionsFulfill   Permission = "transactions:fulfill"
	TransactionsServe     Permission = "transactions:serve"
	TransactionsSettle    Permission = "transactions:settle"
	TransactionsEdit      Permission = "transactions:edit"
	TransactionsDeprecate Permission = "transactions:deprecate"

	ReportsRead   Permission = "reports:read"
	DashboardRead Permission = "dashboard:read"
	AuditRead     Permission = "audit:read"
)

// PermissionInfo describes a permission for the roles editor UI.
type PermissionInfo struct {
	Key         Permission `json:"key"`
	Group       string     `json:"group"`
	Description string     `json:"description"`
}

var catalog = []PermissionInfo{
	{OrgRead, "Organization", "View organization settings (name, currency, timezone)"},
	{OrgUpdate, "Organization", "Change organization settings"},
	{UsersRead, "Users & roles", "View users"},
	{UsersManage, "Users & roles", "Invite, edit and disable users and assign roles"},
	{RolesManage, "Users & roles", "Create, edit and delete custom roles"},
	{CustomersRead, "Customers", "Search and view customers"},
	{CustomersCreate, "Customers", "Create customers"},
	{CustomersUpdate, "Customers", "Edit customers and their associations"},
	{CustomersCredit, "Customers", "Adjust a customer's credit balance by hand"},
	{ItemsRead, "Items", "View the item catalog"},
	{ItemsWrite, "Items", "Create and edit items"},
	{ItemsDelete, "Items", "Delete items"},
	{TransactionsRead, "Transactions", "View transactions"},
	{TransactionsCreate, "Transactions", "Record new sales (Billing)"},
	{TransactionsFulfill, "Transactions", "Mark line items fulfilled or failed"},
	{TransactionsServe, "Transactions", "Record deliveries and ask to close undelivered items as short"},
	{TransactionsSettle, "Transactions", "Approve or reject shortfalls, which turns undelivered items into customer credit"},
	{TransactionsEdit, "Transactions", "Edit line items of past transactions"},
	{TransactionsDeprecate, "Transactions", "Remove (deprecate) transactions"},
	{ReportsRead, "Reporting", "Run and export reports"},
	{DashboardRead, "Reporting", "View the dashboard"},
	{AuditRead, "Reporting", "View the activity log"},
}

// Catalog returns every permission with its description, in display order.
func Catalog() []PermissionInfo { return slices.Clone(catalog) }

// All returns every permission key.
func All() []Permission {
	out := make([]Permission, len(catalog))
	for i, c := range catalog {
		out[i] = c.Key
	}
	return out
}

// IsValid reports whether p is a known permission key.
func IsValid(p string) bool {
	return slices.ContainsFunc(catalog, func(c PermissionInfo) bool { return string(c.Key) == p })
}
