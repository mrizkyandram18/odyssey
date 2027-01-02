package admin_tasks

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"odyssey/pkg/auth"
	"odyssey/pkg/db"
	"odyssey/pkg/push"
	"odyssey/pkg/shared"
	"odyssey/pkg/tasks"
)

type TaskNotifier interface {
	SendToUser(ctx context.Context, uid string, n push.Notification) error
}

type API struct {
	client       db.SupabaseClient
	engine       *tasks.Engine
	pushNotifier TaskNotifier
}

func (a *API) SetPushNotifier(n TaskNotifier) {
	a.pushNotifier = n
}

// countCapableClient is optionally implemented by the Supabase client to
// expose PostgREST exact counts (`Prefer: count=exact`). It is a separate
// narrow interface (not part of db.SupabaseClient) so existing mocks keep
// compiling; handlers fall back to estimation when unavailable.
type countCapableClient interface {
	GetWithCount(ctx context.Context, table string, params string) ([]byte, int64, error)
}

// exactSubmissionTotal returns the exact number of submissions matching the
// same UID scope + status filter as the list query, using a lightweight
// `select=id&limit=1` count query (1 row transferred, total from
// Content-Range). Returns total=-1 when exact counting is unavailable.
func exactSubmissionTotal(ctx context.Context, client db.SupabaseClient, uids []string, statusClause string) int64 {
	cc, ok := client.(countCapableClient)
	if !ok {
		return -1
	}
	countParams := fmt.Sprintf("user_uid=in.(%s)%s&select=id&limit=1", strings.Join(uids, ","), statusClause)
	_, total, err := cc.GetWithCount(ctx, "odyssey_task_submissions", countParams)
	if err != nil || total < 0 {
		return -1
	}
	return total
}

func NewAPI(client db.SupabaseClient) *API {
	return &API{client: client, engine: tasks.DefaultEngine}
}

type TaskInput = tasks.TaskInput

type PendingSubmissionView struct {
	ID             int64          `json:"id"`
	TaskID         int64          `json:"task_id"`
	TaskTitle      string         `json:"task_title"`
	TaskType       string         `json:"task_type"`
	UserUID        string         `json:"user_uid"`
	UserName       string         `json:"user_name"`
	SubmissionType string         `json:"submission_type"`
	Status         string         `json:"status"`
	Payload        map[string]any `json:"payload"`
	CreatedAt      string         `json:"created_at"`
	RewardCoins    int            `json:"reward_coins"`
	RewardXP       int            `json:"reward_xp"`
	ReservedCoins  int            `json:"reserved_coins,omitempty"`
	CoinsEarned    int            `json:"coins_earned,omitempty"`
	XPEarned       int            `json:"xp_earned,omitempty"`
	AdminNotes     *string        `json:"admin_notes,omitempty"`
	ReviewedAt     *string        `json:"reviewed_at,omitempty"`
	TaskIsActive   *bool          `json:"task_is_active,omitempty"`
	TaskActiveDate string         `json:"task_active_date,omitempty"`
}

func (a *API) requireAdmin(w http.ResponseWriter, r *http.Request) (*auth.SessionClaims, bool) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok || claims == nil {
		shared.WriteUnauthorized(w)
		return nil, false
	}
	role := auth.NormalizeRole(claims.Role)
	if role != auth.RoleAdmin {
		shared.WriteJSONError(w, "akses ditolak: hanya untuk admin", http.StatusForbidden)
		return nil, false
	}
	return claims, true
}

func (a *API) validateTaskInput(req *TaskInput) error {
	return a.engine.ValidateTaskInput(req)
}

func (a *API) HandleListTasks(w http.ResponseWriter, r *http.Request) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()

	tz := shared.LoadConfig().Timezone
	if tz == "" {
		tz = shared.DefaultTimezone
	}
	if raw, err := a.client.Get(ctx, "odyssey_system_config", "key=eq.timezone&select=value"); err == nil && len(raw) > 0 {
		var rows []struct {
			Value string `json:"value"`
		}
		if err := json.Unmarshal(raw, &rows); err == nil && len(rows) > 0 && strings.TrimSpace(rows[0].Value) != "" {
			if _, err := time.LoadLocation(strings.TrimSpace(rows[0].Value)); err == nil {
				tz = strings.TrimSpace(rows[0].Value)
			}
		}
	}
	loc, _ := time.LoadLocation(tz)
	if loc == nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	nowInTz := time.Now().In(loc)
	todayStr := nowInTz.Format("2006-01-02")

	// Optional monthly coverage mode: GET /api/admin/tasks?month=YYYY-MM&summary=true
	monthParam := strings.TrimSpace(r.URL.Query().Get("month"))
	summaryMode := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("summary")), "true") || r.URL.Query().Get("summary") == "1"
	if monthParam != "" {
		parsedMonth, err := time.Parse("2006-01", monthParam)
		if err != nil {
			shared.WriteJSONError(w, "parameter month harus berformat YYYY-MM", http.StatusBadRequest)
			return
		}
		monthStart := time.Date(parsedMonth.Year(), parsedMonth.Month(), 1, 0, 0, 0, 0, loc)
		monthEnd := monthStart.AddDate(0, 1, -1)
		monthStartStr := monthStart.Format("2006-01-02")
		monthEndStr := monthEnd.Format("2006-01-02")

		params := fmt.Sprintf("active_date=gte.%s&active_date=lte.%s&order=active_date.asc,step_order.asc,id.asc", monthStartStr, monthEndStr)
		if claims.FamilyID != "" {
			params = fmt.Sprintf("family_id=eq.%s&%s", claims.FamilyID, params)
		}
		raw, err := a.client.Get(ctx, "odyssey_tasks", params)
		if err != nil {
			shared.WriteJSONError(w, "failed to get monthly tasks: "+err.Error(), http.StatusInternalServerError)
			return
		}
		var list []map[string]any
		if err := json.Unmarshal(raw, &list); err != nil {
			list = []map[string]any{}
		}
		if claims.FamilyID != "" {
			filtered := make([]map[string]any, 0, len(list))
			for _, item := range list {
				if famID, ok := item["family_id"].(string); !ok || famID == "" || famID == claims.FamilyID {
					filtered = append(filtered, item)
				}
			}
			list = filtered
		}

		if !summaryMode {
			shared.WriteJSON(w, http.StatusOK, list)
			return
		}

		coveredSet := make(map[string]bool)
		for _, item := range list {
			activeFlag, hasActive := item["is_active"].(bool)
			if hasActive && !activeFlag {
				continue
			}
			if ad, ok := item["active_date"].(string); ok && len(ad) >= 10 {
				coveredSet[ad[:10]] = true
			}
		}
		coveredDates := make([]string, 0, len(coveredSet))
		for d := range coveredSet {
			coveredDates = append(coveredDates, d)
		}
		sort.Strings(coveredDates)

		// Missing dates from monthStart up to today (or end of past month)
		cutoffStr := monthEndStr
		curMonthStr := nowInTz.Format("2006-01")
		if monthParam == curMonthStr && todayStr < cutoffStr {
			cutoffStr = todayStr
		}
		missingDates := make([]string, 0)
		if monthParam <= curMonthStr {
			for cur := monthStart; cur.Format("2006-01-02") <= cutoffStr; cur = cur.AddDate(0, 0, 1) {
				dStr := cur.Format("2006-01-02")
				if !coveredSet[dStr] {
					missingDates = append(missingDates, dStr)
				}
			}
		}

		shared.WriteJSON(w, http.StatusOK, map[string]any{
			"period":                 monthParam,
			"tasks":                  list,
			"covered_dates":          coveredDates,
			"missing_dates_to_today": missingDates,
			"total_tasks_in_month":   len(list),
		})
		return
	}

	date := strings.TrimSpace(r.URL.Query().Get("date"))
	// Defensive default: empty date must not silently return all tasks; default to today in system timezone
	if date == "" {
		date = todayStr
	}

	params := "order=active_date.desc,step_order.asc,id.asc"
	if claims.FamilyID != "" {
		if date != "" {
			params = fmt.Sprintf("family_id=eq.%s&active_date=eq.%s&order=step_order.asc,id.asc", claims.FamilyID, date)
		} else {
			params = fmt.Sprintf("family_id=eq.%s&order=active_date.desc,step_order.asc,id.asc", claims.FamilyID)
		}
	} else if date != "" {
		params = fmt.Sprintf("active_date=eq.%s&order=step_order.asc,id.asc", date)
	}

	raw, err := a.client.Get(ctx, "odyssey_tasks", params)
	if err != nil {
		shared.WriteJSONError(w, "failed to get tasks: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Defense in depth: filter by family_id in memory if claims.FamilyID is set
	if claims.FamilyID != "" {
		var list []map[string]any
		if err := json.Unmarshal(raw, &list); err == nil {
			filtered := make([]map[string]any, 0, len(list))
			for _, item := range list {
				if famID, ok := item["family_id"].(string); ok && famID == claims.FamilyID {
					filtered = append(filtered, item)
				}
			}
			raw, _ = json.Marshal(filtered)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.Write(raw)
}

func (a *API) HandleCreateTask(w http.ResponseWriter, r *http.Request) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()

	// Read raw body first so we can distinguish "is_active omitted" from
	// "is_active explicitly false". An omitted flag must default to true so
	// UI-created tasks are live (DB DEFAULT TRUE would otherwise be bypassed
	// by the Go bool zero value). Explicit false is always preserved.
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		shared.WriteJSONError(w, "invalid request: "+err.Error(), http.StatusBadRequest)
		return
	}
	var rawMap map[string]json.RawMessage
	_ = json.Unmarshal(bodyBytes, &rawMap)
	var req TaskInput
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		shared.WriteJSONError(w, "invalid request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if _, present := rawMap["is_active"]; !present {
		req.IsActive = true
	}

	if err := a.validateTaskInput(&req); err != nil {
		shared.WriteJSONError(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Default evaluation honors explicit input; VIDEO + essay prompt always
	// forces ADMIN_REVIEW (see ResolveEvaluationTypeForConfig).
	evalType := tasks.ResolveEvaluationTypeForConfig(req.TaskType, req.EvaluationType, req.Config)

	targetScope := strings.ToUpper(strings.TrimSpace(req.TargetScope))
	if targetScope == "" {
		targetScope = "ALL"
	}
	if targetScope != "ALL" && targetScope != "FAMILY" && targetScope != "USER" {
		shared.WriteJSONError(w, "target_scope tidak valid", http.StatusBadRequest)
		return
	}

	targetUID := strings.TrimSpace(req.TargetUserUID)
	if targetScope == "USER" {
		if targetUID == "" {
			shared.WriteJSONError(w, "target_user_uid wajib diisi untuk target user tertentu", http.StatusBadRequest)
			return
		}
		// Validate target user exists and belongs to admin's family
		uRaw, err := a.client.Get(ctx, "odyssey_user_profiles", fmt.Sprintf("uid=eq.%s", targetUID))
		if err != nil || len(uRaw) == 0 {
			shared.WriteJSONError(w, "user target tidak ditemukan", http.StatusBadRequest)
			return
		}
		type UserCheck struct {
			FamilyID string `json:"family_id"`
		}
		var uChecks []UserCheck
		_ = json.Unmarshal(uRaw, &uChecks)
		if len(uChecks) > 0 && claims.FamilyID != "" && uChecks[0].FamilyID != "" && uChecks[0].FamilyID != claims.FamilyID {
			shared.WriteJSONError(w, "akses ditolak: user target bukan milik keluarga Anda", http.StatusForbidden)
			return
		}
	}

	// Validate duplicate active step_order for same family/date
	if req.StepOrder > 0 && strings.TrimSpace(req.ActiveDate) != "" {
		dupParams := fmt.Sprintf("family_id=eq.%s&active_date=eq.%s&step_order=eq.%d&is_active=eq.true&select=id", claims.FamilyID, strings.TrimSpace(req.ActiveDate), req.StepOrder)
		if dupRaw, err := a.client.Get(ctx, "odyssey_tasks", dupParams); err == nil && len(dupRaw) > 2 && strings.TrimSpace(string(dupRaw)) != "[]" {
			var dups []map[string]any
			_ = json.Unmarshal(dupRaw, &dups)
			if len(dups) > 0 {
				shared.WriteJSONError(w, "step_order sudah digunakan untuk tanggal tersebut", http.StatusBadRequest)
				return
			}
		}
	}

	payload := map[string]any{
		"title":           req.Title,
		"description":     req.Description,
		"task_type":       req.TaskType,
		"evaluation_type": evalType,
		"step_order":      req.StepOrder,
		"reward_coins":    req.RewardCoins,
		"reward_xp":       req.RewardXP,
		"config":          req.Config,
		"target_scope":    targetScope,
		"is_active":       req.IsActive,
		"created_by":      claims.UID,
		"family_id":       claims.FamilyID,
	}
	if targetScope == "USER" {
		payload["target_user_uid"] = targetUID
	}
	if req.ActiveDate != "" {
		payload["active_date"] = req.ActiveDate
	}

	raw, err := a.client.MutateAtomic(ctx, http.MethodPost, "odyssey_tasks", payload, "", "return=representation")
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") || strings.Contains(err.Error(), "uq_tasks_family_date_step_active") || strings.Contains(err.Error(), "23505") {
			shared.WriteJSONError(w, "step_order sudah digunakan untuk tanggal tersebut", http.StatusBadRequest)
			return
		}
		shared.WriteJSONError(w, "gagal membuat tugas: "+err.Error(), http.StatusInternalServerError)
		return
	}
	a.notifyTaskCreated(ctx, claims.FamilyID, targetScope, targetUID, req.Title, req.ActiveDate, req.RewardCoins, req.IsActive)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	w.Write(raw)
}

func (a *API) notifyTaskCreated(ctx context.Context, familyID, targetScope, targetUID, taskTitle, activeDate string, coins int, isActive bool) int {
	if a.pushNotifier == nil || !isActive {
		return 0
	}
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	today := time.Now().In(loc).Format("2006-01-02")
	trimmedDate := strings.TrimSpace(activeDate)
	title := "Tugas Baru Tersedia! 🎯"
	body := strings.TrimSpace(taskTitle)
	if coins > 0 {
		body = fmt.Sprintf("%s (+%d Koin)", body, coins)
	}
	if trimmedDate != "" && trimmedDate != today {
		title = "Tugas Baru Dijadwalkan 📅"
		body = fmt.Sprintf("%s • %s", body, trimmedDate)
	}
	notif := push.Notification{Title: title, Body: body, URL: "/#/"}

	if targetScope == "USER" {
		if targetUID == "" {
			return 0
		}
		if err := a.pushNotifier.SendToUser(ctx, targetUID, notif); err != nil {
			log.Printf("push: task notification not sent for uid %q: %v", targetUID, err)
			return 0
		}
		return 1
	}

	if familyID == "" {
		return 0
	}
	raw, err := a.client.Get(ctx, "odyssey_user_profiles", fmt.Sprintf("family_id=eq.%s&is_active=eq.true&role=eq.MEMBER&select=uid", familyID))
	if err != nil || len(raw) == 0 {
		return 0
	}
	var members []struct {
		UID string `json:"uid"`
	}
	if err := json.Unmarshal(raw, &members); err != nil {
		return 0
	}
	sent := 0
	for _, m := range members {
		uid := strings.TrimSpace(m.UID)
		if uid == "" {
			continue
		}
		if err := a.pushNotifier.SendToUser(ctx, uid, notif); err != nil {
			log.Printf("push: task notification not sent for uid %q: %v", uid, err)
			continue
		}
		sent++
	}
	return sent
}

func (a *API) HandleNotifyTask(w http.ResponseWriter, r *http.Request, taskID int64) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	if a.pushNotifier == nil {
		shared.WriteJSONError(w, "layanan push notification belum dikonfigurasi", http.StatusServiceUnavailable)
		return
	}
	ctx := r.Context()
	raw, err := a.client.Get(ctx, "odyssey_tasks", fmt.Sprintf("id=eq.%d&select=id,family_id,title,reward_coins,active_date,target_scope,target_user_uid,is_active", taskID))
	if err != nil || len(raw) <= 2 {
		shared.WriteJSONError(w, "task not found", http.StatusNotFound)
		return
	}
	var rows []struct {
		ID            int64  `json:"id"`
		FamilyID      string `json:"family_id"`
		Title         string `json:"title"`
		RewardCoins   int    `json:"reward_coins"`
		ActiveDate    string `json:"active_date"`
		TargetScope   string `json:"target_scope"`
		TargetUserUID string `json:"target_user_uid"`
		IsActive      bool   `json:"is_active"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil || len(rows) == 0 {
		shared.WriteJSONError(w, "task not found", http.StatusNotFound)
		return
	}
	task := rows[0]
	if claims.FamilyID != "" && task.FamilyID != "" && task.FamilyID != claims.FamilyID {
		shared.WriteJSONError(w, "akses ditolak: tugas bukan milik keluarga Anda", http.StatusForbidden)
		return
	}
	if !task.IsActive {
		shared.WriteJSONError(w, "tugas tidak aktif", http.StatusBadRequest)
		return
	}
	scope := strings.ToUpper(strings.TrimSpace(task.TargetScope))
	if scope == "" {
		scope = "ALL"
	}
	sent := a.notifyTaskCreated(ctx, task.FamilyID, scope, strings.TrimSpace(task.TargetUserUID), task.Title, task.ActiveDate, task.RewardCoins, task.IsActive)
	shared.WriteJSON(w, http.StatusOK, map[string]any{
		"success":      true,
		"sent_count":   sent,
		"target_scope": scope,
	})
}

func (a *API) HandleUpdateTask(w http.ResponseWriter, r *http.Request, taskID int64) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()

	// Verify family ownership
	tRaw, err := a.client.Get(ctx, "odyssey_tasks", fmt.Sprintf("id=eq.%d", taskID))
	if err != nil || len(tRaw) == 0 {
		shared.WriteJSONError(w, "task not found", http.StatusNotFound)
		return
	}
	type taskFamilyCheck struct {
		FamilyID string `json:"family_id"`
	}
	var checks []taskFamilyCheck
	_ = json.Unmarshal(tRaw, &checks)
	if len(checks) > 0 && claims.FamilyID != "" && checks[0].FamilyID != "" && checks[0].FamilyID != claims.FamilyID {
		shared.WriteJSONError(w, "akses ditolak: tugas bukan milik keluarga Anda", http.StatusForbidden)
		return
	}

	var patch map[string]any
	if err := shared.ReadJSON(r, &patch); err != nil {
		shared.WriteJSONError(w, "invalid json patch", http.StatusBadRequest)
		return
	}

	// Submission guard: task_type is immutable once submissions exist
	if newTypeRaw, hasType := patch["task_type"]; hasType {
		if newTypeStr, ok := newTypeRaw.(string); ok && newTypeStr != "" {
			var existing []map[string]any
			_ = json.Unmarshal(tRaw, &existing)
			existingType := ""
			if len(existing) > 0 {
				if tt, ok := existing[0]["task_type"].(string); ok {
					existingType = tt
				}
			}
			if existingType != "" && newTypeStr != existingType {
				subRaw, _ := a.client.Get(ctx, "odyssey_task_submissions", fmt.Sprintf("task_id=eq.%d&select=id&limit=1", taskID))
				var subs []map[string]any
				_ = json.Unmarshal(subRaw, &subs)
				if len(subs) > 0 {
					shared.WriteJSONError(w, "Jenis tugas tidak dapat diubah karena tugas ini sudah memiliki submission. Buat tugas baru jika ingin mengganti jenis tugas.", http.StatusBadRequest)
					return
				}
			}
		}
	}

	// Validate effective task_type + config atomically (always, not only when config present)
	effectiveType := ""
	effectiveConfig := map[string]any{}
	// Resolve effective type
	if tt, ok := patch["task_type"].(string); ok && tt != "" {
		effectiveType = tt
	} else {
		var existing []map[string]any
		_ = json.Unmarshal(tRaw, &existing)
		if len(existing) > 0 {
			if tt, ok := existing[0]["task_type"].(string); ok {
				effectiveType = tt
			}
		}
	}
	// Resolve effective config
	if cfgRaw, hasCfg := patch["config"]; hasCfg {
		if cfgMap, ok := cfgRaw.(map[string]any); ok {
			effectiveConfig = cfgMap
		} else if cfgRaw == nil {
			effectiveConfig = map[string]any{}
		}
	} else {
		var existing []map[string]any
		_ = json.Unmarshal(tRaw, &existing)
		if len(existing) > 0 {
			if cfg, ok := existing[0]["config"].(map[string]any); ok {
				effectiveConfig = cfg
			}
		}
	}
	if effectiveType != "" {
		tmpInput := &tasks.TaskInput{
			Title:    "patch-validation",
			TaskType: effectiveType,
			Config:   effectiveConfig,
		}
		if rc, ok := patch["reward_coins"].(float64); ok {
			tmpInput.RewardCoins = int(rc)
		} else {
			// Use existing reward for validation fallback
			var existing []map[string]any
			_ = json.Unmarshal(tRaw, &existing)
			if len(existing) > 0 {
				if rc2, ok := existing[0]["reward_coins"].(float64); ok {
					tmpInput.RewardCoins = int(rc2)
				} else {
					tmpInput.RewardCoins = 50
				}
			} else {
				tmpInput.RewardCoins = 50
			}
		}
		if rx, ok := patch["reward_xp"].(float64); ok {
			tmpInput.RewardXP = int(rx)
		} else {
			var existing []map[string]any
			_ = json.Unmarshal(tRaw, &existing)
			if len(existing) > 0 {
				if rx2, ok := existing[0]["reward_xp"].(float64); ok {
					tmpInput.RewardXP = int(rx2)
				} else {
					tmpInput.RewardXP = 100
				}
			} else {
				tmpInput.RewardXP = 100
			}
		}
		tmpInput.StepOrder = 1
		if err := a.validateTaskInput(tmpInput); err != nil {
			shared.WriteJSONError(w, err.Error(), http.StatusBadRequest)
			return
		}
	}

	// Keep stored evaluation_type in sync when config/task_type changes.
	// The effective value is derived deterministically from the effective
	// type+config (VIDEO + essay prompt ⇒ ADMIN_REVIEW), so adding or
	// removing an essay prompt flips correctly in both directions.
	// An explicitly patched evaluation_type is always respected, and
	// edits that touch neither config nor task_type keep the stored value.
	if _, hasEval := patch["evaluation_type"]; !hasEval && effectiveType != "" {
		_, touchesCfg := patch["config"]
		_, touchesType := patch["task_type"]
		if touchesCfg || touchesType {
			patch["evaluation_type"] = tasks.ResolveEvaluationTypeForConfig(effectiveType, "", effectiveConfig)
		}
	}

	// Validate active_date format and handle moving task to another date without step_order collision
	_, hasStep := patch["step_order"]
	newDateRaw, hasDate := patch["active_date"]
	if hasDate || hasStep {
		var existing []map[string]any
		_ = json.Unmarshal(tRaw, &existing)
		var effStep float64
		var origActiveDate string
		var effActiveDate string
		var effIsActive bool = true
		var effFamilyID string
		if len(existing) > 0 {
			if v, ok := existing[0]["step_order"].(float64); ok {
				effStep = v
			}
			if v, ok := existing[0]["active_date"].(string); ok {
				origActiveDate = strings.TrimSpace(v)
				if len(origActiveDate) >= 10 {
					origActiveDate = origActiveDate[:10]
				}
				effActiveDate = origActiveDate
			}
			if v, ok := existing[0]["is_active"].(bool); ok {
				effIsActive = v
			}
			if v, ok := existing[0]["family_id"].(string); ok {
				effFamilyID = v
			}
		}
		if hasDate {
			dateStr, ok := newDateRaw.(string)
			dateStr = strings.TrimSpace(dateStr)
			if !ok || len(dateStr) != 10 {
				shared.WriteJSONError(w, "format active_date harus YYYY-MM-DD", http.StatusBadRequest)
				return
			}
			if _, err := time.Parse("2006-01-02", dateStr); err != nil {
				shared.WriteJSONError(w, "format active_date harus YYYY-MM-DD", http.StatusBadRequest)
				return
			}
			patch["active_date"] = dateStr
			effActiveDate = dateStr
		}
		if v, ok := patch["step_order"].(float64); ok {
			effStep = v
		} else if v, ok := patch["step_order"].(int); ok {
			effStep = float64(v)
		}
		if v, ok := patch["is_active"].(bool); ok {
			effIsActive = v
		}
		// Auto-assign next free step_order when moving to a different date without specifying step_order
		if hasDate && !hasStep && effIsActive && effActiveDate != "" && effActiveDate != origActiveDate && strings.TrimSpace(effFamilyID) != "" {
			maxParams := fmt.Sprintf("family_id=eq.%s&active_date=eq.%s&is_active=eq.true&select=step_order&order=step_order.desc&limit=1", effFamilyID, effActiveDate)
			nextStep := 1
			if maxRaw, err := a.client.Get(ctx, "odyssey_tasks", maxParams); err == nil && len(maxRaw) > 2 && strings.TrimSpace(string(maxRaw)) != "[]" {
				var maxRows []map[string]any
				_ = json.Unmarshal(maxRaw, &maxRows)
				if len(maxRows) > 0 {
					if m, ok := maxRows[0]["step_order"].(float64); ok {
						nextStep = int(m) + 1
					}
				}
			}
			patch["step_order"] = nextStep
			effStep = float64(nextStep)
		}
		if effIsActive && effStep > 0 && strings.TrimSpace(effActiveDate) != "" && strings.TrimSpace(effFamilyID) != "" {
			dupParams := fmt.Sprintf("family_id=eq.%s&active_date=eq.%s&step_order=eq.%d&is_active=eq.true&select=id", effFamilyID, effActiveDate, int(effStep))
			if dupRaw, err := a.client.Get(ctx, "odyssey_tasks", dupParams); err == nil && len(dupRaw) > 2 && strings.TrimSpace(string(dupRaw)) != "[]" {
				var dups []map[string]any
				_ = json.Unmarshal(dupRaw, &dups)
				for _, d := range dups {
					if idVal, ok := d["id"].(float64); ok && int64(idVal) != taskID {
						shared.WriteJSONError(w, "step_order sudah digunakan untuk tanggal tersebut", http.StatusBadRequest)
						return
					}
					if idVal, ok := d["id"].(int64); ok && idVal != taskID {
						shared.WriteJSONError(w, "step_order sudah digunakan untuk tanggal tersebut", http.StatusBadRequest)
						return
					}
				}
				if len(dups) > 0 {
					// fallback if id type mismatch
					shared.WriteJSONError(w, "step_order sudah digunakan untuk tanggal tersebut", http.StatusBadRequest)
					return
				}
			}
		}
	}

	raw, err := a.client.Mutate(ctx, http.MethodPatch, "odyssey_tasks", patch, fmt.Sprintf("id=eq.%d", taskID))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") || strings.Contains(err.Error(), "uq_tasks_family_date_step_active") || strings.Contains(err.Error(), "23505") {
			shared.WriteJSONError(w, "step_order sudah digunakan untuk tanggal tersebut", http.StatusBadRequest)
			return
		}
		shared.WriteJSONError(w, "gagal update tugas: "+err.Error(), http.StatusInternalServerError)
		return
	}
	// Supabase PATCH returns empty body without Prefer: return=representation
	if len(raw) == 0 || string(raw) == "[]" || string(raw) == "null" {
		shared.WriteJSON(w, http.StatusOK, map[string]any{"status": "updated", "id": taskID})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(raw)
}

func (a *API) HandleDeleteTask(w http.ResponseWriter, r *http.Request, taskID int64) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()

	// Verify family ownership
	tRaw, err := a.client.Get(ctx, "odyssey_tasks", fmt.Sprintf("id=eq.%d", taskID))
	if err != nil || len(tRaw) == 0 {
		shared.WriteJSONError(w, "task not found", http.StatusNotFound)
		return
	}
	type taskFamilyCheck struct {
		FamilyID string `json:"family_id"`
	}
	var checks []taskFamilyCheck
	_ = json.Unmarshal(tRaw, &checks)
	if len(checks) > 0 && claims.FamilyID != "" && checks[0].FamilyID != "" && checks[0].FamilyID != claims.FamilyID {
		shared.WriteJSONError(w, "akses ditolak: tugas bukan milik keluarga Anda", http.StatusForbidden)
		return
	}

	_, err = a.client.Mutate(ctx, http.MethodDelete, "odyssey_tasks", nil, fmt.Sprintf("id=eq.%d", taskID))
	if err != nil {
		shared.WriteJSONError(w, "gagal menghapus tugas: "+err.Error(), http.StatusInternalServerError)
		return
	}
	shared.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

var idempotencyKeyRegex = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

func (a *API) HandleDuplicateTask(w http.ResponseWriter, r *http.Request, taskID int64) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()

	// Check optional JSON body for batch multi-date duplication
	bodyBytes, _ := io.ReadAll(r.Body)
	if len(strings.TrimSpace(string(bodyBytes))) > 0 {
		var batchReq struct {
			TargetDates       []string `json:"target_dates"`
			IdempotencyKey    string   `json:"idempotency_key"`
			KeepTitle         *bool    `json:"keep_title"`
			SkipNonEmptyDates *bool    `json:"skip_non_empty_dates"`
		}
		if err := json.Unmarshal(bodyBytes, &batchReq); err != nil {
			shared.WriteJSONError(w, "invalid json payload: "+err.Error(), http.StatusBadRequest)
			return
		}
		if batchReq.TargetDates != nil {
			if len(batchReq.TargetDates) == 0 {
				shared.WriteJSONError(w, "target_dates tidak boleh kosong", http.StatusBadRequest)
				return
			}
			idemKey := strings.TrimSpace(batchReq.IdempotencyKey)
			if !idempotencyKeyRegex.MatchString(idemKey) {
				shared.WriteJSONError(w, "idempotency_key wajib diisi (1-128 karakter [A-Za-z0-9._:-])", http.StatusBadRequest)
				return
			}
			dateSet := make(map[string]bool, len(batchReq.TargetDates))
			for _, rawD := range batchReq.TargetDates {
				d := strings.TrimSpace(rawD)
				if _, err := time.Parse("2006-01-02", d); err != nil {
					shared.WriteJSONError(w, fmt.Sprintf("format tanggal target tidak valid (%s), harus YYYY-MM-DD", rawD), http.StatusBadRequest)
					return
				}
				dateSet[d] = true
			}
			if len(dateSet) > 31 {
				shared.WriteJSONError(w, "maksimal 31 tanggal unik per batch duplikasi", http.StatusBadRequest)
				return
			}
			uniqueDates := make([]string, 0, len(dateSet))
			for d := range dateSet {
				uniqueDates = append(uniqueDates, d)
			}
			sort.Strings(uniqueDates)

			keepTitle := true
			if batchReq.KeepTitle != nil {
				keepTitle = *batchReq.KeepTitle
			}
			skipNonEmpty := true
			if batchReq.SkipNonEmptyDates != nil {
				skipNonEmpty = *batchReq.SkipNonEmptyDates
			}

			rpcRes, err := a.client.RPC(ctx, "odyssey_admin_duplicate_task_to_dates", map[string]any{
				"p_task_id":              taskID,
				"p_admin_uid":            claims.UID,
				"p_target_dates":         uniqueDates,
				"p_keep_title":           keepTitle,
				"p_skip_non_empty_dates": skipNonEmpty,
				"p_idempotency_key":      idemKey,
			})
			if err != nil {
				errStr := err.Error()
				code := http.StatusInternalServerError
				switch {
				case strings.Contains(errStr, "P0030"):
					code = http.StatusConflict
				case strings.Contains(errStr, "P0003"):
					code = http.StatusForbidden
				case strings.Contains(errStr, "P0002"):
					code = http.StatusNotFound
				case strings.Contains(errStr, "P0005"):
					code = http.StatusBadRequest
				}
				shared.WriteJSONError(w, "gagal duplikasi batch tugas: "+errStr, code)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			if len(rpcRes) > 0 {
				w.Write(rpcRes)
			} else {
				w.Write([]byte(`{"success":true}`))
			}
			return
		}
	}

	tRaw, err := a.client.Get(ctx, "odyssey_tasks", fmt.Sprintf("id=eq.%d", taskID))
	if err != nil || len(tRaw) == 0 {
		shared.WriteJSONError(w, "task not found", http.StatusNotFound)
		return
	}
	var list []map[string]any
	_ = json.Unmarshal(tRaw, &list)
	if len(list) == 0 {
		shared.WriteJSONError(w, "task not found", http.StatusNotFound)
		return
	}
	orig := list[0]

	if claims.FamilyID != "" {
		if famID, ok := orig["family_id"].(string); ok && famID != "" && famID != claims.FamilyID {
			shared.WriteJSONError(w, "akses ditolak: tugas bukan milik keluarga Anda", http.StatusForbidden)
			return
		}
	}

	newTitle := fmt.Sprintf("%v (Salinan)", orig["title"])
	// Assign next available step_order for same family/date to avoid duplicate
	nextStep := 1
	if origIsActive, _ := orig["is_active"].(bool); origIsActive {
		famIDStr, _ := orig["family_id"].(string)
		if famIDStr == "" {
			famIDStr = claims.FamilyID
		}
		actDateStr, _ := orig["active_date"].(string)
		if actDateStr != "" && famIDStr != "" {
			maxParams := fmt.Sprintf("family_id=eq.%s&active_date=eq.%s&is_active=eq.true&select=step_order&order=step_order.desc&limit=1", famIDStr, actDateStr)
			if maxRaw, err := a.client.Get(ctx, "odyssey_tasks", maxParams); err == nil && len(maxRaw) > 2 {
				var maxRows []map[string]any
				_ = json.Unmarshal(maxRaw, &maxRows)
				if len(maxRows) > 0 {
					if v, ok := maxRows[0]["step_order"].(float64); ok {
						nextStep = int(v) + 1
					} else if v, ok := maxRows[0]["step_order"].(int); ok {
						nextStep = v + 1
					}
				}
			}
			if nextStep < 1 {
				nextStep = 1
			}
		} else if v, ok := orig["step_order"].(float64); ok {
			nextStep = int(v) + 1
		}
	} else if v, ok := orig["step_order"].(float64); ok {
		nextStep = int(v)
	}
	payload := map[string]any{
		"title":           newTitle,
		"description":     orig["description"],
		"task_type":       orig["task_type"],
		"evaluation_type": orig["evaluation_type"],
		"step_order":      nextStep,
		"reward_coins":    orig["reward_coins"],
		"reward_xp":       orig["reward_xp"],
		"config":          orig["config"],
		"is_active":       orig["is_active"],
		"created_by":      claims.UID,
		"family_id":       claims.FamilyID,
	}
	if actDate, ok := orig["active_date"].(string); ok && actDate != "" {
		payload["active_date"] = actDate
	}
	if scope, ok := orig["target_scope"].(string); ok && scope != "" {
		payload["target_scope"] = scope
	}
	if targetUID, ok := orig["target_user_uid"].(string); ok && targetUID != "" {
		payload["target_user_uid"] = targetUID
	}

	raw, err := a.client.MutateAtomic(ctx, http.MethodPost, "odyssey_tasks", payload, "", "return=representation")
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") || strings.Contains(err.Error(), "uq_tasks_family_date_step_active") || strings.Contains(err.Error(), "23505") {
			// Race: try next step
			payload["step_order"] = nextStep + 1
			if retryRaw, retryErr := a.client.MutateAtomic(ctx, http.MethodPost, "odyssey_tasks", payload, "", "return=representation"); retryErr == nil {
				raw = retryRaw
				err = nil
			} else {
				shared.WriteJSONError(w, "step_order sudah digunakan untuk tanggal tersebut", http.StatusBadRequest)
				return
			}
		}
		if err != nil {
			shared.WriteJSONError(w, "gagal duplikasi tugas: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	w.Write(raw)
}

func (a *API) HandleReorderTasks(w http.ResponseWriter, r *http.Request) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()

	var req struct {
		TaskIDs []json.RawMessage `json:"taskIds"`
		// also support snake_case
		TaskIDsSnake []json.RawMessage `json:"task_ids"`
		IDs          []json.RawMessage `json:"ids"`
	}
	if err := shared.ReadJSON(r, &req); err != nil {
		shared.WriteJSONError(w, "invalid json: "+err.Error(), http.StatusBadRequest)
		return
	}
	rawIDs := req.TaskIDs
	if len(rawIDs) == 0 {
		rawIDs = req.TaskIDsSnake
	}
	if len(rawIDs) == 0 {
		rawIDs = req.IDs
	}
	// also handle direct []int64 case via unmarshal to []json.RawMessage already
	if len(rawIDs) == 0 {
		shared.WriteJSONError(w, "taskIds tidak boleh kosong", http.StatusBadRequest)
		return
	}
	// Parse IDs to int64, support string or number
	ids := make([]int64, 0, len(rawIDs))
	seen := make(map[int64]bool)
	for _, rm := range rawIDs {
		var asInt int64
		var asStr string
		// try int
		if err := json.Unmarshal(rm, &asInt); err == nil && asInt != 0 {
			// check if raw was number (not string)
			trim := strings.TrimSpace(string(rm))
			if len(trim) > 0 && trim[0] != '"' {
				ids = append(ids, asInt)
				if seen[asInt] {
					shared.WriteJSONError(w, "taskIds tidak boleh duplikat", http.StatusBadRequest)
					return
				}
				seen[asInt] = true
				continue
			}
		}
		// try string
		if err := json.Unmarshal(rm, &asStr); err == nil {
			s := strings.TrimSpace(asStr)
			if s == "" {
				shared.WriteJSONError(w, "taskIds mengandung id kosong", http.StatusBadRequest)
				return
			}
			if v, err := strconv.ParseInt(s, 10, 64); err == nil {
				ids = append(ids, v)
				if seen[v] {
					shared.WriteJSONError(w, "taskIds tidak boleh duplikat", http.StatusBadRequest)
					return
				}
				seen[v] = true
				continue
			}
			shared.WriteJSONError(w, "taskIds harus array ID numerik", http.StatusBadRequest)
			return
		}
		// try float
		var asFloat float64
		if err := json.Unmarshal(rm, &asFloat); err == nil {
			v := int64(asFloat)
			ids = append(ids, v)
			if seen[v] {
				shared.WriteJSONError(w, "taskIds tidak boleh duplikat", http.StatusBadRequest)
				return
			}
			seen[v] = true
			continue
		}
		shared.WriteJSONError(w, "taskIds harus array ID numerik", http.StatusBadRequest)
		return
	}
	if len(ids) == 0 {
		shared.WriteJSONError(w, "taskIds tidak boleh kosong", http.StatusBadRequest)
		return
	}
	// Fetch tasks for these IDs
	idStrs := make([]string, len(ids))
	for i, id := range ids {
		idStrs[i] = strconv.FormatInt(id, 10)
	}
	params := fmt.Sprintf("id=in.(%s)&select=id,family_id,active_date,step_order,is_active", strings.Join(idStrs, ","))
	raw, err := a.client.Get(ctx, "odyssey_tasks", params)
	if err != nil {
		shared.WriteJSONError(w, "gagal memuat tugas: "+err.Error(), http.StatusInternalServerError)
		return
	}
	var tasks []map[string]any
	_ = json.Unmarshal(raw, &tasks)
	if len(tasks) != len(ids) {
		shared.WriteJSONError(w, "salah satu taskId tidak ditemukan atau bukan milik keluarga Anda", http.StatusBadRequest)
		return
	}
	// Validate family and active_date consistency.
	// Membership of the reorder set is (family_id, active_date) ONLY:
	// is_active must NOT gate reordering because an inactive task still
	// occupies a scheduled slot in the Admin task list universe.
	var refFamily, refDate string
	for i, t := range tasks {
		fam, _ := t["family_id"].(string)
		date, _ := t["active_date"].(string)
		if fam != claims.FamilyID && claims.FamilyID != "" {
			// allow if task family matches claims, but if task has no family, use claims
			if fam != "" && fam != claims.FamilyID {
				shared.WriteJSONError(w, "taskIds mengandung tugas dari keluarga lain", http.StatusBadRequest)
				return
			}
		}
		if i == 0 {
			refFamily = fam
			refDate = date
		} else {
			if fam != refFamily || date != refDate {
				shared.WriteJSONError(w, "taskIds harus dari family_id dan active_date yang sama", http.StatusBadRequest)
				return
			}
		}
	}
	// Validate submitted set matches ALL tasks for that family/date
	// (active + inactive — the same universe as GET /api/admin/tasks?date=).
	// Fetch all task IDs for that family/date
	allParams := fmt.Sprintf("family_id=eq.%s&active_date=eq.%s&select=id", refFamily, refDate)
	if refFamily == "" {
		allParams = fmt.Sprintf("active_date=eq.%s&select=id", refDate)
	}
	allRaw, err := a.client.Get(ctx, "odyssey_tasks", allParams)
	if err != nil {
		shared.WriteJSONError(w, "gagal validasi tugas: "+err.Error(), http.StatusInternalServerError)
		return
	}
	var allTasks []map[string]any
	_ = json.Unmarshal(allRaw, &allTasks)
	if len(allTasks) != len(ids) {
		shared.WriteJSONError(w, "taskIds harus mencakup semua tugas pada tanggal tersebut", http.StatusBadRequest)
		return
	}
	allSet := make(map[int64]bool)
	for _, t := range allTasks {
		if v, ok := t["id"].(float64); ok {
			allSet[int64(v)] = true
		} else if v, ok := t["id"].(int64); ok {
			allSet[v] = true
		}
	}
	for _, id := range ids {
		if !allSet[id] {
			shared.WriteJSONError(w, "taskIds tidak sesuai dengan tugas pada tanggal tersebut", http.StatusBadRequest)
			return
		}
	}
	// Two-phase update to avoid unique violation: first to temp 1000000+newStep, then to final 1..N.
	// Only step_order is mutated here — id, is_active, family_id, active_date
	// and all other fields are never touched.
	// Phase 1: temp
	for i, id := range ids {
		tmpStep := 1000000 + i + 1
		payload := map[string]any{"step_order": tmpStep}
		if _, err := a.client.Mutate(ctx, http.MethodPatch, "odyssey_tasks", payload, fmt.Sprintf("id=eq.%d", id)); err != nil {
			shared.WriteJSONError(w, "gagal reorder (phase1): "+err.Error(), http.StatusInternalServerError)
			return
		}
	}
	// Phase 2: final 1..N in submitted order
	for i, id := range ids {
		finalStep := i + 1
		payload := map[string]any{"step_order": finalStep}
		if _, err := a.client.Mutate(ctx, http.MethodPatch, "odyssey_tasks", payload, fmt.Sprintf("id=eq.%d", id)); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "duplicate") || strings.Contains(err.Error(), "uq_tasks_family_date_step_active") || strings.Contains(err.Error(), "23505") {
				shared.WriteJSONError(w, "konflik reorder, coba lagi", http.StatusConflict)
				return
			}
			shared.WriteJSONError(w, "gagal reorder: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}
	// Return ordered tasks
	finalParams := fmt.Sprintf("family_id=eq.%s&active_date=eq.%s&order=step_order.asc,id.asc", refFamily, refDate)
	if refFamily == "" {
		finalParams = fmt.Sprintf("active_date=eq.%s&order=step_order.asc,id.asc", refDate)
	}
	finalRaw, err := a.client.Get(ctx, "odyssey_tasks", finalParams)
	if err != nil {
		shared.WriteJSON(w, http.StatusOK, map[string]any{"status": "reordered"})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(finalRaw)
}

func (a *API) HandleListPendingSubmissions(w http.ResponseWriter, r *http.Request) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()

	page, limit, offset := shared.ParsePagination(r, 50, 100)

	familyID := claims.FamilyID
	if familyID == "" {
		familyID = "family_default"
	}

	// 1. Fetch profiles strictly scoped to admin's family.
	// NOTE: this query is intentionally NOT paginated: odyssey_task_submissions
	// carries no family_id, so the full family UID set is required to scope the
	// submissions query. It is bounded by family size (typically < 20 members),
	// selects only 2 columns, and uses idx_user_profiles_family_created.
	// The submissions + task-enrichment queries below remain limit/offset
	// bounded to the current page.
	profParams := fmt.Sprintf("family_id=eq.%s&select=uid,explorer_name", familyID)
	profRaw, _ := a.client.Get(ctx, "odyssey_user_profiles", profParams)
	type ProfRow struct {
		UID          string `json:"uid"`
		ExplorerName string `json:"explorer_name"`
	}
	var profs []ProfRow
	_ = json.Unmarshal(profRaw, &profs)

	if len(profs) == 0 {
		shared.WriteJSON(w, http.StatusOK, shared.PaginatedResponse[PendingSubmissionView]{
			Items: []PendingSubmissionView{},
			Pagination: shared.PaginationMeta{
				Page:    page,
				Limit:   limit,
				Total:   0,
				HasNext: false,
			},
		})
		return
	}

	profMap := make(map[string]string, len(profs))
	uids := make([]string, len(profs))
	for i, p := range profs {
		profMap[p.UID] = p.ExplorerName
		uids[i] = p.UID
	}

	// 2. Determine status filter
	statusParam := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("status")))
	statusClause := ""
	if statusParam == "PENDING" || statusParam == "APPROVED" || statusParam == "REJECTED" {
		statusClause = fmt.Sprintf("&status=eq.%s", statusParam)
	} else if statusParam == "" && strings.HasSuffix(r.URL.Path, "/pending") {
		statusClause = "&status=eq.PENDING"
	}

	// 3. Fetch submissions strictly scoped to family member UIDs with deterministic pagination
	// Ordering is deterministic: created_at DESC, id DESC.
	subParams := fmt.Sprintf("user_uid=in.(%s)%s&order=created_at.desc,id.desc&limit=%d&offset=%d", strings.Join(uids, ","), statusClause, limit, offset)

	subRaw, err := a.client.Get(ctx, "odyssey_task_submissions", subParams)
	if err != nil {
		shared.WriteJSONError(w, "gagal mengambil submission: "+err.Error(), http.StatusInternalServerError)
		return
	}

	type SubRow struct {
		ID             int64          `json:"id"`
		TaskID         int64          `json:"task_id"`
		UserUID        string         `json:"user_uid"`
		SubmissionType string         `json:"submission_type"`
		Status         string         `json:"status"`
		Payload        map[string]any `json:"payload"`
		CreatedAt      string         `json:"created_at"`
		CoinsEarned    int            `json:"coins_earned"`
		XPEarned       int            `json:"xp_earned"`
		ReservedCoins  int            `json:"reserved_coins"`
		AdminNotes     *string        `json:"admin_notes"`
		ReviewedAt     *string        `json:"reviewed_at"`
	}
	var subs []SubRow
	_ = json.Unmarshal(subRaw, &subs)

	// Exact total with the SAME filters as the list query (status filter
	// applied BEFORE pagination). Falls back to estimation when the client
	// cannot provide a PostgREST count.
	exactTotal := exactSubmissionTotal(ctx, a.client, uids, statusClause)

	if len(subs) == 0 {
		total := 0
		if exactTotal >= 0 {
			total = int(exactTotal)
		}
		shared.WriteJSON(w, http.StatusOK, shared.PaginatedResponse[PendingSubmissionView]{
			Items: []PendingSubmissionView{},
			Pagination: shared.PaginationMeta{
				Page:    page,
				Limit:   limit,
				Total:   total,
				HasNext: false,
			},
		})
		return
	}

	// 4. Fetch Tasks ONLY for task IDs in the current paginated page (targeted id=in.(...))
	taskIDSet := make(map[int64]bool)
	var taskIDStrs []string
	for _, s := range subs {
		if !taskIDSet[s.TaskID] {
			taskIDSet[s.TaskID] = true
			taskIDStrs = append(taskIDStrs, strconv.FormatInt(s.TaskID, 10))
		}
	}

	type TaskRow struct {
		ID          int64  `json:"id"`
		Title       string `json:"title"`
		TaskType    string `json:"task_type"`
		RewardCoins int    `json:"reward_coins"`
		RewardXP    int    `json:"reward_xp"`
		IsActive    bool   `json:"is_active"`
		ActiveDate  string `json:"active_date"`
	}
	taskMap := make(map[int64]TaskRow)
	if len(taskIDStrs) > 0 {
		taskParams := fmt.Sprintf("id=in.(%s)&select=id,title,task_type,reward_coins,reward_xp,is_active,active_date", strings.Join(taskIDStrs, ","))
		taskRaw, _ := a.client.Get(ctx, "odyssey_tasks", taskParams)
		var tasksList []TaskRow
		_ = json.Unmarshal(taskRaw, &tasksList)
		for _, t := range tasksList {
			taskMap[t.ID] = t
		}
	}

	// 5. Build enriched response
	items := make([]PendingSubmissionView, len(subs))
	for i, s := range subs {
		t, found := taskMap[s.TaskID]
		isActive := found && t.IsActive
		name := profMap[s.UserUID]
		if name == "" {
			name = s.UserUID
		}
		rewardCoins := t.RewardCoins
		if s.CoinsEarned > 0 {
			rewardCoins = s.CoinsEarned
		}
		rewardXP := t.RewardXP
		if s.XPEarned > 0 {
			rewardXP = s.XPEarned
		}

		items[i] = PendingSubmissionView{
			ID:             s.ID,
			TaskID:         s.TaskID,
			TaskTitle:      t.Title,
			TaskType:       t.TaskType,
			UserUID:        s.UserUID,
			UserName:       name,
			SubmissionType: s.SubmissionType,
			Status:         s.Status,
			Payload:        s.Payload,
			CreatedAt:      s.CreatedAt,
			RewardCoins:    rewardCoins,
			RewardXP:       rewardXP,
			ReservedCoins:  s.ReservedCoins,
			CoinsEarned:    s.CoinsEarned,
			XPEarned:       s.XPEarned,
			AdminNotes:     s.AdminNotes,
			ReviewedAt:     s.ReviewedAt,
			TaskIsActive:   &isActive,
			TaskActiveDate: t.ActiveDate,
		}
	}

	hasNext := len(subs) == limit
	total := offset + len(items)
	if hasNext {
		total += 1
	}
	if exactTotal >= 0 {
		total = int(exactTotal)
		hasNext = int64(offset+len(items)) < exactTotal
	}

	shared.WriteJSON(w, http.StatusOK, shared.PaginatedResponse[PendingSubmissionView]{
		Items: items,
		Pagination: shared.PaginationMeta{
			Page:    page,
			Limit:   limit,
			Total:   total,
			HasNext: hasNext,
		},
	})
}

func (a *API) HandleVerifySubmission(w http.ResponseWriter, r *http.Request, subID int64) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()

	var req struct {
		Status       string `json:"status"` // "APPROVED" or "REJECTED"
		Notes        string `json:"notes"`
		PenaltyCoins int    `json:"penalty_coins,omitempty"`
	}
	if err := shared.ReadJSON(r, &req); err != nil {
		shared.WriteJSONError(w, "invalid json payload", http.StatusBadRequest)
		return
	}

	if req.Status != "APPROVED" && req.Status != "REJECTED" {
		shared.WriteJSONError(w, "status must be APPROVED or REJECTED", http.StatusBadRequest)
		return
	}
	if req.PenaltyCoins < 0 {
		shared.WriteJSONError(w, "penalty_coins must be non-negative", http.StatusBadRequest)
		return
	}
	if req.Status == "APPROVED" && req.PenaltyCoins > 0 {
		shared.WriteJSONError(w, "penalty_coins cannot be applied to approved submissions", http.StatusBadRequest)
		return
	}

	rpcRes, err := a.client.RPC(ctx, "odyssey_verify_submission", map[string]any{
		"p_submission_id": subID,
		"p_admin_uid":     claims.UID,
		"p_status":        req.Status,
		"p_admin_notes":   req.Notes,
		"p_penalty_coins": req.PenaltyCoins,
	})
	if err != nil {
		shared.WriteJSONError(w, "gagal verifikasi submission: "+err.Error(), http.StatusBadRequest)
		return
	}

	a.notifySubmissionVerified(ctx, subID, req.Status, req.Notes)

	w.Header().Set("Content-Type", "application/json")
	w.Write(rpcRes)
}

func (a *API) notifySubmissionVerified(ctx context.Context, subID int64, status string, notes string) {
	if a.pushNotifier == nil {
		return
	}
	subRaw, err := a.client.Get(ctx, "odyssey_task_submissions", fmt.Sprintf("id=eq.%d&select=user_uid,task_id", subID))
	if err != nil || len(subRaw) <= 2 {
		return
	}
	var subs []struct {
		UserUID string `json:"user_uid"`
		TaskID  int64  `json:"task_id"`
	}
	if err := json.Unmarshal(subRaw, &subs); err != nil || len(subs) == 0 {
		return
	}
	uid := strings.TrimSpace(subs[0].UserUID)
	taskID := subs[0].TaskID
	if uid == "" || taskID <= 0 {
		return
	}

	taskTitle := "Tugas"
	coins := 0
	if tRaw, err := a.client.Get(ctx, "odyssey_tasks", fmt.Sprintf("id=eq.%d&select=title,reward_coins", taskID)); err == nil && len(tRaw) > 2 {
		var tasks []struct {
			Title       string `json:"title"`
			RewardCoins int    `json:"reward_coins"`
		}
		if err := json.Unmarshal(tRaw, &tasks); err == nil && len(tasks) > 0 {
			if strings.TrimSpace(tasks[0].Title) != "" {
				taskTitle = strings.TrimSpace(tasks[0].Title)
			}
			coins = tasks[0].RewardCoins
		}
	}

	var notifTitle, notifBody string
	switch status {
	case "APPROVED":
		notifTitle = "Tugas Disetujui! 🎉"
		if coins > 0 {
			notifBody = fmt.Sprintf("%s disetujui (+%d Koin).", taskTitle, coins)
		} else {
			notifBody = fmt.Sprintf("%s telah disetujui admin.", taskTitle)
		}
	case "REJECTED":
		notifTitle = "Perlu Revisi 🔄"
		trimmedNotes := strings.TrimSpace(notes)
		if trimmedNotes != "" {
			runes := []rune(trimmedNotes)
			if len(runes) > 140 {
				trimmedNotes = string(runes[:140]) + "…"
			}
			notifBody = fmt.Sprintf("%s: %s", taskTitle, trimmedNotes)
		} else {
			notifBody = fmt.Sprintf("%s perlu diperbaiki. Cek catatan revisi dari admin.", taskTitle)
		}
	default:
		return
	}

	if err := a.pushNotifier.SendToUser(ctx, uid, push.Notification{Title: notifTitle, Body: notifBody, URL: "/#/"}); err != nil {
		log.Printf("push: submission notification not sent for uid %q (sub=%d): %v", uid, subID, err)
	}
}

func (a *API) HandleEditSubmission(w http.ResponseWriter, r *http.Request, subID int64) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()

	var req struct {
		Payload map[string]any `json:"payload"`
		Notes   *string        `json:"notes,omitempty"`
	}
	if err := shared.ReadJSON(r, &req); err != nil {
		shared.WriteJSONError(w, "invalid json payload", http.StatusBadRequest)
		return
	}

	if req.Payload == nil {
		shared.WriteJSONError(w, "payload is required", http.StatusBadRequest)
		return
	}

	// Sanitize / validate known payload fields
	if textVal, ok := req.Payload["text"].(string); ok {
		if len(textVal) > 10000 {
			shared.WriteJSONError(w, "text payload exceeds maximum character limit (10000)", http.StatusBadRequest)
			return
		}
	}
	if scoreVal, ok := req.Payload["score"].(float64); ok {
		if scoreVal < 0 || scoreVal > 1000000 {
			shared.WriteJSONError(w, "score must be between 0 and 1,000,000", http.StatusBadRequest)
			return
		}
	}

	var notesParam any
	if req.Notes != nil {
		notesParam = *req.Notes
	}

	rpcRes, err := a.client.RPC(ctx, "odyssey_admin_edit_submission", map[string]any{
		"p_submission_id": subID,
		"p_admin_uid":     claims.UID,
		"p_payload":       req.Payload,
		"p_admin_notes":   notesParam,
	})
	if err != nil {
		shared.WriteJSONError(w, "gagal mengedit submission: "+err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Write(rpcRes)
}

func (a *API) Handler(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")

	// Submissions queue & verify & edit
	if r.Method == http.MethodGet && (path == "/api/admin/submissions/pending" || path == "/api/admin/submissions") {
		a.HandleListPendingSubmissions(w, r)
		return
	}
	if r.Method == http.MethodPost && strings.HasPrefix(path, "/api/admin/submissions/") && strings.HasSuffix(path, "/verify") {
		parts := strings.Split(path, "/")
		if len(parts) >= 5 {
			subID, err := strconv.ParseInt(parts[4], 10, 64)
			if err == nil {
				a.HandleVerifySubmission(w, r, subID)
				return
			}
		}
	}
	if r.Method == http.MethodPatch && strings.HasPrefix(path, "/api/admin/submissions/") {
		parts := strings.Split(path, "/")
		if len(parts) == 5 {
			subID, err := strconv.ParseInt(parts[4], 10, 64)
			if err == nil {
				a.HandleEditSubmission(w, r, subID)
				return
			}
		}
	}

	// Redemption config management
	if path == "/api/admin/config" {
		if r.Method == http.MethodGet {
			a.HandleGetAdminConfig(w, r)
			return
		}
		if r.Method == http.MethodPost || r.Method == http.MethodPatch || r.Method == http.MethodPut {
			a.HandleUpdateAdminConfig(w, r)
			return
		}
	}

	// Cosmetics management
	if path == "/api/admin/cosmetics" {
		if r.Method == http.MethodGet {
			a.HandleListCosmetics(w, r)
			return
		}
		if r.Method == http.MethodPost {
			a.HandleCreateCosmetic(w, r)
			return
		}
	}

	if strings.HasPrefix(path, "/api/admin/cosmetics/") {
		cosmeticID := strings.TrimPrefix(path, "/api/admin/cosmetics/")
		if cosmeticID != "" && (r.Method == http.MethodPatch || r.Method == http.MethodPut) {
			a.HandleUpdateCosmetic(w, r, cosmeticID)
			return
		}
	}

	// Task management
	if path == "/api/admin/tasks" {
		if r.Method == http.MethodGet {
			a.HandleListTasks(w, r)
			return
		}
		if r.Method == http.MethodPost {
			a.HandleCreateTask(w, r)
			return
		}
	}

	if path == "/api/admin/tasks/reorder" {
		if r.Method == http.MethodPatch || r.Method == http.MethodPut || r.Method == http.MethodPost {
			a.HandleReorderTasks(w, r)
			return
		}
	}

	if strings.HasPrefix(path, "/api/admin/tasks/") {
		if strings.HasSuffix(path, "/notify") && r.Method == http.MethodPost {
			subPath := strings.TrimPrefix(path, "/api/admin/tasks/")
			taskIDStr := strings.TrimSuffix(subPath, "/notify")
			if taskID, err := strconv.ParseInt(taskIDStr, 10, 64); err == nil {
				a.HandleNotifyTask(w, r, taskID)
				return
			}
		}
		if strings.HasSuffix(path, "/duplicate") && r.Method == http.MethodPost {
			subPath := strings.TrimPrefix(path, "/api/admin/tasks/")
			taskIDStr := strings.TrimSuffix(subPath, "/duplicate")
			if taskID, err := strconv.ParseInt(taskIDStr, 10, 64); err == nil {
				a.HandleDuplicateTask(w, r, taskID)
				return
			}
		}
		taskIDStr := strings.TrimPrefix(path, "/api/admin/tasks/")
		taskID, err := strconv.ParseInt(taskIDStr, 10, 64)
		if err == nil {
			if r.Method == http.MethodPatch {
				a.HandleUpdateTask(w, r, taskID)
				return
			}
			if r.Method == http.MethodDelete {
				a.HandleDeleteTask(w, r, taskID)
				return
			}
		}
	}

	http.NotFound(w, r)
}

func (a *API) HandleGetAdminConfig(w http.ResponseWriter, r *http.Request) {
	_, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	startDay := shared.DefaultRedemptionStartDay
	endDay := shared.DefaultRedemptionEndDay
	payoutDay := shared.DefaultPayoutDay
	earningPeriodDays := shared.DefaultEarningPeriodDays
	conversionRate := shared.DefaultCoinConversionRate
	payoutTargetRupiah := shared.DefaultPayoutTargetRupiah
	payoutTargetCoins := shared.DefaultPayoutTargetCoins
	maxPayoutCoins := shared.DefaultMaxPayoutCoins
	timezone := shared.DefaultTimezone
	autoBlockDays := shared.DefaultAutoBlockInactivityDays
	monthlyCoinTarget := shared.DefaultMonthlyCoinTarget
	monthlyEarningCap := -1
	maxMonthlyEarningCapCeiling := 0
	var levelCapBonus map[string]int
	announcementValues := map[string]string{}

	raw, err := a.client.Get(ctx, "odyssey_system_config", "key=in.(redemption_start_day,redemption_end_day,payout_day,earning_period_days,coin_conversion_rate,payout_target_rupiah,payout_target_coins,max_payout_coins,timezone,auto_block_inactivity_days,AUTO_BLOCK_INACTIVITY_DAYS,default_monthly_coin_target,default_monthly_earning_cap,max_monthly_earning_cap_ceiling,level_cap_bonus,announcement_enabled,announcement_title,announcement_body,announcement_audience,announcement_start_at,announcement_end_at,announcement_priority)")
	if err == nil && len(raw) > 0 {
		type ConfigRow struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}
		var rows []ConfigRow
		if err := json.Unmarshal(raw, &rows); err == nil {
			for _, row := range rows {
				switch row.Key {
				case "redemption_start_day":
					if v, err := strconv.Atoi(row.Value); err == nil && v >= 1 && v <= 31 {
						startDay = v
					}
				case "redemption_end_day":
					if v, err := strconv.Atoi(row.Value); err == nil && v >= 1 && v <= 31 {
						endDay = v
					}
				case "payout_day":
					if v, err := strconv.Atoi(row.Value); err == nil && v >= 1 && v <= 31 {
						payoutDay = v
					}
				case "earning_period_days":
					if v, err := strconv.Atoi(row.Value); err == nil && v > 0 {
						earningPeriodDays = v
					}
				case "coin_conversion_rate":
					if v, err := strconv.Atoi(row.Value); err == nil && v > 0 {
						conversionRate = v
					}
				case "payout_target_rupiah":
					if v, err := strconv.Atoi(row.Value); err == nil && v >= 0 {
						payoutTargetRupiah = v
					}
				case "payout_target_coins":
					if v, err := strconv.Atoi(row.Value); err == nil && v > 0 {
						payoutTargetCoins = v
					}
				case "max_payout_coins":
					if v, err := strconv.Atoi(row.Value); err == nil && v > 0 {
						maxPayoutCoins = v
					}
				case "timezone":
					if v := strings.TrimSpace(row.Value); v != "" {
						if _, err := time.LoadLocation(v); err == nil {
							timezone = v
						}
					}
				case "auto_block_inactivity_days", "AUTO_BLOCK_INACTIVITY_DAYS":
					if v, err := strconv.Atoi(strings.TrimSpace(row.Value)); err == nil && v >= 0 && v <= 365 {
						autoBlockDays = v
						if v == 0 {
							autoBlockDays = 0
						}
					}
				case "default_monthly_coin_target":
					if v, err := strconv.Atoi(strings.TrimSpace(row.Value)); err == nil && v >= 0 && v <= 10000 {
						monthlyCoinTarget = v
					}
				case "default_monthly_earning_cap":
					if v, err := strconv.Atoi(strings.TrimSpace(row.Value)); err == nil && v >= 0 {
						monthlyEarningCap = v
					}
				case "max_monthly_earning_cap_ceiling":
					if v, err := strconv.Atoi(strings.TrimSpace(row.Value)); err == nil && v >= 0 {
						maxMonthlyEarningCapCeiling = v
					}
				case "level_cap_bonus":
					var m map[string]int
					if err := json.Unmarshal([]byte(row.Value), &m); err == nil {
						levelCapBonus = m
					}
				default:
					if strings.HasPrefix(row.Key, "announcement_") {
						announcementValues[row.Key] = row.Value
					}
				}
			}
		}
	}
	if timezone == shared.DefaultTimezone {
		if envTZ := shared.LoadConfig().Timezone; envTZ != "" {
			timezone = envTZ
		}
	}
	cfg := shared.ResolveRedemptionConfigFull(shared.ResolveRedemptionConfigParams{
		StartDay:                startDay,
		EndDay:                  endDay,
		PayoutDay:               payoutDay,
		EarningPeriodDays:       earningPeriodDays,
		Timezone:                timezone,
		Now:                     time.Now(),
		ConversionRate:          conversionRate,
		PayoutTargetRupiah:      payoutTargetRupiah,
		PayoutTargetCoins:       payoutTargetCoins,
		MaxPayoutCoins:          maxPayoutCoins,
		AutoBlockInactivityDays: autoBlockDays,
	})
	cfg.DefaultMonthlyCoinTarget = monthlyCoinTarget
	cfg.DefaultMonthlyEarningCap = monthlyEarningCap
	cfg.MaxMonthlyEarningCapCeiling = maxMonthlyEarningCapCeiling
	cfg.LevelCapBonus = levelCapBonus
	cfg.Announcement = shared.ParseAnnouncementConfig(announcementValues, time.Now())
	shared.WriteJSON(w, http.StatusOK, cfg)
}

func (a *API) HandleUpdateAdminConfig(w http.ResponseWriter, r *http.Request) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()

	var req struct {
		StartDay                    *int            `json:"start_day"`
		EndDay                      *int            `json:"end_day"`
		PayoutDay                   *int            `json:"payout_day"`
		EarningPeriodDays           *int            `json:"earning_period_days"`
		ConversionRate              *int            `json:"conversion_rate"`
		PayoutTargetRupiah          *int            `json:"payout_target_rupiah"`
		PayoutTargetCoins           *int            `json:"payout_target_coins"`
		MaxPayoutCoins              *int            `json:"max_payout_coins"`
		Timezone                    *string         `json:"timezone"`
		AutoBlockInactivityDays     *int            `json:"auto_block_inactivity_days"`
		MonthlyCoinTarget           *int            `json:"default_monthly_coin_target"`
		MonthlyEarningCap           *int            `json:"default_monthly_earning_cap"`
		MaxMonthlyEarningCapCeiling *int            `json:"max_monthly_earning_cap_ceiling"`
		LevelCapBonus               *map[string]int `json:"level_cap_bonus"`
		AnnouncementEnabled         *bool           `json:"announcement_enabled"`
		AnnouncementTitle           *string         `json:"announcement_title"`
		AnnouncementBody            *string         `json:"announcement_body"`
		AnnouncementAudience        *string         `json:"announcement_audience"`
		AnnouncementStartAt         *string         `json:"announcement_start_at"`
		AnnouncementEndAt           *string         `json:"announcement_end_at"`
		AnnouncementPriority        *string         `json:"announcement_priority"`
	}
	if err := shared.ReadJSON(r, &req); err != nil {
		shared.WriteJSONError(w, "invalid request payload: "+err.Error(), http.StatusBadRequest)
		return
	}

	// Fetch current config to merge
	currentRaw, _ := a.client.Get(ctx, "odyssey_system_config", "key=in.(redemption_start_day,redemption_end_day,payout_day,earning_period_days,coin_conversion_rate,payout_target_rupiah,max_payout_coins,timezone,default_monthly_earning_cap,max_monthly_earning_cap_ceiling)")
	curMap := map[string]string{}
	if len(currentRaw) > 0 {
		var typed []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}
		if err := json.Unmarshal(currentRaw, &typed); err == nil {
			for _, r := range typed {
				curMap[r.Key] = r.Value
			}
		}
	}

	// Determine effective range for validation
	effectiveStart := shared.DefaultRedemptionStartDay
	effectiveEnd := shared.DefaultRedemptionEndDay
	if v, err := strconv.Atoi(curMap["redemption_start_day"]); err == nil {
		effectiveStart = v
	}
	if v, err := strconv.Atoi(curMap["redemption_end_day"]); err == nil {
		effectiveEnd = v
	}
	if req.StartDay != nil {
		effectiveStart = *req.StartDay
	}
	if req.EndDay != nil {
		effectiveEnd = *req.EndDay
	}
	if effectiveStart > effectiveEnd {
		shared.WriteJSONError(w, "start_day cannot be greater than end_day", http.StatusBadRequest)
		return
	}

	// Validate target coins <= max payout
	effectiveRate := shared.DefaultCoinConversionRate
	if v, err := strconv.Atoi(curMap["coin_conversion_rate"]); err == nil {
		effectiveRate = v
	}
	if req.ConversionRate != nil {
		effectiveRate = *req.ConversionRate
	}

	effectiveTargetRupiah := shared.DefaultPayoutTargetRupiah
	if v, err := strconv.Atoi(curMap["payout_target_rupiah"]); err == nil {
		effectiveTargetRupiah = v
	}
	if req.PayoutTargetRupiah != nil {
		effectiveTargetRupiah = *req.PayoutTargetRupiah
	}

	effectiveMaxPayout := shared.DefaultMaxPayoutCoins
	if v, err := strconv.Atoi(curMap["max_payout_coins"]); err == nil {
		effectiveMaxPayout = v
	}
	if req.MaxPayoutCoins != nil {
		effectiveMaxPayout = *req.MaxPayoutCoins
	}

	if effectiveRate > 0 && effectiveTargetRupiah >= 0 {
		effectiveTargetCoins := effectiveTargetRupiah / effectiveRate
		if effectiveTargetCoins > effectiveMaxPayout {
			shared.WriteJSONError(w, fmt.Sprintf("target payout (%d coins) cannot exceed max payout (%d coins)", effectiveTargetCoins, effectiveMaxPayout), http.StatusBadRequest)
			return
		}
	}

	type cfgUpsert struct {
		key   string
		value string
	}
	var pendingUpserts []cfgUpsert
	queueUpsert := func(key, value string) {
		pendingUpserts = append(pendingUpserts, cfgUpsert{key: key, value: value})
	}

	if req.StartDay != nil {
		if *req.StartDay < 1 || *req.StartDay > 31 {
			shared.WriteJSONError(w, "start_day must be 1-31", http.StatusBadRequest)
			return
		}
		queueUpsert("redemption_start_day", strconv.Itoa(*req.StartDay))
	}
	if req.EndDay != nil {
		if *req.EndDay < 1 || *req.EndDay > 31 {
			shared.WriteJSONError(w, "end_day must be 1-31", http.StatusBadRequest)
			return
		}
		queueUpsert("redemption_end_day", strconv.Itoa(*req.EndDay))
	}
	if req.PayoutDay != nil {
		if *req.PayoutDay < 1 || *req.PayoutDay > 31 {
			shared.WriteJSONError(w, "payout_day must be 1-31", http.StatusBadRequest)
			return
		}
		queueUpsert("payout_day", strconv.Itoa(*req.PayoutDay))
	}
	if req.EarningPeriodDays != nil {
		if *req.EarningPeriodDays < 1 || *req.EarningPeriodDays > 365 {
			shared.WriteJSONError(w, "earning_period_days must be 1-365", http.StatusBadRequest)
			return
		}
		queueUpsert("earning_period_days", strconv.Itoa(*req.EarningPeriodDays))
	}
	if req.ConversionRate != nil {
		if *req.ConversionRate <= 0 {
			shared.WriteJSONError(w, "conversion_rate must be > 0", http.StatusBadRequest)
			return
		}
		queueUpsert("coin_conversion_rate", strconv.Itoa(*req.ConversionRate))
	}
	if req.PayoutTargetRupiah != nil {
		if *req.PayoutTargetRupiah < 0 {
			shared.WriteJSONError(w, "payout_target_rupiah must be >= 0", http.StatusBadRequest)
			return
		}
		queueUpsert("payout_target_rupiah", strconv.Itoa(*req.PayoutTargetRupiah))
	}
	if req.MaxPayoutCoins != nil {
		if *req.MaxPayoutCoins <= 0 {
			shared.WriteJSONError(w, "max_payout_coins must be > 0", http.StatusBadRequest)
			return
		}
		queueUpsert("max_payout_coins", strconv.Itoa(*req.MaxPayoutCoins))
	}
	if req.Timezone != nil {
		if _, err := time.LoadLocation(*req.Timezone); err != nil {
			shared.WriteJSONError(w, "invalid timezone", http.StatusBadRequest)
			return
		}
		queueUpsert("timezone", *req.Timezone)
	}
	if req.AutoBlockInactivityDays != nil {
		if *req.AutoBlockInactivityDays < 0 || *req.AutoBlockInactivityDays > 365 {
			shared.WriteJSONError(w, "auto_block_inactivity_days must be 0..365 (0 = disabled)", http.StatusBadRequest)
			return
		}
		queueUpsert("auto_block_inactivity_days", strconv.Itoa(*req.AutoBlockInactivityDays))
		queueUpsert("AUTO_BLOCK_INACTIVITY_DAYS", strconv.Itoa(*req.AutoBlockInactivityDays))
	}
	if req.MonthlyCoinTarget != nil {
		if *req.MonthlyCoinTarget < 0 || *req.MonthlyCoinTarget > 10000 {
			shared.WriteJSONError(w, "default_monthly_coin_target must be 0..10000", http.StatusBadRequest)
			return
		}
		queueUpsert("default_monthly_coin_target", strconv.Itoa(*req.MonthlyCoinTarget))
	}
	if req.MaxMonthlyEarningCapCeiling != nil {
		if *req.MaxMonthlyEarningCapCeiling < 0 {
			shared.WriteJSONError(w, "max_monthly_earning_cap_ceiling must be >= 0", http.StatusBadRequest)
			return
		}
		queueUpsert("max_monthly_earning_cap_ceiling", strconv.Itoa(*req.MaxMonthlyEarningCapCeiling))
	}
	if req.MonthlyEarningCap != nil {
		if *req.MonthlyEarningCap < 0 {
			shared.WriteJSONError(w, "default_monthly_earning_cap must be >= 0", http.StatusBadRequest)
			return
		}
		effectiveCeiling := -1
		if req.MaxMonthlyEarningCapCeiling != nil {
			effectiveCeiling = *req.MaxMonthlyEarningCapCeiling
		} else if v, err := strconv.Atoi(curMap["max_monthly_earning_cap_ceiling"]); err == nil {
			effectiveCeiling = v
		}
		if effectiveCeiling >= 0 && *req.MonthlyEarningCap > effectiveCeiling {
			shared.WriteJSONError(w, fmt.Sprintf("default_monthly_earning_cap (%d) cannot exceed ceiling (%d)", *req.MonthlyEarningCap, effectiveCeiling), http.StatusBadRequest)
			return
		}
		queueUpsert("default_monthly_earning_cap", strconv.Itoa(*req.MonthlyEarningCap))
	}
	if req.MaxMonthlyEarningCapCeiling != nil && *req.MaxMonthlyEarningCapCeiling >= 0 {
		effectiveCap := -1
		if req.MonthlyEarningCap != nil {
			effectiveCap = *req.MonthlyEarningCap
		} else if v, err := strconv.Atoi(curMap["default_monthly_earning_cap"]); err == nil {
			effectiveCap = v
		}
		if effectiveCap > *req.MaxMonthlyEarningCapCeiling {
			shared.WriteJSONError(w, fmt.Sprintf("ceiling (%d) cannot be lower than default_monthly_earning_cap (%d)", *req.MaxMonthlyEarningCapCeiling, effectiveCap), http.StatusBadRequest)
			return
		}
	}
	if req.LevelCapBonus != nil {
		for k, v := range *req.LevelCapBonus {
			lvl, err := strconv.Atoi(k)
			if err != nil || lvl <= 0 {
				shared.WriteJSONError(w, "level_cap_bonus keys must be positive integers", http.StatusBadRequest)
				return
			}
			if v < 0 {
				shared.WriteJSONError(w, "level_cap_bonus values must be >= 0", http.StatusBadRequest)
				return
			}
		}
		b, err := json.Marshal(*req.LevelCapBonus)
		if err != nil {
			shared.WriteJSONError(w, "invalid level_cap_bonus format", http.StatusBadRequest)
			return
		}
		queueUpsert("level_cap_bonus", string(b))
	}

	// Announcement (existing odyssey_system_config keys; no new table).
	// Merge semantics: validate the effective announcement state (stored +
	// requested) so enabling without content is rejected even on partial
	// updates, while pure content edits while disabled stay allowed.
	if req.AnnouncementEnabled != nil || req.AnnouncementTitle != nil || req.AnnouncementBody != nil ||
		req.AnnouncementAudience != nil || req.AnnouncementStartAt != nil || req.AnnouncementEndAt != nil ||
		req.AnnouncementPriority != nil {
		annRaw, _ := a.client.Get(ctx, "odyssey_system_config", "key=in.(announcement_enabled,announcement_title,announcement_body,announcement_audience,announcement_start_at,announcement_end_at,announcement_priority)")
		stored := map[string]string{}
		if len(annRaw) > 0 {
			var typed []struct {
				Key   string `json:"key"`
				Value string `json:"value"`
			}
			if err := json.Unmarshal(annRaw, &typed); err == nil {
				for _, r := range typed {
					stored[r.Key] = r.Value
				}
			}
		}
		effEnabled := stored["announcement_enabled"] == "true" || stored["announcement_enabled"] == "1"
		if req.AnnouncementEnabled != nil {
			effEnabled = *req.AnnouncementEnabled
		}
		effTitle := stored["announcement_title"]
		if req.AnnouncementTitle != nil {
			effTitle = *req.AnnouncementTitle
		}
		effBody := stored["announcement_body"]
		if req.AnnouncementBody != nil {
			effBody = *req.AnnouncementBody
		}
		effAudience := stored["announcement_audience"]
		if req.AnnouncementAudience != nil {
			effAudience = *req.AnnouncementAudience
		}
		effStart := stored["announcement_start_at"]
		if req.AnnouncementStartAt != nil {
			effStart = *req.AnnouncementStartAt
		}
		effEnd := stored["announcement_end_at"]
		if req.AnnouncementEndAt != nil {
			effEnd = *req.AnnouncementEndAt
		}
		effPriority := stored["announcement_priority"]
		if req.AnnouncementPriority != nil {
			effPriority = *req.AnnouncementPriority
		}
		if err := shared.ValidateAnnouncementInput(&effEnabled, &effTitle, &effBody, &effAudience, &effStart, &effEnd, &effPriority); err != nil {
			shared.WriteJSONError(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.AnnouncementEnabled != nil {
			if *req.AnnouncementEnabled {
				queueUpsert("announcement_enabled", "true")
			} else {
				queueUpsert("announcement_enabled", "false")
			}
		}
		if req.AnnouncementTitle != nil {
			queueUpsert("announcement_title", strings.TrimSpace(*req.AnnouncementTitle))
		}
		if req.AnnouncementBody != nil {
			queueUpsert("announcement_body", strings.TrimSpace(*req.AnnouncementBody))
		}
		if req.AnnouncementAudience != nil {
			queueUpsert("announcement_audience", strings.ToUpper(strings.TrimSpace(*req.AnnouncementAudience)))
		}
		if req.AnnouncementStartAt != nil {
			queueUpsert("announcement_start_at", strings.TrimSpace(*req.AnnouncementStartAt))
		}
		if req.AnnouncementEndAt != nil {
			queueUpsert("announcement_end_at", strings.TrimSpace(*req.AnnouncementEndAt))
		}
		if req.AnnouncementPriority != nil {
			queueUpsert("announcement_priority", strings.ToLower(strings.TrimSpace(*req.AnnouncementPriority)))
		}
	}

	// Helper to upsert key safely (rejects reserved idem: namespace)
	upsert := func(key, value string) error {
		normKey := strings.ToLower(strings.TrimSpace(key))
		if strings.HasPrefix(normKey, "idem:") {
			return fmt.Errorf("forbidden config key prefix idem:")
		}
		payload := map[string]any{"key": key, "value": value}
		_, err := a.client.MutateAtomic(ctx, http.MethodPost, "odyssey_system_config", payload, "", "resolution=merge-duplicates")
		if err != nil {
			_, err = a.client.Mutate(ctx, http.MethodPatch, "odyssey_system_config", map[string]any{"value": value}, "key=eq."+key)
		}
		return err
	}

	// Commit queued writes only after ALL validation checks succeed
	for _, item := range pendingUpserts {
		switch item.key {
		case "max_monthly_earning_cap_ceiling":
			ceilInt, _ := strconv.Atoi(item.value)
			if _, err := a.client.RPC(ctx, "odyssey_admin_set_global_earning_cap_ceiling", map[string]any{
				"p_admin_uid":   claims.UID,
				"p_new_ceiling": ceilInt,
			}); err != nil {
				errStr := err.Error()
				code := http.StatusInternalServerError
				switch {
				case strings.Contains(errStr, "P0029"), strings.Contains(errStr, "P0031"):
					code = http.StatusConflict
				case strings.Contains(errStr, "P0003"):
					code = http.StatusForbidden
				case strings.Contains(errStr, "P0005"):
					code = http.StatusBadRequest
				}
				shared.WriteJSONError(w, "gagal update ceiling global: "+errStr, code)
				return
			}
		case "timezone":
			if _, err := a.client.RPC(ctx, "odyssey_admin_set_system_timezone", map[string]any{
				"p_admin_uid": claims.UID,
				"p_timezone":  item.value,
			}); err != nil {
				errStr := err.Error()
				code := http.StatusInternalServerError
				switch {
				case strings.Contains(errStr, "P0031"):
					code = http.StatusConflict
				case strings.Contains(errStr, "P0003"):
					code = http.StatusForbidden
				case strings.Contains(errStr, "P0005"):
					code = http.StatusBadRequest
				}
				shared.WriteJSONError(w, "gagal update timezone: "+errStr, code)
				return
			}
		default:
			if err := upsert(item.key, item.value); err != nil {
				shared.WriteJSONError(w, "failed to update config: "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
	}

	// Return updated config
	a.HandleGetAdminConfig(w, r)
}

// CosmeticItemDTO represents cosmetic items returned to admin
type CosmeticItemDTO struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Slot      string `json:"slot"`
	Asset     string `json:"asset"`
	Tier      int    `json:"tier"`
	IsActive  bool   `json:"is_active"`
	CreatedAt string `json:"created_at,omitempty"`
}

func (a *API) HandleListCosmetics(w http.ResponseWriter, r *http.Request) {
	_, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	raw, err := a.client.Get(ctx, "cosmetic_items", "order=created_at.desc&select=*")
	if err != nil {
		shared.WriteJSONError(w, "gagal memuat daftar kosmetik: "+err.Error(), http.StatusInternalServerError)
		return
	}
	var items []CosmeticItemDTO
	if err := json.Unmarshal(raw, &items); err != nil {
		items = []CosmeticItemDTO{}
	}
	shared.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) HandleCreateCosmetic(w http.ResponseWriter, r *http.Request) {
	_, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Slot     string `json:"slot"`
		Asset    string `json:"asset"`
		Tier     *int   `json:"tier"`
		IsActive *bool  `json:"is_active"`
	}
	if err := shared.ReadJSON(r, &req); err != nil {
		shared.WriteJSONError(w, "invalid request body: "+err.Error(), http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		shared.WriteJSONError(w, "id wajib diisi", http.StatusBadRequest)
		return
	}
	slot := strings.TrimSpace(req.Slot)
	if slot != "frame" && slot != "effect" {
		shared.WriteJSONError(w, "slot harus 'frame' atau 'effect'", http.StatusBadRequest)
		return
	}
	asset := strings.TrimSpace(req.Asset)
	if asset == "" {
		shared.WriteJSONError(w, "asset wajib diisi", http.StatusBadRequest)
		return
	}
	tier := 1
	if req.Tier != nil {
		if *req.Tier < 1 {
			shared.WriteJSONError(w, "tier harus >= 1", http.StatusBadRequest)
			return
		}
		tier = *req.Tier
	}
	isActive := true
	if req.IsActive != nil {
		isActive = *req.IsActive
	}

	payload := map[string]any{
		"id":        id,
		"name":      strings.TrimSpace(req.Name),
		"slot":      slot,
		"asset":     asset,
		"tier":      tier,
		"is_active": isActive,
	}
	ctx := r.Context()
	res, err := a.client.Mutate(ctx, http.MethodPost, "cosmetic_items", payload, "")
	if err != nil {
		shared.WriteJSONError(w, "gagal membuat kosmetik: "+err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusCreated)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(res)
}

func (a *API) HandleUpdateCosmetic(w http.ResponseWriter, r *http.Request, id string) {
	_, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	if strings.TrimSpace(id) == "" {
		shared.WriteJSONError(w, "id tidak valid", http.StatusBadRequest)
		return
	}
	var req struct {
		Name     *string `json:"name"`
		Slot     *string `json:"slot"`
		Asset    *string `json:"asset"`
		Tier     *int    `json:"tier"`
		IsActive *bool   `json:"is_active"`
	}
	if err := shared.ReadJSON(r, &req); err != nil {
		shared.WriteJSONError(w, "invalid request body: "+err.Error(), http.StatusBadRequest)
		return
	}
	patch := map[string]any{}
	if req.Name != nil {
		patch["name"] = strings.TrimSpace(*req.Name)
	}
	if req.Slot != nil {
		slot := strings.TrimSpace(*req.Slot)
		if slot != "frame" && slot != "effect" {
			shared.WriteJSONError(w, "slot harus 'frame' atau 'effect'", http.StatusBadRequest)
			return
		}
		patch["slot"] = slot
	}
	if req.Asset != nil {
		asset := strings.TrimSpace(*req.Asset)
		if asset == "" {
			shared.WriteJSONError(w, "asset tidak boleh kosong", http.StatusBadRequest)
			return
		}
		patch["asset"] = asset
	}
	if req.Tier != nil {
		if *req.Tier < 1 {
			shared.WriteJSONError(w, "tier harus >= 1", http.StatusBadRequest)
			return
		}
		patch["tier"] = *req.Tier
	}
	if req.IsActive != nil {
		patch["is_active"] = *req.IsActive
	}
	if len(patch) == 0 {
		shared.WriteJSONError(w, "tidak ada field yang diubah", http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	res, err := a.client.Mutate(ctx, http.MethodPatch, "cosmetic_items", patch, "id=eq."+id)
	if err != nil {
		shared.WriteJSONError(w, "gagal memperbarui kosmetik: "+err.Error(), http.StatusInternalServerError)
		return
	}
	shared.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "result": string(res)})
}
