package watch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Color for Discord embeds (0xRRGGBB).
const (
	colorWarning  = 0xE0A800
	colorCritical = 0xD7263D
)

// Slack posts {"text": ...} to an Incoming Webhook URL.
type Slack struct {
	URL  string
	HTTP *http.Client
}

func (s *Slack) Name() string { return "slack" }

func (s *Slack) Notify(ctx context.Context, a Alert) error {
	icon := ":warning:"
	if a.Severity == "critical" {
		icon = ":rotating_light:"
	}
	text := fmt.Sprintf("%s *%s* · `%s`\n%s", icon, a.Service, a.Rule, a.Message)
	if a.Project != "" {
		text += fmt.Sprintf("\nProject `%s`", a.Project)
	}
	if a.Region != "" {
		text += " / region `" + a.Region + "`"
	}
	if a.URL != "" {
		text += "\n<" + a.URL + "|open service>"
	}
	payload := map[string]any{"text": text}
	return postWebhook(ctx, s.client(), s.URL, payload)
}

func (s *Slack) client() *http.Client { return httpClient(s.HTTP) }

// Discord posts an embed to a channel webhook URL.
type Discord struct {
	URL  string
	HTTP *http.Client
}

func (d *Discord) Name() string { return "discord" }

func (d *Discord) Notify(ctx context.Context, a Alert) error {
	color := colorWarning
	if a.Severity == "critical" {
		color = colorCritical
	}
	desc := a.Message
	if a.Project != "" {
		desc += "\nProject: `" + a.Project + "`"
	}
	if a.Region != "" {
		desc += " · region: `" + a.Region + "`"
	}
	if a.URL != "" {
		desc += "\n" + a.URL
	}
	payload := map[string]any{
		"username": "gcrun",
		"embeds": []map[string]any{{
			"title":       fmt.Sprintf("%s — %s", strings.ToUpper(a.Severity), a.Service),
			"description": desc,
			"color":       color,
			"timestamp":   a.At.UTC().Format(time.RFC3339),
			"footer":      map[string]string{"text": "gcrun watch · " + a.Rule},
		}},
	}
	return postWebhook(ctx, httpClient(d.HTTP), d.URL, payload)
}

// Generic posts the raw Alert as JSON — for n8n, Make, a Lambda URL, etc.
type Generic struct {
	URL  string
	HTTP *http.Client
}

func (g *Generic) Name() string { return "webhook" }

func (g *Generic) Notify(ctx context.Context, a Alert) error {
	return postWebhook(ctx, httpClient(g.HTTP), g.URL, a)
}

func httpClient(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func postWebhook(ctx context.Context, c *http.Client, endpoint string, payload any) error {
	if strings.TrimSpace(endpoint) == "" {
		return fmt.Errorf("Webhook URL is empty")
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "gcrun-watch")
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", MaskURL(endpoint), err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("%s: HTTP %d %s", MaskURL(endpoint), resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

// MaskURL hides the secret part of a webhook URL for logs and reports.
func MaskURL(raw string) string {
	i := strings.Index(raw, "://")
	if i < 0 {
		return "****"
	}
	scheme, rest := raw[:i+3], raw[i+3:]
	if j := strings.IndexByte(rest, '/'); j > 0 {
		host := rest[:j]
		return scheme + host + "/…/" + tail(rest[j:], 4)
	}
	return scheme + "…" + tail(rest, 4)
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

// ParseNotifiers builds notifiers from CLI/env values. Empty URLs are skipped.
func ParseNotifiers(slackURL, discordURL, genericURL string) []Notifier {
	var out []Notifier
	if strings.TrimSpace(slackURL) != "" {
		out = append(out, &Slack{URL: slackURL})
	}
	if strings.TrimSpace(discordURL) != "" {
		out = append(out, &Discord{URL: discordURL})
	}
	if strings.TrimSpace(genericURL) != "" {
		out = append(out, &Generic{URL: genericURL})
	}
	return out
}
