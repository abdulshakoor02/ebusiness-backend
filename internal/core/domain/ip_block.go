package domain

import (
	"time"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

// IPBlock records a rate-limit or manual IP blacklist entry. Expired and
// manually unblocked records are kept for audit and visibility in the
// superadmin console.
type IPBlock struct {
	ID                primitive.ObjectID `bson:"_id,omitempty" json:"id"`
	IP                string             `bson:"ip" json:"ip"`
	Reason            string             `bson:"reason" json:"reason"`
	RequestsPerSecond int                `bson:"requests_per_second" json:"requests_per_second"`
	BlockedBy         string             `bson:"blocked_by" json:"blocked_by"`
	BlockedAt         time.Time          `bson:"blocked_at" json:"blocked_at"`
	BlockedUntil      time.Time          `bson:"blocked_until" json:"blocked_until"`
	UnblockedAt       *time.Time         `bson:"unblocked_at,omitempty" json:"unblocked_at,omitempty"`
	UnblockedBy       string             `bson:"unblocked_by,omitempty" json:"unblocked_by,omitempty"`
	// Active is computed at read time and not persisted.
	Active    bool      `bson:"-" json:"active"`
	CreatedAt time.Time `bson:"created_at" json:"created_at"`
	UpdatedAt time.Time `bson:"updated_at" json:"updated_at"`
}

func NewIPBlock(ip, reason string, requestsPerSecond int, duration time.Duration, blockedBy string) *IPBlock {
	now := time.Now()
	return &IPBlock{
		ID:                primitive.NewObjectID(),
		IP:                ip,
		Reason:            reason,
		RequestsPerSecond: requestsPerSecond,
		BlockedBy:         blockedBy,
		BlockedAt:         now,
		BlockedUntil:      now.Add(duration),
		CreatedAt:         now,
		UpdatedAt:         now,
	}
}

func (b *IPBlock) IsActive(now time.Time) bool {
	return b.UnblockedAt == nil && now.Before(b.BlockedUntil)
}
