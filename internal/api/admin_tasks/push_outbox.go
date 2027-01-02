package admin_tasks

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"odyssey/pkg/push"
	"odyssey/pkg/shared"
)

type pushOutboxRow struct {
	ID       int64  `json:"id"`
	UID      string `json:"uid"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	URL      string `json:"url"`
	Attempts int    `json:"attempts"`
}

// HandlePushOutboxCron dispatches pending push notifications queued in
// odyssey_push_outbox by database triggers (covers direct SQL/RPC actions too).
func (a *API) HandlePushOutboxCron(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		shared.WriteJSONError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if secret := strings.TrimSpace(os.Getenv("CRON_SECRET")); secret != "" {
		if strings.TrimSpace(r.Header.Get("Authorization")) != "Bearer "+secret {
			shared.WriteJSONError(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}
	if a.pushNotifier == nil {
		shared.WriteJSONError(w, "layanan push notification belum dikonfigurasi", http.StatusServiceUnavailable)
		return
	}

	sent, failed := a.FlushPushOutbox(r.Context(), 25)
	shared.WriteJSON(w, http.StatusOK, map[string]any{
		"success":      true,
		"sent_count":   sent,
		"failed_count": failed,
	})
}

// FlushPushOutbox sends up to limit unsent notifications from odyssey_push_outbox.
func (a *API) FlushPushOutbox(ctx context.Context, limit int) (sent int, failed int) {
	if a.pushNotifier == nil || limit <= 0 {
		return 0, 0
	}
	params := fmt.Sprintf("sent_at=is.null&attempts=lt.5&select=id,uid,title,body,url,attempts&order=id.asc&limit=%d", limit)
	raw, err := a.client.Get(ctx, "odyssey_push_outbox", params)
	if err != nil || len(raw) <= 2 {
		return 0, 0
	}
	var rows []pushOutboxRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		return 0, 0
	}
	nowUTC := time.Now().UTC().Format(time.RFC3339)
	for _, row := range rows {
		uid := strings.TrimSpace(row.UID)
		if uid == "" {
			continue
		}
		targetURL := strings.TrimSpace(row.URL)
		if targetURL == "" {
			targetURL = "/#/"
		}
		err := a.pushNotifier.SendToUser(ctx, uid, push.Notification{
			Title: row.Title,
			Body:  row.Body,
			URL:   targetURL,
		})
		if err != nil {
			failed++
			log.Printf("push_outbox: send failed id=%d uid=%q: %v", row.ID, uid, err)
			_, _ = a.client.Mutate(ctx, http.MethodPatch, "odyssey_push_outbox", map[string]any{
				"attempts":   row.Attempts + 1,
				"last_error": err.Error(),
			}, fmt.Sprintf("id=eq.%d", row.ID))
			continue
		}
		sent++
		_, _ = a.client.Mutate(ctx, http.MethodPatch, "odyssey_push_outbox", map[string]any{
			"sent_at":    nowUTC,
			"attempts":   row.Attempts + 1,
			"last_error": nil,
		}, fmt.Sprintf("id=eq.%d", row.ID))
	}
	return sent, failed
}
