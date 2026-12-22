package notify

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

// TeamsWebhookNotifier sends Adaptive Card notifications via Microsoft Teams Workflows
// (Power Automate Incoming Webhook). Uses the recipient's personal webhook URL first,
// falling back to DefaultWebhookURL if unset.
type TeamsWebhookNotifier struct {
	DefaultWebhookURL string
	HTTPClient        *http.Client
}

func NewTeamsWebhookNotifier(defaultWebhookURL string) *TeamsWebhookNotifier {
	return &TeamsWebhookNotifier{
		DefaultWebhookURL: strings.TrimSpace(defaultWebhookURL),
		HTTPClient: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

func (n *TeamsWebhookNotifier) Notify(ctx context.Context, event Event) error {
	webhookURL := strings.TrimSpace(event.To.TeamsWebhookURL)
	if webhookURL == "" {
		webhookURL = n.DefaultWebhookURL
	}
	if webhookURL == "" {
		return nil
	}

	payload := buildTeamsAdaptiveCard(event)
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal teams payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build teams webhook request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := n.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("send teams webhook: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("teams webhook returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

func buildTeamsAdaptiveCard(e Event) map[string]any {
	header := "새 AI 요청 도착"
	switch e.Type {
	case EventReply:
		header = "AI 요청 회신 도착"
	case EventStatusChanged:
		header = "AI 요청 상태 변경"
	}

	fromLabel := e.From.Name
	if e.From.Team != "" {
		fromLabel = fmt.Sprintf("%s (%s)", e.From.Name, e.From.Team)
	}
	toLabel := e.To.Name
	if e.To.Team != "" {
		toLabel = fmt.Sprintf("%s (%s)", e.To.Name, e.To.Team)
	}

	summary := truncateSummary(e.Summary, 240)

	return map[string]any{
		"type": "message",
		"attachments": []map[string]any{
			{
				"contentType": "application/vnd.microsoft.card.adaptive",
				"contentUrl":  nil,
				"content": map[string]any{
					"$schema": "http://adaptivecards.io/schemas/adaptive-card.json",
					"type":    "AdaptiveCard",
					"version": "1.4",
					"body": []map[string]any{
						{
							"type":   "TextBlock",
							"size":   "Medium",
							"weight": "Bolder",
							"text":   fmt.Sprintf("[%s] %s", header, e.Title),
							"wrap":   true,
						},
						{
							"type": "FactSet",
							"facts": []map[string]string{
								{"title": "요청 ID", "value": e.RequestID},
								{"title": "발신", "value": fromLabel},
								{"title": "수신", "value": toLabel},
								{"title": "상태", "value": e.Status},
							},
						},
						{
							"type": "TextBlock",
							"text": summary,
							"wrap": true,
						},
						{
							"type":      "TextBlock",
							"isSubtle":  true,
							"size":      "Small",
							"wrap":      true,
							"text":      fmt.Sprintf("Claude Code 또는 Antigravity에서 check_inbox(request_id=%q)로 확인하세요.", e.RequestID),
							"separator": true,
						},
					},
				},
			},
		},
	}
}

func truncateSummary(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}
