// Package notify tells an outside system how a release ended.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// Message is the JSON body of the webhook. After a crash the same message may
// be sent twice, so receivers should ignore an ID they have already seen.
type Message struct {
	ID          string `json:"id"`
	Release     string `json:"release"`
	App         string `json:"app"`
	Outcome     string `json:"outcome"`
	Reason      string `json:"reason,omitempty"`
	Image       string `json:"image"`
	StableImage string `json:"stableImage,omitempty"`
	Namespace   string `json:"namespace"`
	CreatedAt   string `json:"createdAt"`
	// TrafficStartedAt is empty if the new version never served users.
	TrafficStartedAt string `json:"trafficStartedAt,omitempty"`
	FinishedAt       string `json:"finishedAt"`
}

// Send posts the message. Errors never contain the URL, because webhook URLs
// often include a secret token and errors are saved in the release status.
func Send(ctx context.Context, client *http.Client, target string, m Message) error {
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return errors.New("the webhook URL is not valid")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return fmt.Errorf("sending the webhook: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("the webhook returned %s", resp.Status)
	}
	return nil
}
