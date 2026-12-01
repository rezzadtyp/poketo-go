package poketo

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// ServiceStatus is Poketo's public health report (https://poketo.id/status).
type ServiceStatus struct {
	// Overall is "operational", "degraded" or "down".
	Overall    string            `json:"overall"`
	UpdatedAt  time.Time         `json:"updatedAt"`
	Components []StatusComponent `json:"components"`
}

// StatusComponent is one checked part: api, checkout, doku or webhooks.
type StatusComponent struct {
	Key       string    `json:"key"`
	Status    string    `json:"status"`
	LatencyMs int       `json:"latencyMs"`
	CheckedAt time.Time `json:"checkedAt"`
	Uptime90d float64   `json:"uptime90d"`
	History   []struct {
		Day    string   `json:"day"`    // YYYY-MM-DD
		Uptime *float64 `json:"uptime"` // nil when there is no data
	} `json:"history"`
}

// Status returns Poketo's public service status. It needs no API key.
func (c *Client) Status(ctx context.Context) (*ServiceStatus, error) {
	u := strings.TrimSuffix(c.baseURL, "/v1") + "/public/status"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	var out struct {
		Status *ServiceStatus `json:"status"`
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("poketo: status: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("poketo: status: HTTP %d", resp.StatusCode)
	}
	if err := decodeJSON(resp.Body, &out); err != nil {
		return nil, fmt.Errorf("poketo: status: %w", err)
	}
	if out.Status == nil {
		return nil, errors.New("poketo: status: empty response")
	}
	return out.Status, nil
}
