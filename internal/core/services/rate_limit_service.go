package services

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/abdulshakoor02/goCrmBackend/config"
	"github.com/abdulshakoor02/goCrmBackend/internal/core/domain"
	"github.com/abdulshakoor02/goCrmBackend/internal/core/ports"
)

const (
	maxRequestsPerSecond = 10
	minBlockDuration     = 6 * time.Hour
)

// RateLimitService enforces a per-IP sliding-window rate limit and persists
// IP blocks so superadmins can review and manage them. The hot path (Check)
// is fully in-memory; MongoDB is only touched when a block is created or
// cleared, or when the superadmin lists blocks.
type RateLimitService struct {
	repo          ports.IPBlockRepository
	limit         int
	window        time.Duration
	blockDuration time.Duration
	now           func() time.Time

	mu      sync.Mutex
	hits    map[string][]time.Time
	blocked map[string]time.Time

	totalRequests   atomic.Int64
	blockedRequests atomic.Int64
	totalBlocks     atomic.Int64
	checkCount      atomic.Int64
}

func NewRateLimitService(repo ports.IPBlockRepository, cfg *config.Config) *RateLimitService {
	limit := maxRequestsPerSecond
	blockDuration := minBlockDuration
	if cfg != nil {
		if cfg.RateLimitRequestsPerSecond > 0 && cfg.RateLimitRequestsPerSecond <= maxRequestsPerSecond {
			limit = cfg.RateLimitRequestsPerSecond
		}
		if cfg.RateLimitBlockDuration >= minBlockDuration {
			blockDuration = cfg.RateLimitBlockDuration
		}
	}

	return &RateLimitService{
		repo:          repo,
		limit:         limit,
		window:        time.Second,
		blockDuration: blockDuration,
		now:           time.Now,
		hits:          make(map[string][]time.Time),
		blocked:       make(map[string]time.Time),
	}
}

func (s *RateLimitService) Settings() ports.RateLimitSettings {
	return ports.RateLimitSettings{
		RequestsPerSecond:     s.limit,
		WindowSeconds:         int(s.window.Seconds()),
		BlockDurationHours:    int(s.blockDuration / time.Hour),
		MinBlockDurationHours: int(minBlockDuration / time.Hour),
	}
}

func (s *RateLimitService) LoadActiveBlocks(ctx context.Context) error {
	now := s.now()
	blocks, err := s.repo.ListActive(ctx, now)
	if err != nil {
		return err
	}

	s.mu.Lock()
	for _, block := range blocks {
		s.blocked[block.IP] = block.BlockedUntil
	}
	s.mu.Unlock()

	slog.Info("Loaded active IP blocks into rate limiter", "count", len(blocks))
	return nil
}

// Check records a request from rawIP and reports whether it may proceed.
// Exceeding the per-second limit immediately blocks the IP for the configured
// duration and returns the time remaining.
func (s *RateLimitService) Check(ctx context.Context, rawIP string) ports.RateLimitDecision {
	ip := normalizeIP(rawIP)
	now := s.now()

	s.mu.Lock()
	if until, ok := s.blocked[ip]; ok {
		if now.Before(until) {
			s.mu.Unlock()
			s.totalRequests.Add(1)
			s.blockedRequests.Add(1)
			return ports.RateLimitDecision{Allowed: false, RetryAfter: until.Sub(now)}
		}
		delete(s.blocked, ip)
	}

	s.totalRequests.Add(1)
	windowStart := now.Add(-s.window)
	hits := s.hits[ip]
	kept := hits[:0]
	for _, hit := range hits {
		if hit.After(windowStart) {
			kept = append(kept, hit)
		}
	}
	hits = append(kept, now)

	if len(hits) > s.limit {
		until := now.Add(s.blockDuration)
		s.blocked[ip] = until
		s.hits[ip] = hits
		s.mu.Unlock()

		s.blockedRequests.Add(1)
		s.persistBlock(ctx, ip, fmt.Sprintf("Exceeded rate limit: more than %d requests per second", s.limit), len(hits), s.blockDuration, "system", now)
		return ports.RateLimitDecision{Allowed: false, RetryAfter: s.blockDuration}
	}

	s.hits[ip] = hits
	s.mu.Unlock()

	if s.checkCount.Add(1)%1024 == 0 {
		s.prune(now)
	}
	return ports.RateLimitDecision{Allowed: true}
}

func (s *RateLimitService) persistBlock(ctx context.Context, ip, reason string, rps int, duration time.Duration, blockedBy string, now time.Time) {
	block := domain.NewIPBlock(ip, reason, rps, duration, blockedBy)
	block.BlockedAt = now
	block.BlockedUntil = now.Add(duration)
	block.CreatedAt = now
	block.UpdatedAt = now

	if err := s.repo.Create(ctx, block); err != nil {
		slog.Error("Failed to persist IP block", "ip", ip, "error", err)
		return
	}
	s.totalBlocks.Add(1)
}

func (s *RateLimitService) BlockIP(ctx context.Context, req ports.BlockIPRequest, blockedBy string) (*domain.IPBlock, error) {
	ip := normalizeIP(req.IP)
	if ip == "unknown" || net.ParseIP(ip) == nil {
		return nil, ports.NewValidationError("a valid IP address is required")
	}

	duration := s.blockDuration
	if req.DurationHours > 0 {
		minHours := int(minBlockDuration / time.Hour)
		if req.DurationHours < minHours {
			return nil, ports.NewValidationError(fmt.Sprintf("block duration must be at least %d hours", minHours))
		}
		duration = time.Duration(req.DurationHours) * time.Hour
	}

	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "Manually blocked by superadmin"
	}

	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()

	if until, ok := s.blocked[ip]; ok && now.Before(until) {
		return nil, ports.ErrIPAlreadyBlocked
	}

	block := domain.NewIPBlock(ip, reason, 0, duration, blockedBy)
	block.BlockedAt = now
	block.BlockedUntil = now.Add(duration)
	block.CreatedAt = now
	block.UpdatedAt = now

	if err := s.repo.Create(ctx, block); err != nil {
		return nil, err
	}

	s.blocked[ip] = block.BlockedUntil
	s.totalBlocks.Add(1)
	block.Active = true
	return block, nil
}

func (s *RateLimitService) UnblockIP(ctx context.Context, rawIP, unblockedBy string) error {
	ip := normalizeIP(rawIP)
	if net.ParseIP(ip) == nil {
		return ports.NewValidationError("a valid IP address is required")
	}

	now := s.now()
	updated, err := s.repo.MarkUnblocked(ctx, ip, now, unblockedBy)
	if err != nil {
		return err
	}
	if updated == 0 {
		return ports.ErrIPNotBlocked
	}

	s.mu.Lock()
	delete(s.blocked, ip)
	s.mu.Unlock()
	return nil
}

func (s *RateLimitService) ListBlocks(ctx context.Context, req ports.IPBlockListRequest) (*ports.RateLimitListResponse, error) {
	if req.Limit <= 0 {
		req.Limit = 10
	}
	if req.Limit > 100 {
		req.Limit = 100
	}
	if req.Offset < 0 {
		req.Offset = 0
	}

	now := s.now()
	req.Now = now
	blocks, total, err := s.repo.List(ctx, req)
	if err != nil {
		return nil, err
	}

	for _, block := range blocks {
		block.Active = block.IsActive(now)
	}

	active, err := s.repo.CountActive(ctx, now)
	if err != nil {
		return nil, err
	}
	all, err := s.repo.CountAll(ctx)
	if err != nil {
		return nil, err
	}

	return &ports.RateLimitListResponse{
		Data:     blocks,
		Total:    total,
		Offset:   req.Offset,
		Limit:    req.Limit,
		Settings: s.Settings(),
		Stats: ports.RateLimitStats{
			ActiveBlocks:    active,
			TotalBlocks:     all,
			BlockedRequests: s.blockedRequests.Load(),
			TotalRequests:   s.totalRequests.Load(),
			TrackedIPs:      s.trackedIPs(),
		},
	}, nil
}

func (s *RateLimitService) trackedIPs() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	tracked := len(s.hits)
	for ip := range s.blocked {
		if _, ok := s.hits[ip]; !ok {
			tracked++
		}
	}
	return tracked
}

func (s *RateLimitService) prune(now time.Time) {
	cutoff := now.Add(-s.window)
	s.mu.Lock()
	defer s.mu.Unlock()
	for ip, hits := range s.hits {
		if len(hits) == 0 || !hits[len(hits)-1].After(cutoff) {
			delete(s.hits, ip)
		}
	}
	for ip, until := range s.blocked {
		if !now.Before(until) {
			delete(s.blocked, ip)
		}
	}
}

func normalizeIP(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "unknown"
	}
	// X-Forwarded-For may contain a comma-separated chain; the first entry is
	// the original client.
	if idx := strings.Index(raw, ","); idx >= 0 {
		raw = strings.TrimSpace(raw[:idx])
	}
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	if ip := net.ParseIP(raw); ip != nil {
		return ip.String()
	}
	return raw
}
