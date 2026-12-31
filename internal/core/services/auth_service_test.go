package services

import (
	"context"
	"errors"
	"testing"

	"github.com/abdulshakoor02/goCrmBackend/config"
	"github.com/abdulshakoor02/goCrmBackend/internal/core/domain"
	"github.com/abdulshakoor02/goCrmBackend/internal/core/ports"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"golang.org/x/crypto/bcrypt"
)

func newTestAuthService(mockUserRepo *MockUserRepo, mockTenantRepo *MockTenantRepo, tenantService ports.TenantService) *AuthService {
	cfg := &config.Config{JWTSecret: "test_secret", JWTExpiration: "1h"}
	return NewAuthService(mockUserRepo, mockTenantRepo, nil, tenantService, cfg)
}

func TestLogin_Success(t *testing.T) {
	mockUserRepo := new(MockUserRepo)
	service := newTestAuthService(mockUserRepo, new(MockTenantRepo), nil)

	password := "password123"
	hashedPassword, _ := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	user := &domain.User{
		Email:        "user@example.com",
		PasswordHash: string(hashedPassword),
		Role:         "superadmin",
	}

	req := ports.LoginRequest{
		Email:    "user@example.com",
		Password: "password123",
	}

	mockUserRepo.On("GetByEmail", mock.Anything, req.Email).Return(user, nil)

	resp, err := service.Login(context.Background(), req)

	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.NotEmpty(t, resp.Token)
	assert.Equal(t, user.Email, resp.User.Email)
}

func TestLogin_InvalidPassword(t *testing.T) {
	mockUserRepo := new(MockUserRepo)
	service := newTestAuthService(mockUserRepo, new(MockTenantRepo), nil)

	password := "password123"
	hashedPassword, _ := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	user := &domain.User{
		Email:        "user@example.com",
		PasswordHash: string(hashedPassword),
		Role:         "superadmin",
	}

	req := ports.LoginRequest{
		Email:    "user@example.com",
		Password: "wrongpassword",
	}

	mockUserRepo.On("GetByEmail", mock.Anything, req.Email).Return(user, nil)

	resp, err := service.Login(context.Background(), req)

	assert.Error(t, err)
	assert.Nil(t, resp)
	assert.Equal(t, "invalid credentials", err.Error())
}

func TestLogin_UserNotFound(t *testing.T) {
	mockUserRepo := new(MockUserRepo)
	service := newTestAuthService(mockUserRepo, new(MockTenantRepo), nil)

	req := ports.LoginRequest{
		Email:    "unknown@example.com",
		Password: "password123",
	}

	mockUserRepo.On("GetByEmail", mock.Anything, req.Email).Return(nil, errors.New("user not found"))

	resp, err := service.Login(context.Background(), req)

	assert.Error(t, err)
	assert.Nil(t, resp)
}

func TestRegister_Success(t *testing.T) {
	mockUserRepo := new(MockUserRepo)
	mockTenantRepo := new(MockTenantRepo)
	tenantService := NewTenantService(mockTenantRepo, mockUserRepo)
	service := newTestAuthService(mockUserRepo, mockTenantRepo, tenantService)

	req := ports.RegisterRequest{
		CompanyName: "Acme Corp",
		Name:        "Alice Admin",
		Email:       "Alice@Acme.com",
		Mobile:      "+1234567890",
		Password:    "secret123",
	}

	tenant := domain.NewTenant("Acme Corp", "alice@acme.com")
	var createdTenant *domain.Tenant
	mockUserRepo.On("GetByEmail", mock.Anything, "alice@acme.com").Return(nil, errors.New("user not found"))
	mockTenantRepo.On("Create", mock.Anything, mock.AnythingOfType("*domain.Tenant")).
		Run(func(args mock.Arguments) {
			createdTenant = args.Get(1).(*domain.Tenant)
		}).
		Return(nil)
	mockUserRepo.On("Create", mock.Anything, mock.AnythingOfType("*domain.User")).Return(nil)
	mockTenantRepo.On("GetByID", mock.Anything, mock.AnythingOfType("primitive.ObjectID")).Return(tenant, nil)

	resp, err := service.Register(context.Background(), req)

	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.NotEmpty(t, resp.Token)
	assert.Equal(t, "alice@acme.com", resp.User.Email)
	assert.Equal(t, "admin", resp.User.Role)
	assert.NotNil(t, createdTenant)
	assert.Equal(t, createdTenant.ID, resp.User.TenantID)
	mockTenantRepo.AssertExpectations(t)
	mockUserRepo.AssertExpectations(t)
}

func TestRegister_DuplicateEmail(t *testing.T) {
	mockUserRepo := new(MockUserRepo)
	mockTenantRepo := new(MockTenantRepo)
	tenantService := NewTenantService(mockTenantRepo, mockUserRepo)
	service := newTestAuthService(mockUserRepo, mockTenantRepo, tenantService)

	req := ports.RegisterRequest{
		CompanyName: "Acme Corp",
		Name:        "Alice Admin",
		Email:       "alice@acme.com",
		Password:    "secret123",
	}

	mockUserRepo.On("GetByEmail", mock.Anything, "alice@acme.com").Return(&domain.User{}, nil)

	resp, err := service.Register(context.Background(), req)

	assert.Nil(t, resp)
	assert.ErrorIs(t, err, ports.ErrEmailAlreadyRegistered)
	mockTenantRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
	mockUserRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestRegister_Validation(t *testing.T) {
	tests := []struct {
		name string
		req  ports.RegisterRequest
	}{
		{
			name: "missing company name",
			req:  ports.RegisterRequest{Name: "Alice", Email: "alice@acme.com", Password: "secret123"},
		},
		{
			name: "missing name",
			req:  ports.RegisterRequest{CompanyName: "Acme", Email: "alice@acme.com", Password: "secret123"},
		},
		{
			name: "invalid email",
			req:  ports.RegisterRequest{CompanyName: "Acme", Name: "Alice", Email: "not-an-email", Password: "secret123"},
		},
		{
			name: "short password",
			req:  ports.RegisterRequest{CompanyName: "Acme", Name: "Alice", Email: "alice@acme.com", Password: "123"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mockUserRepo := new(MockUserRepo)
			mockTenantRepo := new(MockTenantRepo)
			tenantService := NewTenantService(mockTenantRepo, mockUserRepo)
			service := newTestAuthService(mockUserRepo, mockTenantRepo, tenantService)

			resp, err := service.Register(context.Background(), tc.req)

			assert.Nil(t, resp)
			var validationErr *ports.ValidationError
			assert.ErrorAs(t, err, &validationErr)
			mockTenantRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
		})
	}
}
