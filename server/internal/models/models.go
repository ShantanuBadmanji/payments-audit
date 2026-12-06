// Package models holds the MongoDB document shapes shared across packages.
// JSON tags define the API representation; secrets are tagged json:"-".
package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type ID = bson.ObjectID

const (
	OrgActive    = "active"
	OrgSuspended = "suspended"
)

// Org is a tenant.
type Org struct {
	ID        ID        `bson:"_id" json:"id"`
	Name      string    `bson:"name" json:"name"`
	Currency  string    `bson:"currency" json:"currency"`
	Timezone  string    `bson:"timezone" json:"timezone"`
	OwnerID   ID        `bson:"ownerId" json:"ownerId"`
	Status    string    `bson:"status" json:"status"`
	CreatedAt time.Time `bson:"createdAt" json:"createdAt"`
	UpdatedAt time.Time `bson:"updatedAt" json:"updatedAt"`
	UpdatedBy ID        `bson:"updatedBy,omitempty" json:"updatedBy,omitempty"`
}

// User belongs to exactly one org, except platform super admins, who have
// no OrgID and SuperAdmin=true. Email is unique across the whole platform.
type User struct {
	ID           ID        `bson:"_id" json:"id"`
	OrgID        ID        `bson:"orgId,omitempty" json:"orgId,omitempty"`
	Email        string    `bson:"email" json:"email"`
	PasswordHash string    `bson:"passwordHash" json:"-"`
	DisplayName  string    `bson:"displayName" json:"displayName"`
	RoleIDs      []ID      `bson:"roleIds" json:"roleIds"`
	Disabled     bool      `bson:"disabled" json:"disabled"`
	SuperAdmin   bool      `bson:"superAdmin,omitempty" json:"superAdmin,omitempty"`
	CreatedAt    time.Time `bson:"createdAt" json:"createdAt"`
	CreatedBy    ID        `bson:"createdBy,omitempty" json:"createdBy,omitempty"`
	UpdatedAt    time.Time `bson:"updatedAt" json:"updatedAt"`
	UpdatedBy    ID        `bson:"updatedBy,omitempty" json:"updatedBy,omitempty"`
}

// Role is an org-scoped, named bundle of permissions. System roles are the
// presets seeded at signup and cannot be edited or deleted.
type Role struct {
	ID          ID        `bson:"_id" json:"id"`
	OrgID       ID        `bson:"orgId" json:"orgId"`
	Name        string    `bson:"name" json:"name"`
	Description string    `bson:"description" json:"description"`
	Permissions []string  `bson:"permissions" json:"permissions"`
	System      bool      `bson:"system" json:"system"`
	CreatedAt   time.Time `bson:"createdAt" json:"createdAt"`
	CreatedBy   ID        `bson:"createdBy,omitempty" json:"createdBy,omitempty"`
	UpdatedAt   time.Time `bson:"updatedAt" json:"updatedAt"`
	UpdatedBy   ID        `bson:"updatedBy,omitempty" json:"updatedBy,omitempty"`
}

// Session backs a refresh token. Only token hashes are stored. On rotation
// the previous hash is kept briefly so that replaying an old token can be
// detected (and the session revoked).
type Session struct {
	ID            ID        `bson:"_id"`
	UserID        ID        `bson:"userId"`
	OrgID         ID        `bson:"orgId,omitempty"`
	TokenHash     string    `bson:"tokenHash"`
	PrevTokenHash string    `bson:"prevTokenHash,omitempty"`
	RotatedAt     time.Time `bson:"rotatedAt,omitempty"`
	ExpiresAt     time.Time `bson:"expiresAt"`
	CreatedAt     time.Time `bson:"createdAt"`
	UserAgent     string    `bson:"userAgent,omitempty"`
	IP            string    `bson:"ip,omitempty"`
}

// CustomerRef is a snapshot of a customer embedded in another document
// (associations now, transactions later). Association snapshots are refreshed
// when the referenced customer is renamed.
type CustomerRef struct {
	ID          ID     `bson:"_id" json:"id"`
	OrgID       ID     `bson:"orgId" json:"-"`
	DisplayName string `bson:"displayName" json:"displayName"`
	Slug        string `bson:"slug" json:"slug"`
}

// Customer is a payer. Slug is unique per org and editable; NameKey is the
// kebab-cased display name so search still finds a customer by name after
// its slug was changed to something else.
type Customer struct {
	ID           ID            `bson:"_id" json:"id"`
	OrgID        ID            `bson:"orgId" json:"orgId"`
	DisplayName  string        `bson:"displayName" json:"displayName"`
	Slug         string        `bson:"slug" json:"slug"`
	NameKey      string        `bson:"nameKey" json:"-"`
	Associations []CustomerRef `bson:"associations" json:"associations"`
	Tags         []string      `bson:"tags" json:"tags"`
	// CreditBalance is money the shop owes the customer, in the org currency's
	// minor unit. It is the sum of the customer's credit entries and is
	// only changed together with one.
	CreditBalance int64     `bson:"creditBalance" json:"creditBalance"`
	CreatedAt     time.Time `bson:"createdAt" json:"createdAt"`
	CreatedBy     ID        `bson:"createdBy" json:"createdBy"`
	UpdatedAt     time.Time `bson:"updatedAt" json:"updatedAt"`
	UpdatedBy     ID        `bson:"updatedBy" json:"updatedBy"`
}

// Credit entry kinds.
const (
	CreditShortfall = "shortfall" // undelivered goods, credited to the customer
	CreditApplied   = "applied"   // credit used to pay for a transaction
	CreditReversal  = "reversal"  // credit given back or taken back when a transaction is deprecated
	CreditAdjust    = "adjust"    // manual correction
)

// CreditEntry is one line of a customer's credit ledger. Amount is signed:
// positive adds credit. Balance is the customer's balance after the entry.
type CreditEntry struct {
	ID            ID        `bson:"_id" json:"id"`
	OrgID         ID        `bson:"orgId" json:"-"`
	CustomerID    ID        `bson:"customerId" json:"customerId"`
	Kind          string    `bson:"kind" json:"kind"`
	Amount        int64     `bson:"amount" json:"amount"`
	Balance       int64     `bson:"balance" json:"balance"`
	TxnID         ID        `bson:"txnId,omitempty" json:"txnId,omitempty"`
	LineID        ID        `bson:"lineId,omitempty" json:"lineId,omitempty"`
	Reason        string    `bson:"reason,omitempty" json:"reason,omitempty"`
	CreatedAt     time.Time `bson:"createdAt" json:"createdAt"`
	CreatedBy     ID        `bson:"createdBy" json:"createdBy"`
	CreatedByName string    `bson:"createdByName" json:"createdByName"`
}

func (c *Customer) Ref() CustomerRef {
	return CustomerRef{ID: c.ID, OrgID: c.OrgID, DisplayName: c.DisplayName, Slug: c.Slug}
}

// Item is a product or service. Price is in the org currency's minor unit.
// Slug is always derived from Name, which makes names unique per org
// regardless of case and punctuation.
type Item struct {
	ID        ID        `bson:"_id" json:"id"`
	OrgID     ID        `bson:"orgId" json:"orgId"`
	Name      string    `bson:"name" json:"name"`
	Slug      string    `bson:"slug" json:"slug"`
	Price     int64     `bson:"price" json:"price"`
	Group     string    `bson:"group" json:"group"`
	Tags      []string  `bson:"tags" json:"tags"`
	CreatedAt time.Time `bson:"createdAt" json:"createdAt"`
	CreatedBy ID        `bson:"createdBy" json:"createdBy"`
	UpdatedAt time.Time `bson:"updatedAt" json:"updatedAt"`
	UpdatedBy ID        `bson:"updatedBy" json:"updatedBy"`
}

const (
	AuditCreate = "create"
	AuditUpdate = "update"
	AuditDelete = "delete"

	AuditDeprecate = "deprecate"

	// Administration.
	AuditDisable           = "disable"
	AuditEnable            = "enable"
	AuditPasswordReset     = "password-reset"
	AuditPasswordChange    = "password-change"
	AuditTransferOwnership = "transfer-ownership"
	AuditSuspend           = "suspend"
	AuditReactivate        = "reactivate"

	// Serving and credit.
	AuditShortRequest = "short-request"
	AuditShortApprove = "short-approve"
	AuditShortReject  = "short-reject"
	AuditCreditAdjust = "credit-adjust"

	EntityCustomer    = "customer"
	EntityItem        = "item"
	EntityTransaction = "transaction"
	EntityUser        = "user"
	EntityRole        = "role"
	EntityOrg         = "org"
)

// AuditEntities lists every entity type the audit log records.
var AuditEntities = []string{EntityCustomer, EntityItem, EntityTransaction, EntityUser, EntityRole, EntityOrg}

// AuditLog is an append-only record of a change, written in the same
// transaction as the change itself. Before/After hold full document
// snapshots (Before is empty for creates, After for deletes).
//
// Before/After are not sent as they are: the audit service turns them into
// a list of changed fields. Snapshots must never hold secrets (user
// snapshots leave out the password hash).
type AuditLog struct {
	ID        ID        `bson:"_id" json:"id"`
	OrgID     ID        `bson:"orgId" json:"orgId"`
	ActorID   ID        `bson:"actorId" json:"actorId"`
	ActorName string    `bson:"actorName" json:"actorName"`
	Action    string    `bson:"action" json:"action"`
	Entity    string    `bson:"entity" json:"entity"`
	EntityID  ID        `bson:"entityId" json:"entityId"`
	Summary   string    `bson:"summary" json:"summary"`
	At        time.Time `bson:"at" json:"at"`
	Before    any       `bson:"before,omitempty" json:"-"`
	After     any       `bson:"after,omitempty" json:"-"`
}

// Line fulfillment states.
const (
	LinePending   = "PENDING"
	LineFulfilled = "FULFILLED"
	LineFailed    = "FAILED"
)

// How a customer paid at billing. The method covers what the customer paid
// (Total - CreditApplied); customer credit is recorded separately.
const (
	PaymentCash = "CASH"
	PaymentUPI  = "UPI"
)

// PaymentMethods lists the accepted methods, in display order. Input
// validation tags (oneof=CASH UPI) must list the same values.
var PaymentMethods = []string{PaymentCash, PaymentUPI}

// LineItem is one item on a transaction. Name, price, group and tags are an
// immutable snapshot of the item at the time it was added. LineID is stable
// across edits so fulfillment can target a line without array indexes.
type LineItem struct {
	LineID            ID       `bson:"lineId" json:"lineId"`
	ItemID            ID       `bson:"itemId" json:"itemId"`
	Name              string   `bson:"name" json:"name"`
	Price             int64    `bson:"price" json:"price"`
	Group             string   `bson:"group" json:"group"`
	Tags              []string `bson:"tags" json:"tags"`
	Quantity          int64    `bson:"quantity" json:"quantity"`
	FulfillmentStatus string   `bson:"fulfillmentStatus" json:"fulfillmentStatus"`
	// CreditShare is the part of the transaction's CreditApplied that pays
	// for this line (see Transaction.SplitCredit). Reports use it to break
	// payments down by group, tag and item.
	CreditShare int64 `bson:"creditShare,omitempty" json:"creditShare,omitempty"`
	// DeliveredQty is how much has been handed over so far. A line is
	// FULFILLED once it reaches Quantity. Lines recorded before partial
	// delivery existed have no DeliveredQty; use Delivered().
	DeliveredQty int64 `bson:"deliveredQty" json:"deliveredQty"`
	// ShortQty is the undelivered quantity that was settled as credit.
	ShortQty int64 `bson:"shortQty" json:"shortQty"`
	// Shortfall is an open request, from the person serving, to close the
	// rest of the line as short. A cashier approves or rejects it.
	Shortfall *Shortfall `bson:"shortfall,omitempty" json:"shortfall,omitempty"`
	// ShortfallNote is why the last request was rejected.
	ShortfallNote string    `bson:"shortfallNote,omitempty" json:"shortfallNote,omitempty"`
	UpdatedAt     time.Time `bson:"updatedAt" json:"updatedAt"`
	UpdatedBy     ID        `bson:"updatedBy" json:"updatedBy"`
	UpdatedByName string    `bson:"updatedByName" json:"updatedByName"`
}

// Shortfall asks to close the undelivered rest of a line.
type Shortfall struct {
	Qty             int64     `bson:"qty" json:"qty"`
	Reason          string    `bson:"reason" json:"reason"`
	RequestedAt     time.Time `bson:"requestedAt" json:"requestedAt"`
	RequestedBy     ID        `bson:"requestedBy" json:"requestedBy"`
	RequestedByName string    `bson:"requestedByName" json:"requestedByName"`
}

// Delivered is the quantity handed over, whichever way the line was recorded.
func (l LineItem) Delivered() int64 {
	switch l.FulfillmentStatus {
	case LineFulfilled:
		return l.Quantity - l.ShortQty
	case LineFailed:
		return 0
	}
	return l.DeliveredQty
}

// Remaining is the quantity still to deliver on a pending line.
func (l LineItem) Remaining() int64 {
	if l.FulfillmentStatus != LinePending {
		return 0
	}
	return l.Quantity - l.DeliveredQty
}

// Paid is what the customer paid with PaymentMethod: the total less any
// customer credit used.
func (t *Transaction) Paid() int64 { return t.Total - t.CreditApplied }

// Transaction is a recorded sale. It is never deleted: deprecating hides it
// from lists and reports. Version increases on every write and guards edits
// against lost updates.
type Transaction struct {
	ID        ID          `bson:"_id" json:"id"`
	OrgID     ID          `bson:"orgId" json:"orgId"`
	Customer  CustomerRef `bson:"customer" json:"customer"`
	LineItems []LineItem  `bson:"lineItems" json:"lineItems"`
	Currency  string      `bson:"currency" json:"currency"`
	Total     int64       `bson:"total" json:"total"`
	// CreditApplied is customer credit used to pay part of Total; the
	// customer paid Total - CreditApplied. Total itself never shrinks:
	// whatever isn't delivered comes back as credit.
	CreditApplied int64 `bson:"creditApplied" json:"creditApplied"`
	// PaymentMethod is how the customer paid the rest (PaymentCash or
	// PaymentUPI). It is empty when credit covered everything, and on sales
	// recorded before methods were.
	PaymentMethod    string     `bson:"paymentMethod,omitempty" json:"paymentMethod,omitempty"`
	Deprecated       bool       `bson:"deprecated" json:"deprecated"`
	DeprecatedReason string     `bson:"deprecatedReason,omitempty" json:"deprecatedReason,omitempty"`
	DeprecatedAt     *time.Time `bson:"deprecatedAt,omitempty" json:"deprecatedAt,omitempty"`
	DeprecatedBy     ID         `bson:"deprecatedBy,omitempty" json:"deprecatedBy,omitempty"`
	Version          int64      `bson:"version" json:"version"`
	CreatedAt        time.Time  `bson:"createdAt" json:"createdAt"`
	CreatedBy        ID         `bson:"createdBy" json:"createdBy"`
	CreatedByName    string     `bson:"createdByName" json:"createdByName"`
	UpdatedAt        time.Time  `bson:"updatedAt" json:"updatedAt"`
	UpdatedBy        ID         `bson:"updatedBy" json:"updatedBy"`
	UpdatedByName    string     `bson:"updatedByName" json:"updatedByName"`
}
