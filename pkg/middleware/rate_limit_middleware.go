package middleware

import (
	"log/slog"
	"math"
	"strconv"

	"github.com/abdulshakoor02/goCrmBackend/internal/core/ports"
	"github.com/gofiber/fiber/v2"
)

// RateLimit rejects requests from IPs that are currently blocked and blocks
// any IP that exceeds the configured per-second request budget.
func RateLimit(service ports.RateLimitService) fiber.Handler {
	return func(c *fiber.Ctx) error {
		decision := service.Check(c.Context(), c.IP())
		if decision.Allowed {
			return c.Next()
		}

		seconds := int(math.Ceil(decision.RetryAfter.Seconds()))
		if seconds < 1 {
			seconds = 1
		}

		c.Set(fiber.HeaderRetryAfter, strconv.Itoa(seconds))
		slog.Warn("Rate limit exceeded",
			"ip", c.IP(),
			"method", c.Method(),
			"path", c.Path(),
			"retry_after_seconds", seconds,
		)
		return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{
			"error":               "Too many requests. Your IP address has been temporarily blocked.",
			"retry_after_seconds": seconds,
		})
	}
}
