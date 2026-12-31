package services

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/abdulshakoor02/goCrmBackend/config"
	"github.com/abdulshakoor02/goCrmBackend/internal/core/domain"
	"github.com/abdulshakoor02/goCrmBackend/internal/core/ports"
	"github.com/abdulshakoor02/goCrmBackend/pkg/utils"
	"golang.org/x/crypto/bcrypt"
)

var emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

type AuthService struct {
	userRepo      ports.UserRepository
	tenantRepo    ports.TenantRepository
	countryRepo   ports.CountryRepository
	tenantService ports.TenantService
	config        *config.Config
}

func NewAuthService(userRepo ports.UserRepository, tenantRepo ports.TenantRepository, countryRepo ports.CountryRepository, tenantService ports.TenantService, config *config.Config) *AuthService {
	return &AuthService{
		userRepo:      userRepo,
		tenantRepo:    tenantRepo,
		countryRepo:   countryRepo,
		tenantService: tenantService,
		config:        config,
	}
}

func (s *AuthService) Login(ctx context.Context, req ports.LoginRequest) (*ports.LoginResponse, error) {
	user, err := s.userRepo.GetByEmail(ctx, strings.ToLower(strings.TrimSpace(req.Email)))
	if err != nil {
		return nil, errors.New("invalid credentials")
	}

	err = bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password))
	if err != nil {
		return nil, errors.New("invalid credentials")
	}

	return s.buildLoginResponse(ctx, user)
}

// Register creates a new tenant and its initial admin user, then returns a
// login response so the caller can sign in immediately. The role is always
// forced to "admin" by the tenant service; callers cannot escalate.
func (s *AuthService) Register(ctx context.Context, req ports.RegisterRequest) (*ports.LoginResponse, error) {
	companyName := strings.TrimSpace(req.CompanyName)
	name := strings.TrimSpace(req.Name)
	email := strings.ToLower(strings.TrimSpace(req.Email))
	mobile := strings.TrimSpace(req.Mobile)

	if companyName == "" {
		return nil, ports.NewValidationError("company name is required")
	}
	if len(companyName) > 150 {
		return nil, ports.NewValidationError("company name must be 150 characters or fewer")
	}
	if name == "" {
		return nil, ports.NewValidationError("your name is required")
	}
	if !emailPattern.MatchString(email) {
		return nil, ports.NewValidationError("a valid email address is required")
	}
	if len(req.Password) < 6 {
		return nil, ports.NewValidationError("password must be at least 6 characters")
	}
	if len(req.Password) > 72 {
		return nil, ports.NewValidationError("password must be 72 characters or fewer")
	}

	_, user, err := s.tenantService.RegisterTenant(ctx, ports.CreateTenantRequest{
		Name:  companyName,
		Email: email,
		AdminUser: ports.CreateUserRequest{
			Name:     name,
			Email:    email,
			Mobile:   mobile,
			Password: req.Password,
			Role:     "admin",
		},
	})
	if err != nil {
		return nil, err
	}

	return s.buildLoginResponse(ctx, user)
}

func (s *AuthService) buildLoginResponse(ctx context.Context, user *domain.User) (*ports.LoginResponse, error) {
	token, err := utils.GenerateToken(
		user.ID,
		user.TenantID,
		user.Email,
		user.Role,
		s.config.JWTSecret,
		s.config.JWTExpiration,
	)
	if err != nil {
		return nil, err
	}

	response := &ports.LoginResponse{
		Token: token,
		User:  user,
	}

	if user.Role != "superadmin" {
		tenant, err := s.tenantRepo.GetByID(ctx, user.TenantID)
		if err == nil && tenant != nil {
			response.Tax = tenant.Tax

			if !tenant.CountryID.IsZero() {
				country, err := s.countryRepo.GetByID(ctx, tenant.CountryID)
				if err == nil && country != nil {
					response.Currency = country.Currency
				}
			}
		}
	}

	return response, nil
}
