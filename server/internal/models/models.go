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
