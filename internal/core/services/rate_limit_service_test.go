package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/abdulshakoor02/goCrmBackend/config"
	"github.com/abdulshakoor02/goCrmBackend/internal/core/domain"
	"github.com/abdulshakoor02/goCrmBackend/internal/core/ports"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

type MockIPBlockRepo struct {
	mock.Mock
}

func (m *MockIPBlockRepo) Create(ctx context.Context, block *domain.IPBlock) error {
	args := m.Called(ctx, block)
	return args.Error(0)
}

func (m *MockIPBlockRepo) List(ctx context.Context, req ports.IPBlockListRequest) ([]*domain.IPBlock, int64, error) {
	args := m.Called(ctx, req)
	return args.Get(0).([]*domain.IPBlock), args.Get(1).(int64), args.Error(2)
}

func (m *MockIPBlockRepo) ListActive(ctx context.Context, now time.Time) ([]*domain.IPBlock, error) {
	args := m.Called(ctx, now)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*domain.IPBlock), args.Error(1)
}

func (m *MockIPBlockRepo) MarkUnblocked(ctx context.Context, ip string, now time.Time, unblockedBy string) (int64, error) {
	args := m.Called(ctx, ip, now, unblockedBy)
	return args.Get(0).(int64), args.Error(1)
}

func (m *MockIPBlockRepo) CountActive(ctx context.Context, now time.Time) (int64, error) {
	args := m.Called(ctx, now)
	return args.Get(0).(int64), args.Error(1)
}

func (m *MockIPBlockRepo) CountAll(ctx context.Context) (int64, error) {
	args := m.Called(ctx)
	return args.Get(0).(int64), args.Error(1)
}

func newTestRateLimitService(repo ports.IPBlockRepository, now *time.Time) *RateLimitService {
	cfg := &config.Config{
		RateLimitRequestsPerSecond: 10,
		RateLimitBlockDuration:     6 * time.Hour,
	}
	service := NewRateLimitService(repo, cfg)
	service.now = func() time.Time { return *now }
	return service
}

func TestRateLimit_AllowsUpToLimitThenBlocks(t *testing.T) {
	repo := new(MockIPBlockRepo)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	service := newTestRateLimitService(repo, &now)

	var created *domain.IPBlock
	repo.On("Create", mock.Anything, mock.AnythingOfType("*domain.IPBlock")).
		Run(func(args mock.Arguments) { created = args.Get(1).(*domain.IPBlock) }).
		Return(nil).Once()

	for i := 0; i < 10; i++ {
		decision := service.Check(context.Background(), "203.0.113.5")
		assert.True(t, decision.Allowed, "request %d should be allowed", i+1)
	}

	decision := service.Check(context.Background(), "203.0.113.5")
	assert.False(t, decision.Allowed)
	assert.Equal(t, 6*time.Hour, decision.RetryAfter)

	assert.NotNil(t, created)
	assert.Equal(t, "203.0.113.5", created.IP)
	assert.Equal(t, 11, created.RequestsPerSecond)
	assert.Equal(t, "system", created.BlockedBy)
	assert.Equal(t, now.Add(6*time.Hour), created.BlockedUntil)

	// A subsequent request is rejected from the in-memory cache without a new DB write.
	decision = service.Check(context.Background(), "203.0.113.5")
	assert.False(t, decision.Allowed)
	repo.AssertExpectations(t)
}

func TestRateLimit_AllowsAfterWindow(t *testing.T) {
	repo := new(MockIPBlockRepo)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	service := newTestRateLimitService(repo, &now)

	for i := 0; i < 10; i++ {
		assert.True(t, service.Check(context.Background(), "203.0.113.6").Allowed)
	}

	now = now.Add(1100 * time.Millisecond)
	assert.True(t, service.Check(context.Background(), "203.0.113.6").Allowed)
	repo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestRateLimit_BlockedIPExpires(t *testing.T) {
	repo := new(MockIPBlockRepo)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	service := newTestRateLimitService(repo, &now)
	repo.On("Create", mock.Anything, mock.AnythingOfType("*domain.IPBlock")).Return(nil).Once()

	for i := 0; i < 10; i++ {
		service.Check(context.Background(), "203.0.113.7")
	}
	assert.False(t, service.Check(context.Background(), "203.0.113.7").Allowed)

	now = now.Add(6*time.Hour + time.Second)
	assert.True(t, service.Check(context.Background(), "203.0.113.7").Allowed)
}

func TestRateLimit_BlockIPValidation(t *testing.T) {
	repo := new(MockIPBlockRepo)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	service := newTestRateLimitService(repo, &now)

	_, err := service.BlockIP(context.Background(), ports.BlockIPRequest{IP: "not-an-ip"}, "admin@example.com")
	var validationErr *ports.ValidationError
	assert.ErrorAs(t, err, &validationErr)

	_, err = service.BlockIP(context.Background(), ports.BlockIPRequest{IP: "203.0.113.8", DurationHours: 2}, "admin@example.com")
	assert.ErrorAs(t, err, &validationErr)

	repo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestRateLimit_BlockIPAndDuplicate(t *testing.T) {
	repo := new(MockIPBlockRepo)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	service := newTestRateLimitService(repo, &now)
	repo.On("Create", mock.Anything, mock.AnythingOfType("*domain.IPBlock")).Return(nil).Once()

	block, err := service.BlockIP(context.Background(), ports.BlockIPRequest{
		IP:            "203.0.113.9",
		Reason:        "Suspicious traffic",
		DurationHours: 12,
	}, "admin@example.com")
	assert.NoError(t, err)
	assert.Equal(t, "203.0.113.9", block.IP)
	assert.Equal(t, "admin@example.com", block.BlockedBy)
	assert.Equal(t, now.Add(12*time.Hour), block.BlockedUntil)
	assert.True(t, block.Active)

	assert.False(t, service.Check(context.Background(), "203.0.113.9").Allowed)

	_, err = service.BlockIP(context.Background(), ports.BlockIPRequest{IP: "203.0.113.9"}, "admin@example.com")
	assert.ErrorIs(t, err, ports.ErrIPAlreadyBlocked)
	repo.AssertExpectations(t)
}

func TestRateLimit_UnblockIP(t *testing.T) {
	repo := new(MockIPBlockRepo)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	service := newTestRateLimitService(repo, &now)

	repo.On("MarkUnblocked", mock.Anything, "203.0.113.10", now, "admin@example.com").Return(int64(1), nil).Once()
	assert.NoError(t, service.UnblockIP(context.Background(), "203.0.113.10", "admin@example.com"))

	repo.On("MarkUnblocked", mock.Anything, "203.0.113.11", now, "admin@example.com").Return(int64(0), nil).Once()
	err := service.UnblockIP(context.Background(), "203.0.113.11", "admin@example.com")
	assert.ErrorIs(t, err, ports.ErrIPNotBlocked)

	repo.On("MarkUnblocked", mock.Anything, "203.0.113.12", now, "admin@example.com").Return(int64(0), errors.New("db down")).Once()
	err = service.UnblockIP(context.Background(), "203.0.113.12", "admin@example.com")
	assert.Error(t, err)
}

func TestRateLimit_ListBlocks(t *testing.T) {
	repo := new(MockIPBlockRepo)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	service := newTestRateLimitService(repo, &now)

	active := &domain.IPBlock{IP: "203.0.113.13", BlockedUntil: now.Add(time.Hour)}
	expired := &domain.IPBlock{IP: "203.0.113.14", BlockedUntil: now.Add(-time.Hour)}
	repo.On("List", mock.Anything, mock.AnythingOfType("ports.IPBlockListRequest")).Return([]*domain.IPBlock{active, expired}, int64(2), nil)
	repo.On("CountActive", mock.Anything, now).Return(int64(1), nil)
	repo.On("CountAll", mock.Anything).Return(int64(2), nil)

	resp, err := service.ListBlocks(context.Background(), ports.IPBlockListRequest{Limit: 10})
	assert.NoError(t, err)
	assert.Len(t, resp.Data, 2)
	assert.True(t, resp.Data[0].Active)
	assert.False(t, resp.Data[1].Active)
	assert.Equal(t, 10, resp.Settings.RequestsPerSecond)
	assert.Equal(t, 6, resp.Settings.BlockDurationHours)
	assert.Equal(t, int64(1), resp.Stats.ActiveBlocks)
	assert.Equal(t, int64(2), resp.Stats.TotalBlocks)
	repo.AssertExpectations(t)
}

func TestRateLimit_LoadActiveBlocks(t *testing.T) {
	repo := new(MockIPBlockRepo)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	service := newTestRateLimitService(repo, &now)

	block := &domain.IPBlock{IP: "203.0.113.15", BlockedUntil: now.Add(time.Hour)}
	repo.On("ListActive", mock.Anything, now).Return([]*domain.IPBlock{block}, nil)

	assert.NoError(t, service.LoadActiveBlocks(context.Background()))
	assert.False(t, service.Check(context.Background(), "203.0.113.15").Allowed)
}
