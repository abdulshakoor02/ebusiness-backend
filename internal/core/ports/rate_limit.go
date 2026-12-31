package ports

import (
	"context"
	"errors"
	"time"

	"github.com/abdulshakoor02/goCrmBackend/internal/core/domain"
)

// IPBlockListRequest filters the superadmin blacklist view.
type IPBlockListRequest struct {
	Search string
	Status string // "", "active", "expired", "unblocked"
	Offset int64
	Limit  int64
	// Now is supplied by the service so status filtering and active flags use
	// the same clock.
	Now time.Time
}

type IPBlockRepository interface {
	Create(ctx context.Context, block *domain.IPBlock) error
	List(ctx context.Context, req IPBlockListRequest) ([]*domain.IPBlock, int64, error)
	ListActive(ctx context.Context, now time.Time) ([]*domain.IPBlock, error)
	MarkUnblocked(ctx context.Context, ip string, now time.Time, unblockedBy string) (int64, error)
	CountActive(ctx context.Context, now time.Time) (int64, error)
	CountAll(ctx context.Context) (int64, error)
}

type RateLimitSettings struct {
	RequestsPerSecond     int `json:"requests_per_second"`
	WindowSeconds         int `json:"window_seconds"`
	BlockDurationHours    int `json:"block_duration_hours"`
	MinBlockDurationHours int `json:"min_block_duration_hours"`
}

type RateLimitStats struct {
	ActiveBlocks    int64 `json:"active_blocks"`
	TotalBlocks     int64 `json:"total_blocks"`
	BlockedRequests int64 `json:"blocked_requests"`
	TotalRequests   int64 `json:"total_requests"`
	TrackedIPs      int   `json:"tracked_ips"`
}

type RateLimitListResponse struct {
	Data     []*domain.IPBlock `json:"data"`
	Total    int64             `json:"total"`
	Offset   int64             `json:"offset"`
	Limit    int64             `json:"limit"`
	Settings RateLimitSettings `json:"settings"`
	Stats    RateLimitStats    `json:"stats"`
}

type BlockIPRequest struct {
	IP            string `json:"ip"`
	Reason        string `json:"reason"`
	DurationHours int    `json:"duration_hours"`
}

type RateLimitDecision struct {
	Allowed    bool
	RetryAfter time.Duration
}

type RateLimitService interface {
	// Check records a request from ip and reports whether it may proceed.
	Check(ctx context.Context, ip string) RateLimitDecision
	BlockIP(ctx context.Context, req BlockIPRequest, blockedBy string) (*domain.IPBlock, error)
	UnblockIP(ctx context.Context, ip, unblockedBy string) error
	ListBlocks(ctx context.Context, req IPBlockListRequest) (*RateLimitListResponse, error)
	LoadActiveBlocks(ctx context.Context) error
	Settings() RateLimitSettings
}

var (
	ErrIPAlreadyBlocked = errors.New("this IP address is already blocked")
	ErrIPNotBlocked     = errors.New("this IP address is not currently blocked")
)
