// Package notification delivers email/webhook/Slack/in-app notifications and
// subscribes to broad domain events. See docs/03-engineering-design.md (1.11).
package notification

import (
	"crypto/subtle"
	"fmt"
	"strings"

	"github.com/gofiber/fiber/v2"

	apperrors "github.com/bdsplatform/platform/backend/libs/errors"
)

type alertmanagerWebhook struct {
	Status string              `json:"status"`
	Alerts []alertmanagerAlert `json:"alerts"`
}

type alertmanagerAlert struct {
	Status      string            `json:"status"`
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`
}

// RegisterRoutesWithDeps registers routes with injected dependencies.
func RegisterRoutesWithDeps(app *fiber.App, h *Handler, verifier TokenVerifier) {
	auth := RequireAuth(verifier)

	v1 := app.Group("/v1")

	// Organization-scoped routes
	orgs := v1.Group("/organizations/:orgId", auth)

	// Notification channels
	channels := orgs.Group("/channels")
	channels.Post("", h.CreateChannel)
	channels.Get("", h.ListChannels)
	channels.Get("/:channelId", h.GetChannel)
	channels.Patch("/:channelId", h.UpdateChannel)
	channels.Delete("/:channelId", h.DeleteChannel)
	channels.Post("/:channelId/test", h.TestChannel)

	// User preferences
	prefs := orgs.Group("/preferences")
	prefs.Get("", h.GetPreferences)
	prefs.Put("", h.UpdatePreference)

	// Notifications
	notifs := orgs.Group("/notifications")
	notifs.Post("", h.SendNotification)
	notifs.Get("", h.ListNotifications)
	notifs.Get("/:notificationId", h.GetNotification)

	// Webhooks
	webhooks := orgs.Group("/webhooks")
	webhooks.Post("", h.CreateWebhook)
	webhooks.Get("", h.ListWebhooks)
	webhooks.Delete("/:webhookId", h.DeleteWebhook)

	// Dead letter queue
	dlq := orgs.Group("/dlq")
	dlq.Get("", h.ListDLQ)
	dlq.Post("/replay", h.ReplayDLQ)
	dlq.Post("/discard", h.DiscardDLQ)
}

// RegisterAlertmanagerWebhook registers the local Alertmanager integration.
// The route is disabled unless both token and orgID are configured.
func RegisterAlertmanagerWebhook(app *fiber.App, svc *Service, token, orgID string) {
	if token == "" || orgID == "" {
		return
	}

	app.Post("/internal/v1/alerts", func(c *fiber.Ctx) error {
		provided := strings.TrimPrefix(c.Get("Authorization"), "Bearer ")
		if len(provided) != len(token) ||
			subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
			return apperrors.Unauthenticated("invalid alertmanager token")
		}

		var payload alertmanagerWebhook
		if err := c.BodyParser(&payload); err != nil {
			return apperrors.Validation("invalid Alertmanager payload")
		}

		delivered := 0
		for _, alert := range payload.Alerts {
			status := alert.Status
			if status == "" {
				status = payload.Status
			}
			eventType := EventAlertFiring
			if status == "resolved" {
				eventType = EventAlertResolved
			}
			title := alert.Annotations["summary"]
			if title == "" {
				title = alert.Labels["alertname"]
			}
			if title == "" {
				title = "Platform alert"
			}
			body := alert.Annotations["description"]
			if body == "" {
				body = fmt.Sprintf("%s is %s", title, status)
			}
			severity := alert.Labels["severity"]
			if severity == "" {
				severity = SeverityWarning
			}
			if _, err := svc.SendNotification(c.Context(), orgID, SendNotificationRequest{
				EventType: eventType,
				Title:     title,
				Body:      body,
				Severity:  severity,
				Metadata: map[string]interface{}{
					"source": "alertmanager",
					"status": status,
					"labels": alert.Labels,
				},
			}); err != nil {
				return err
			}
			delivered++
		}

		return c.Status(fiber.StatusAccepted).JSON(fiber.Map{"accepted": delivered})
	})
}

// RegisterRoutes mounts notification routes onto the app.
// This is a stub for the httpserver package compatibility.
func RegisterRoutes(app *fiber.App) {
	g := app.Group("/v1")
	_ = g
	// Routes are registered via RegisterRoutesWithDeps after service initialization.
}
