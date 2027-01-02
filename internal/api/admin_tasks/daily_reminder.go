package admin_tasks

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"odyssey/pkg/push"
	"odyssey/pkg/shared"
)

const dailyReminderNotifType = "DAILY_REMINDER"

// HandleDailyReminderCron sends at most one consolidated evening reminder per
// active member who still has unsubmitted or rejected tasks today.
func (a *API) HandleDailyReminderCron(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		shared.WriteJSONError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if secret := strings.TrimSpace(os.Getenv("CRON_SECRET")); secret != "" {
		authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
		if authHeader != "Bearer "+secret {
			shared.WriteJSONError(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}
	if a.pushNotifier == nil {
		shared.WriteJSONError(w, "layanan push notification belum dikonfigurasi", http.StatusServiceUnavailable)
		return
	}

	res, err := a.runDailyReminders(r.Context(), time.Now())
	if err != nil {
		shared.WriteJSONError(w, "gagal menjalankan pengingat harian: "+err.Error(), http.StatusInternalServerError)
		return
	}
	a.FlushPushOutbox(r.Context(), 25)
	shared.WriteJSON(w, http.StatusOK, res)
}

type dailyReminderResult struct {
	Success      bool   `json:"success"`
	Date         string `json:"date"`
	Skipped      bool   `json:"skipped,omitempty"`
	Reason       string `json:"reason,omitempty"`
	SentCount    int    `json:"sent_count"`
	SkippedCount int    `json:"skipped_count"`
}

func (a *API) runDailyReminders(ctx context.Context, now time.Time) (dailyReminderResult, error) {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	localNow := now.In(loc)
	today := localNow.Format("2006-01-02")
	hour := localNow.Hour()
	if hour < 7 || hour >= 21 {
		return dailyReminderResult{
			Success: true,
			Date:    today,
			Skipped: true,
			Reason:  "quiet_hours",
		}, nil
	}

	membersRaw, err := a.client.Get(ctx, "odyssey_user_profiles", "is_active=eq.true&role=eq.MEMBER&select=uid,family_id")
	if err != nil {
		return dailyReminderResult{}, err
	}
	var members []struct {
		UID      string `json:"uid"`
		FamilyID string `json:"family_id"`
	}
	if len(membersRaw) > 2 {
		if err := json.Unmarshal(membersRaw, &members); err != nil {
			return dailyReminderResult{}, err
		}
	}

	tasksRaw, err := a.client.Get(ctx, "odyssey_tasks", fmt.Sprintf("active_date=eq.%s&is_active=eq.true&select=id,family_id,target_scope,target_user_uid", today))
	if err != nil {
		return dailyReminderResult{}, err
	}
	var activeTasks []struct {
		ID            int64  `json:"id"`
		FamilyID      string `json:"family_id"`
		TargetScope   string `json:"target_scope"`
		TargetUserUID string `json:"target_user_uid"`
	}
	if len(tasksRaw) > 2 {
		if err := json.Unmarshal(tasksRaw, &activeTasks); err != nil {
			return dailyReminderResult{}, err
		}
	}

	sent := 0
	skipped := 0
	for _, m := range members {
		uid := strings.TrimSpace(m.UID)
		if uid == "" {
			continue
		}

		// Collect tasks applicable to this member today
		var taskIDs []string
		for _, t := range activeTasks {
			if m.FamilyID != "" && t.FamilyID != "" && t.FamilyID != m.FamilyID {
				continue
			}
			scope := strings.ToUpper(strings.TrimSpace(t.TargetScope))
			if scope == "USER" && strings.TrimSpace(t.TargetUserUID) != uid {
				continue
			}
			taskIDs = append(taskIDs, strconv.FormatInt(t.ID, 10))
		}
		if len(taskIDs) == 0 {
			skipped++
			continue
		}

		// Check latest submission status per task
		latestStatus := make(map[int64]string, len(taskIDs))
		subParams := fmt.Sprintf("user_uid=eq.%s&task_id=in.(%s)&select=id,task_id,status&order=id.desc", uid, strings.Join(taskIDs, ","))
		if subRaw, subErr := a.client.Get(ctx, "odyssey_task_submissions", subParams); subErr == nil && len(subRaw) > 2 {
			var subs []struct {
				ID     int64  `json:"id"`
				TaskID int64  `json:"task_id"`
				Status string `json:"status"`
			}
			if json.Unmarshal(subRaw, &subs) == nil {
				for _, s := range subs {
					if _, exists := latestStatus[s.TaskID]; !exists {
						latestStatus[s.TaskID] = strings.ToUpper(strings.TrimSpace(s.Status))
					}
				}
			}
		}

		unsubmitted := 0
		revisions := 0
		for _, idStr := range taskIDs {
			tid, _ := strconv.ParseInt(idStr, 10, 64)
			st, ok := latestStatus[tid]
			if !ok {
				unsubmitted++
			} else if st == "REJECTED" {
				revisions++
			}
		}
		if unsubmitted == 0 && revisions == 0 {
			skipped++
			continue
		}

		// Dedupe check via odyssey_push_logs
		logParams := fmt.Sprintf("uid=eq.%s&notif_type=eq.%s&notif_date=eq.%s&select=id&limit=1", uid, dailyReminderNotifType, today)
		if logRaw, logErr := a.client.Get(ctx, "odyssey_push_logs", logParams); logErr == nil && len(logRaw) > 2 && strings.TrimSpace(string(logRaw)) != "[]" {
			skipped++
			continue
		}

		var title, body string
		switch {
		case revisions > 0 && unsubmitted > 0:
			title = "Pengingat Tugas & Revisi ⏰"
			body = fmt.Sprintf("Ada %d revisi dan %d tugas belum selesai hari ini.", revisions, unsubmitted)
		case revisions > 0:
			title = "Ada Revisi Menunggu 🔄"
			body = fmt.Sprintf("Ada %d tugas yang perlu direvisi hari ini.", revisions)
		default:
			title = "Pengingat Tugas Hari Ini ⏰"
			body = fmt.Sprintf("Tinggal %d tugas belum selesai hari ini!", unsubmitted)
		}

		if err := a.pushNotifier.SendToUser(ctx, uid, push.Notification{Title: title, Body: body, URL: "/#/"}); err != nil {
			log.Printf("push: daily reminder not sent for uid %q: %v", uid, err)
			skipped++
			continue
		}

		_, _ = a.client.MutateAtomic(ctx, http.MethodPost, "odyssey_push_logs", map[string]any{
			"uid":        uid,
			"notif_type": dailyReminderNotifType,
			"notif_date": today,
		}, "", "resolution=ignore-duplicates")
		sent++
	}

	return dailyReminderResult{
		Success:      true,
		Date:         today,
		SentCount:    sent,
		SkippedCount: skipped,
	}, nil
}
