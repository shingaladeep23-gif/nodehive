// Package gwwire is the gatewayd side of the /gateway/* control-plane API
// (orchestrator increment 2). Outbound-only HTTPS, bearer nh_gw_ token — the
// same posture as the host agent's wire client.
package gwwire

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"nodehive/gateway/internal/gwapply"
)

type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// Register enrols the gateway with a one-time token; returns the steady token.
func (c *Client) Register(ctx context.Context, enrollToken, wgPubkey string) (string, error) {
	body, _ := json.Marshal(map[string]string{"enrollment_token": enrollToken, "wg_pubkey": wgPubkey})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/gateway/register", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("register: status %d", resp.StatusCode)
	}
	var out struct {
		GwToken string `json:"gw_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	return out.GwToken, nil
}

// Peers fetches the desired state, sending the last generation so an unchanged
// state returns cheaply.
func (c *Client) Peers(ctx context.Context, lastGen string) (gwapply.Desired, error) {
	url := c.BaseURL + "/gateway/peers"
	if lastGen != "" {
		url += "?generation=" + lastGen
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := c.http().Do(req)
	if err != nil {
		return gwapply.Desired{}, err
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode != http.StatusOK {
		return gwapply.Desired{}, fmt.Errorf("peers: status %d", resp.StatusCode)
	}
	var d gwapply.Desired
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err := json.Unmarshal(b, &d); err != nil {
		return gwapply.Desired{}, err
	}
	return d, nil
}

// ReportConnections posts a batch of connect/disconnect events.
func (c *Client) ReportConnections(ctx context.Context, events []gwapply.ConnEvent) error {
	if len(events) == 0 {
		return nil
	}
	// Stamp each event with a timestamp the control plane records.
	type stamped struct {
		gwapply.ConnEvent
		At string `json:"at"`
	}
	now := time.Now().UTC().Format(time.RFC3339)
	batch := make([]stamped, 0, len(events))
	for _, e := range events {
		batch = append(batch, stamped{e, now})
	}
	body, _ := json.Marshal(map[string]any{"events": batch})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/gateway/connections", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("connections: status %d", resp.StatusCode)
	}
	return nil
}
