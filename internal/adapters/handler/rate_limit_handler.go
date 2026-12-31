package handler

import (
	"errors"
	"log/slog"

	"github.com/abdulshakoor02/goCrmBackend/internal/core/ports"
	"github.com/gofiber/fiber/v2"
)

type RateLimitHandler struct {
	service ports.RateLimitService
}

func NewRateLimitHandler(service ports.RateLimitService) *RateLimitHandler {
	return &RateLimitHandler{service: service}
}

// ListBlocks godoc
// @Summary      List rate-limit blocks and stats
// @Description  Returns rate-limit settings, live counters, and blocked IP history (superadmin only)
// @Tags         security
// @Produce      json
// @Param        search query string false "Search by IP"
// @Param        status query string false "Filter by status (active, expired, unblocked)"
// @Param        limit query int false "Page size"
// @Param        offset query int false "Offset"
// @Success      200  {object}  ports.RateLimitListResponse
// @Security     Bearer
// @Router       /security/rate-limits [get]
func (h *RateLimitHandler) ListBlocks(c *fiber.Ctx) error {
	status := c.Query("status")
	switch status {
	case "", "active", "expired", "unblocked":
	default:
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid status filter"})
	}

	limit := c.QueryInt("limit", 10)
	offset := c.QueryInt("offset", 0)

	resp, err := h.service.ListBlocks(c.Context(), ports.IPBlockListRequest{
		Search: c.Query("search"),
		Status: status,
		Offset: int64(offset),
		Limit:  int64(limit),
	})
	if err != nil {
		slog.Error("Failed to list rate limit blocks", "error", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to load rate limit data"})
	}
	return c.JSON(resp)
}

// BlockIP godoc
// @Summary      Manually block an IP address
// @Description  Adds an IP address to the blacklist for at least 6 hours (superadmin only)
// @Tags         security
// @Accept       json
// @Produce      json
// @Param        request body ports.BlockIPRequest true "Block IP Request"
// @Success      201  {object}  domain.IPBlock
// @Security     Bearer
// @Router       /security/rate-limits/block [post]
func (h *RateLimitHandler) BlockIP(c *fiber.Ctx) error {
	var req ports.BlockIPRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}

	actor, _ := c.Locals("email").(string)
	if actor == "" {
		actor = "superadmin"
	}

	block, err := h.service.BlockIP(c.Context(), req, actor)
	if err != nil {
		var validationErr *ports.ValidationError
		if errors.As(err, &validationErr) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": validationErr.Message})
		}
		if errors.Is(err, ports.ErrIPAlreadyBlocked) {
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": err.Error()})
		}
		slog.Error("Failed to block IP", "ip", req.IP, "error", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to block IP address"})
	}

	return c.Status(fiber.StatusCreated).JSON(block)
}

// UnblockIP godoc
// @Summary      Unblock an IP address
// @Description  Removes an IP address from the active blacklist (superadmin only)
// @Tags         security
// @Produce      json
// @Param        ip path string true "IP address"
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Router       /security/rate-limits/{ip}/unblock [post]
func (h *RateLimitHandler) UnblockIP(c *fiber.Ctx) error {
	ip := c.Params("ip")
	actor, _ := c.Locals("email").(string)
	if actor == "" {
		actor = "superadmin"
	}

	if err := h.service.UnblockIP(c.Context(), ip, actor); err != nil {
		var validationErr *ports.ValidationError
		if errors.As(err, &validationErr) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": validationErr.Message})
		}
		if errors.Is(err, ports.ErrIPNotBlocked) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": err.Error()})
		}
		slog.Error("Failed to unblock IP", "ip", ip, "error", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to unblock IP address"})
	}

	return c.JSON(fiber.Map{"message": "IP address unblocked", "ip": ip})
}
