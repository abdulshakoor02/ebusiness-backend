package config

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	ServerPort         string
	ServerEnv          string
	MongoURI           string
	DBName             string
	JWTSecret          string
	JWTExpiration      string
	LogLevel           string
	ServiceTenantName  string
	SuperAdminName     string
	SuperAdminEmail    string
	SuperAdminPassword string
	// AI Configuration for Chutes provider
	AIURL             string
	AIAPIKey          string
	AIModel           string
	MaxImportFileSize int64 // bytes, default 10MB
	MaxImportRows     int64 // max rows per import, default 10000
	// Rate limiting
	RateLimitRequestsPerSecond int
	RateLimitBlockDuration     time.Duration
	TrustedProxies             []string
	ProxyHeader                string
}

func LoadConfig() *Config {
	// Try loading .env file; ignore error if file not found (e.g. in production)
	_ = godotenv.Load()

	// Handle test env overrides if needed
	if os.Getenv("SERVER_ENV") == "test" {
		_ = godotenv.Overload(".env.test")
	}

	return &Config{
		ServerPort:                 getEnv("SERVER_PORT", "3000"),
		ServerEnv:                  getEnv("SERVER_ENV", "development"),
		MongoURI:                   getEnv("MONGO_URI", "mongodb://localhost:27017"),
		DBName:                     getEnv("DB_NAME", "crm_db"),
		JWTSecret:                  getEnv("JWT_SECRET", "secret"),
		JWTExpiration:              getEnv("JWT_EXPIRATION", "24h"),
		LogLevel:                   getEnv("LOG_LEVEL", "info"),
		ServiceTenantName:          getEnv("SERVICE_TENANT_NAME", "System Provider"),
		SuperAdminName:             getEnv("SUPER_ADMIN_NAME", "Super Admin"),
		SuperAdminEmail:            getEnv("SUPER_ADMIN_EMAIL", "superadmin@example.com"),
		SuperAdminPassword:         getEnv("SUPER_ADMIN_PASSWORD", "superadmin123"),
		AIURL:                      getEnv("AI_URL", ""),
		AIAPIKey:                   getEnv("AI_API_KEY", ""),
		AIModel:                    getEnv("AI_MODEL", ""),
		MaxImportFileSize:          getEnvInt64("MAX_IMPORT_FILE_SIZE", 10*1024*1024),
		MaxImportRows:              getEnvInt64("MAX_IMPORT_ROWS", 10000),
		RateLimitRequestsPerSecond: getEnvInt("RATE_LIMIT_RPS", 10),
		RateLimitBlockDuration:     time.Duration(getEnvInt("RATE_LIMIT_BLOCK_HOURS", 6)) * time.Hour,
		TrustedProxies:             splitCSV(getEnv("TRUSTED_PROXIES", "127.0.0.1,::1")),
		ProxyHeader:                getEnv("PROXY_HEADER", "X-Forwarded-For"),
	}
}

func getEnv(key, fallback string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return fallback
}

func getEnvInt64(key string, fallback int64) int64 {
	if value, exists := os.LookupEnv(key); exists {
		if parsed, err := strconv.ParseInt(value, 10, 64); err == nil {
			return parsed
		}
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if value, exists := os.LookupEnv(key); exists {
		if parsed, err := strconv.Atoi(value); err == nil {
			return parsed
		}
	}
	return fallback
}

func splitCSV(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}
