package family_tasks

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"odyssey/pkg/auth"
	"odyssey/pkg/db"
	"odyssey/pkg/shared"
	"odyssey/pkg/tasks"
)

type API struct {
	client db.SupabaseClient
}

func fetchSystemTimezone(ctx context.Context, client db.SupabaseClient) string {
	tz := shared.LoadConfig().Timezone
	raw, err := client.Get(ctx, "odyssey_system_config", "key=eq.timezone")
	if err == nil && len(raw) > 0 {
		var rows []struct {
			Value string `json:"value"`
		}
		if err := json.Unmarshal(raw, &rows); err == nil && len(rows) > 0 && strings.TrimSpace(rows[0].Value) != "" {
			if _, loadErr := time.LoadLocation(strings.TrimSpace(rows[0].Value)); loadErr == nil {
				return strings.TrimSpace(rows[0].Value)
			}
		}
	}
	return tz
}

func getEffectiveEarningCap(ctx context.Context, client db.SupabaseClient, uid string) int {
	if uid == "" {
		return 0
	}
	raw, err := client.Get(ctx, "odyssey_user_profiles", fmt.Sprintf("uid=eq.%s&select=role,income_status,monthly_earning_cap", uid))
	if err != nil || len(raw) == 0 {
		return 0
	}
	var rows []struct {
		Role              string `json:"role"`
		IncomeStatus      string `json:"income_status"`
		MonthlyEarningCap *int   `json:"monthly_earning_cap"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil || len(rows) == 0 {
		return 0
	}
	user := rows[0]
	if user.Role != "MEMBER" {
		return 0
	}
	// 1. Check carry-forward monthly target row at or before current month (falls back to profile when empty)
	tz := fetchSystemTimezone(ctx, client)
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	nowInTz := time.Now().In(loc)
	year, month := nowInTz.Year(), int(nowInTz.Month())
	monthStartStr := fmt.Sprintf("%04d-%02d-01", year, month)

	effStatus := user.IncomeStatus
	effBaseCapPtr := user.MonthlyEarningCap
	if mtRaw, mtErr := client.Get(ctx, "odyssey_member_monthly_targets", fmt.Sprintf("user_uid=eq.%s&period_start=lte.%s&order=period_start.desc&select=income_status,monthly_earning_cap", uid, monthStartStr)); mtErr == nil && len(mtRaw) > 0 {
		var mtRows []struct {
			IncomeStatus      string `json:"income_status"`
			MonthlyEarningCap *int   `json:"monthly_earning_cap"`
		}
		if err := json.Unmarshal(mtRaw, &mtRows); err == nil {
			for _, r := range mtRows {
				st := strings.ToUpper(strings.TrimSpace(r.IncomeStatus))
				if st != "" {
					effStatus = st
					effBaseCapPtr = r.MonthlyEarningCap
					break
				}
			}
		}
	}

	if effStatus != "CONFIGURED" || effBaseCapPtr == nil || *effBaseCapPtr <= 0 {
		return 0
	}
	baseCap := *effBaseCapPtr

	// Ceiling check (0 is explicit 0 ceiling, never falls back to 10000)
	ceiling := 10000
	if cfgRaw, err := client.Get(ctx, "odyssey_system_config", "key=eq.max_monthly_earning_cap_ceiling&select=value"); err == nil && len(cfgRaw) > 0 {
		var cfgRows []struct {
			Value string `json:"value"`
		}
		if err := json.Unmarshal(cfgRaw, &cfgRows); err == nil && len(cfgRows) > 0 {
			if v, err := strconv.Atoi(strings.TrimSpace(cfgRows[0].Value)); err == nil && v >= 0 {
				ceiling = v
			}
		}
	}
	if baseCap > ceiling {
		baseCap = ceiling
	}

	// Scheduled historical adjustment deduction
	deduction := 0
	adjRaw, err := client.Get(ctx, "odyssey_member_monthly_adjustments", fmt.Sprintf("user_uid=eq.%s&period_year=eq.%d&period_month=eq.%d&select=deduction_amount", uid, year, month))
	if err == nil && len(adjRaw) > 0 {
		var adjRows []struct {
			DeductionAmount int `json:"deduction_amount"`
		}
		if err := json.Unmarshal(adjRaw, &adjRows); err == nil && len(adjRows) > 0 {
			deduction = adjRows[0].DeductionAmount
		}
	}

	effective := baseCap - deduction
	if effective < 0 {
		return 0
	}
	return effective
}

func getEarnedThisPeriodForUser(ctx context.Context, client db.SupabaseClient, uid string) int {
	tz := fetchSystemTimezone(ctx, client)
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	nowInTz := time.Now().In(loc)
	curYear, curMonth := nowInTz.Year(), int(nowInTz.Month())
	periodStart := time.Date(curYear, nowInTz.Month(), 1, 0, 0, 0, 0, loc)
	periodEnd := periodStart.AddDate(0, 1, 0)
	raw, err := client.Get(ctx, "odyssey_coin_transactions", fmt.Sprintf("user_uid=eq.%s&type=eq.TASK_REWARD&select=amount,period_year,period_month,created_at", uid))
	if err != nil || len(raw) == 0 {
		return 0
	}
	var rows []struct {
		Amount      int       `json:"amount"`
		PeriodYear  *int      `json:"period_year"`
		PeriodMonth *int      `json:"period_month"`
		CreatedAt   time.Time `json:"created_at"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return 0
	}
	sum := 0
	for _, r := range rows {
		if r.PeriodYear != nil && r.PeriodMonth != nil {
			if *r.PeriodYear == curYear && *r.PeriodMonth == curMonth {
				sum += r.Amount
			}
			continue
		}
		if r.CreatedAt.IsZero() || (!r.CreatedAt.Before(periodStart) && r.CreatedAt.Before(periodEnd)) {
			sum += r.Amount
		}
	}
	return sum
}

func isEarningHalted(ctx context.Context, client db.SupabaseClient, uid string) bool {
	cap := getEffectiveEarningCap(ctx, client, uid)
	if cap <= 0 {
		return true
	}
	earned := getEarnedThisPeriodForUser(ctx, client, uid)
	return earned >= cap
}

func NewAPI(client db.SupabaseClient) *API {
	return &API{client: client}
}

type TaskRecord struct {
	ID             int64          `json:"id"`
	FamilyID       string         `json:"family_id"`
	Title          string         `json:"title"`
	Description    string         `json:"description"`
	TaskType       string         `json:"task_type"`
	EvaluationType string         `json:"evaluation_type,omitempty"`
	StepOrder      int            `json:"step_order"`
	ActiveDate     string         `json:"active_date,omitempty"`
	RewardCoins    int            `json:"reward_coins"`
	RewardXP       int            `json:"reward_xp"`
	YoutubeURL     string         `json:"youtube_url,omitempty"`
	Questions      any            `json:"questions,omitempty"`
	Config         map[string]any `json:"config,omitempty"`
	TargetScope    string         `json:"target_scope,omitempty"`
	TargetUserUID  string         `json:"target_user_uid,omitempty"`
	IsActive       bool           `json:"is_active"`
}

type SubmissionRecord struct {
	ID                  int64   `json:"id"`
	TaskID              int64   `json:"task_id"`
	UserUID             string  `json:"user_uid"`
	SubmissionType      string  `json:"submission_type"`
	Status              string  `json:"status"`
	CoinsEarned         int     `json:"coins_earned"`
	ReservedCoins       int     `json:"reserved_coins,omitempty"`
	ReservedPeriodYear  *int    `json:"reserved_period_year,omitempty"`
	ReservedPeriodMonth *int    `json:"reserved_period_month,omitempty"`
	XPEarned            int     `json:"xp_earned"`
	AdminNotes          *string `json:"admin_notes,omitempty"`
	CreatedAt           string  `json:"created_at"`
}

type TaskView struct {
	ID             int64          `json:"id"`
	Title          string         `json:"title"`
	Description    string         `json:"description"`
	TaskType       string         `json:"task_type"`
	EvaluationType string         `json:"evaluation_type,omitempty"`
	StepOrder      int            `json:"step_order"`
	ActiveDate     string         `json:"active_date,omitempty"`
	RewardCoins    int            `json:"reward_coins"`
	RewardXP       int            `json:"reward_xp"`
	Status         string         `json:"status"` // "UNLOCKED", "LOCKED", "PENDING", "APPROVED", "REJECTED"
	IsLocked       bool           `json:"is_locked"`
	EarningLocked  bool           `json:"earning_locked,omitempty"`
	Config         map[string]any `json:"config,omitempty"`
	TargetScope    string         `json:"target_scope,omitempty"`
	TargetUserUID  string         `json:"target_user_uid,omitempty"`
	AdminNotes     *string        `json:"admin_notes,omitempty"`
	CoinsEarned    int            `json:"coins_earned"`
	XPEarned       int            `json:"xp_earned"`
	SubmittedAt    *string        `json:"submitted_at,omitempty"`
}

func buildDayTaskViews(dbTaskList []TaskRecord, subMap map[int64]SubmissionRecord) []TaskView {
	taskViews := make([]TaskView, len(dbTaskList))
	prevStepCompletedOrPending := true

	for i, t := range dbTaskList {
		sub, hasSub := subMap[t.ID]

		cfg := t.Config
		if cfg == nil {
			cfg = make(map[string]any)
		} else {
			cfgCopy := make(map[string]any, len(cfg))
			for k, v := range cfg {
				cfgCopy[k] = v
			}
			cfg = cfgCopy
		}

		if t.YoutubeURL != "" && cfg["youtube_url"] == nil {
			cfg["youtube_url"] = t.YoutubeURL
		}
		if t.Questions != nil && cfg["questions"] == nil {
			cfg["questions"] = t.Questions
		}

		if sanitizedCfg, ok := sanitizeValue(cfg).(map[string]any); ok {
			cfg = sanitizedCfg
		}
		if cfg["questions"] != nil {
			cfg["questions"] = sanitizeQuestions(cfg["questions"])
		}

		evalType := tasks.ResolveEvaluationTypeForConfig(t.TaskType, t.EvaluationType, t.Config)

		view := TaskView{
			ID:             t.ID,
			Title:          t.Title,
			Description:    t.Description,
			TaskType:       t.TaskType,
			EvaluationType: evalType,
			StepOrder:      t.StepOrder,
			ActiveDate:     t.ActiveDate,
			RewardCoins:    t.RewardCoins,
			RewardXP:       t.RewardXP,
			TargetScope:    t.TargetScope,
			TargetUserUID:  t.TargetUserUID,
			Config:         cfg,
		}

		if hasSub {
			view.Status = sub.Status
			view.CoinsEarned = sub.CoinsEarned
			view.XPEarned = sub.XPEarned
			view.AdminNotes = sub.AdminNotes
			createdAt := sub.CreatedAt
			view.SubmittedAt = &createdAt
			view.IsLocked = false
			prevStepCompletedOrPending = (sub.Status == "APPROVED" || sub.Status == "PENDING")
		} else {
			if prevStepCompletedOrPending {
				view.Status = "UNLOCKED"
				view.IsLocked = false
			} else {
				view.Status = "LOCKED"
				view.IsLocked = true
			}
			prevStepCompletedOrPending = false
		}

		taskViews[i] = view
	}
	return taskViews
}

// sanitizeValue recursively strips any answer-leaking fields from maps, slices, and nested structures.
func sanitizeValue(val any) any {
	if val == nil {
		return nil
	}
	switch v := val.(type) {
	case map[string]any:
		cleaned := make(map[string]any, len(v))
		for k, item := range v {
			lowerK := strings.ToLower(k)
			// Normalize: remove underscores for camelCase / snake_case agnostic matching
			normalized := strings.ReplaceAll(lowerK, "_", "")
			if lowerK == "correct_answer" || normalized == "correctanswer" ||
				lowerK == "correct_ans" || normalized == "correctans" ||
				lowerK == "expected_answer" || normalized == "expectedanswer" ||
				lowerK == "answer_key" || normalized == "answerkey" ||
				lowerK == "is_correct" || normalized == "iscorrect" ||
				lowerK == "answer" || lowerK == "solution" || lowerK == "correct" ||
				lowerK == "correct_option" || normalized == "correctoption" ||
				strings.Contains(normalized, "correctanswer") ||
				strings.Contains(normalized, "answerkey") ||
				strings.Contains(lowerK, "is_correct") {
				continue
			}
			cleaned[k] = sanitizeValue(item)
		}
		return cleaned
	case []any:
		cleanedList := make([]any, len(v))
		for i, item := range v {
			cleanedList[i] = sanitizeValue(item)
		}
		return cleanedList
	default:
		return v
	}
}

// sanitizeQuestions ensures answer keys (correct_answer, expected_answer, etc.) NEVER leak to the client.
func sanitizeQuestions(rawQuestions any) any {
	if rawQuestions == nil {
		return []any{}
	}

	rawBytes, err := json.Marshal(rawQuestions)
	if err != nil {
		return []any{}
	}

	var parsed any
	if err := json.Unmarshal(rawBytes, &parsed); err != nil {
		return []any{}
	}

	return sanitizeValue(parsed)
}

func (a *API) HandleGetToday(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		shared.WriteUnauthorized(w)
		return
	}
	uid := claims.UID
	familyID := claims.FamilyID

	// 0. Fetch user profile for active check, join-date backlog guard, wallet cap, & endorsement consent
	var userJoinDateStr string
	var walletBalanceCap *int
	var walletBalance int64
	var isMemberRole bool
	endorsementConsent := "PENDING"
	profRaw, err := a.client.Get(ctx, "odyssey_user_profiles", fmt.Sprintf("uid=eq.%s", uid))
	if err == nil && len(profRaw) > 0 {
		var profs []db.UserProfile
		if err := json.Unmarshal(profRaw, &profs); err == nil && len(profs) > 0 {
			if !profs[0].IsActive {
				shared.WriteJSONError(w, "akun Anda nonaktif, silakan hubungi admin", http.StatusForbidden)
				return
			}
			walletBalance = profs[0].Coins
			isMemberRole = (profs[0].Role == "MEMBER")
			if isMemberRole && profs[0].WalletBalanceCap != nil && *profs[0].WalletBalanceCap > 0 {
				walletBalanceCap = profs[0].WalletBalanceCap
			}
			if profs[0].EndorsementConsent != "" {
				endorsementConsent = profs[0].EndorsementConsent
			}
			tzName := fetchSystemTimezone(ctx, a.client)
			loc, err := time.LoadLocation(tzName)
			if err != nil {
				loc = time.FixedZone("WIB", 7*3600)
			}
			userJoinDateStr = profs[0].CreatedAt.In(loc).Format("2006-01-02")
		}
	}

	// 1. Fetch active tasks for [catchupStart .. today] in system timezone
	// Using single deterministic query ordered by step_order.asc,id.asc.
	tzName := fetchSystemTimezone(ctx, a.client)
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	nowInTz := time.Now().In(loc)
	curYear, curMonth := nowInTz.Year(), int(nowInTz.Month())
	todayStr := nowInTz.Format("2006-01-02")
	monthStartTime := time.Date(curYear, nowInTz.Month(), 1, 0, 0, 0, 0, loc)
	monthEndTime := monthStartTime.AddDate(0, 1, 0)
	monthStartStr := monthStartTime.Format("2006-01-02")
	catchupStartStr := monthStartStr
	if userJoinDateStr != "" && userJoinDateStr > catchupStartStr {
		catchupStartStr = userJoinDateStr
	}

	dateFilter := fmt.Sprintf("active_date=eq.%s", todayStr)
	if todayStr > catchupStartStr {
		dateFilter = fmt.Sprintf("active_date=gte.%s&active_date=lte.%s", catchupStartStr, todayStr)
	}
	params := fmt.Sprintf("is_active=eq.true&%s&order=step_order.asc,id.asc", dateFilter)
	if familyID != "" {
		params = fmt.Sprintf("is_active=eq.true&family_id=eq.%s&%s&order=step_order.asc,id.asc", familyID, dateFilter)
	}

	taskRaw, err := a.client.Get(ctx, "odyssey_tasks", params)
	if err != nil {
		shared.WriteJSONError(w, "failed to load daily tasks: "+err.Error(), http.StatusInternalServerError)
		return
	}

	var rawTaskList []TaskRecord
	if err := json.Unmarshal(taskRaw, &rawTaskList); err != nil {
		shared.WriteJSONError(w, "invalid tasks payload", http.StatusInternalServerError)
		return
	}

	// Split today tasks vs same-month catch-up tasks with family, USER scope, & join-date filtering
	hasEndorsementTasks := false
	dbTaskList := make([]TaskRecord, 0, len(rawTaskList))
	cuFiltered := make([]TaskRecord, 0, len(rawTaskList))
	for _, t := range rawTaskList {
		if familyID != "" && t.FamilyID != "" && t.FamilyID != familyID {
			continue
		}
		if t.TargetScope == "USER" && t.TargetUserUID != uid {
			continue
		}
		if userJoinDateStr != "" && t.ActiveDate != "" && t.ActiveDate < userJoinDateStr {
			continue
		}
		isEndorsement := isEndorsementConfig(t.Config)
		if isEndorsement {
			hasEndorsementTasks = true
			if endorsementConsent == "OPTED_OUT" {
				continue
			}
		}
		if t.ActiveDate == "" || t.ActiveDate == todayStr {
			dbTaskList = append(dbTaskList, t)
		} else if t.ActiveDate >= catchupStartStr && t.ActiveDate < todayStr {
			cuFiltered = append(cuFiltered, t)
		}
	}

	// 2. Fetch user's submissions
	subRaw, err := a.client.Get(ctx, "odyssey_task_submissions", fmt.Sprintf("user_uid=eq.%s", uid))
	var submissions []SubmissionRecord
	if err == nil && len(subRaw) > 0 {
		_ = json.Unmarshal(subRaw, &submissions)
	}

	subMap := make(map[int64]SubmissionRecord)
	for _, s := range submissions {
		subMap[s.TaskID] = s
	}

	// 3. Build step views and evaluate linear progression
	taskViews := buildDayTaskViews(dbTaskList, subMap)

	// 3b. Build same-month catch-up task views sorted newest catch-up date first
	catchupViews := make([]TaskView, 0)
	if len(cuFiltered) > 0 {
		byDate := make(map[string][]TaskRecord)
		dateOrder := make([]string, 0)
		for _, t := range cuFiltered {
			if _, exists := byDate[t.ActiveDate]; !exists {
				dateOrder = append(dateOrder, t.ActiveDate)
			}
			byDate[t.ActiveDate] = append(byDate[t.ActiveDate], t)
		}
		sort.Slice(dateOrder, func(i, j int) bool {
			return dateOrder[i] > dateOrder[j]
		})
		for _, dStr := range dateOrder {
			dayViews := buildDayTaskViews(byDate[dStr], subMap)
			for _, dv := range dayViews {
				if dv.Status == "APPROVED" {
					continue
				}
				catchupViews = append(catchupViews, dv)
			}
		}
	}

	// Defense-in-depth: earning cap status & wallet balance hard cap
	earningLocked := isEarningHalted(ctx, a.client, uid)
	cap := getEffectiveEarningCap(ctx, a.client, uid)
	earned := getEarnedThisPeriodForUser(ctx, a.client, uid)

	pendingReservedCoins := 0
	reservedThisPeriod := 0
	for _, s := range submissions {
		if s.Status == "PENDING" && s.ReservedCoins > 0 {
			pendingReservedCoins += s.ReservedCoins
			if s.ReservedPeriodYear != nil && s.ReservedPeriodMonth != nil {
				if *s.ReservedPeriodYear == curYear && *s.ReservedPeriodMonth == curMonth {
					reservedThisPeriod += s.ReservedCoins
				}
			} else if tParsed, pErr := time.Parse(time.RFC3339, s.CreatedAt); pErr != nil || (!tParsed.Before(monthStartTime) && tParsed.Before(monthEndTime)) {
				reservedThisPeriod += s.ReservedCoins
			}
		}
	}

	pendingClaimsCoins := 0
	if walletBalanceCap != nil {
		if claimRaw, err := a.client.Get(ctx, "odyssey_claims", fmt.Sprintf("user_uid=eq.%s&status=eq.PENDING&select=coins_redeemed", uid)); err == nil && len(claimRaw) > 0 {
			var claimRows []struct {
				CoinsRedeemed int `json:"coins_redeemed"`
			}
			if err := json.Unmarshal(claimRaw, &claimRows); err == nil {
				for _, c := range claimRows {
					if c.CoinsRedeemed > 0 {
						pendingClaimsCoins += c.CoinsRedeemed
					}
				}
			}
		}
	}

	var walletHeadroom *int
	walletCapReached := false
	if walletBalanceCap != nil {
		hr := *walletBalanceCap - int(walletBalance) - pendingReservedCoins - pendingClaimsCoins
		if hr < 0 {
			hr = 0
		}
		walletHeadroom = &hr
		walletCapReached = (hr == 0)
	}

	if earningLocked || walletCapReached {
		// Mark coin-earning tasks as earning-locked (UI shows cap reached indicator),
		// but NEVER block task progression or EXP accumulation (IsLocked remains false).
		for i := range taskViews {
			if taskViews[i].RewardCoins > 0 {
				taskViews[i].EarningLocked = true
			}
		}
		for i := range catchupViews {
			if catchupViews[i].RewardCoins > 0 {
				catchupViews[i].EarningLocked = true
			}
		}
	}

	shared.WriteJSON(w, http.StatusOK, map[string]any{
		"tasks":                  taskViews,
		"catchup_tasks":          catchupViews,
		"endorsement_consent":    endorsementConsent,
		"has_endorsement_tasks":  hasEndorsementTasks,
		"earning_locked":         earningLocked,
		"earning_cap":            cap,
		"earned":                 earned,
		"reserved":               reservedThisPeriod,
		"wallet_cap_reached":     walletCapReached,
		"wallet_balance_cap":     walletBalanceCap,
		"wallet_balance":         walletBalance,
		"pending_reserved_coins": pendingReservedCoins,
		"pending_claims_coins":   pendingClaimsCoins,
		"wallet_headroom":        walletHeadroom,
	})
}

func isUserBlocked(ctx context.Context, client db.SupabaseClient, uid string) bool {
	raw, err := client.Get(ctx, "odyssey_user_profiles", fmt.Sprintf("uid=eq.%s&select=is_active", uid))
	if err != nil || len(raw) == 0 || len(raw) <= 2 {
		return false
	}
	if !strings.Contains(string(raw), "is_active") {
		return false
	}
	var rows []struct {
		IsActive *bool `json:"is_active"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil || len(rows) == 0 || rows[0].IsActive == nil {
		return false
	}
	return !*rows[0].IsActive
}

func (a *API) HandleSubmit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		shared.WriteUnauthorized(w)
		return
	}
	uid := claims.UID
	if isUserBlocked(ctx, a.client, uid) {
		shared.WriteJSONError(w, "akun Anda diblokir, tidak dapat mengerjakan tugas", http.StatusForbidden)
		return
	}
	// NOTE: Reaching monthly earning cap must NEVER block task submission.
	// Tasks completed after cap is reached award 0 coins, full EXP, and maintain streaks.

	// Extract Task ID from path: /api/tasks/{id}/submit
	path := strings.TrimPrefix(r.URL.Path, "/api/tasks/")
	path = strings.TrimSuffix(path, "/submit")
	taskID, err := strconv.ParseInt(path, 10, 64)
	if err != nil || taskID <= 0 {
		shared.WriteJSONError(w, "invalid task ID", http.StatusBadRequest)
		return
	}

	var reqBody struct {
		SubmissionType string         `json:"submission_type"` // "AUTO_QUIZ" | "MANUAL_VERIFY"
		Answers        map[string]any `json:"answers,omitempty"`
		Payload        map[string]any `json:"payload,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
		shared.WriteJSONError(w, "invalid request body", http.StatusBadRequest)
		return
	}

	// 1. Fetch task details to verify task_type and family_id scoping
	taskRaw, err := a.client.Get(ctx, "odyssey_tasks", fmt.Sprintf("id=eq.%d", taskID))
	if err != nil {
		shared.WriteJSONError(w, "task not found", http.StatusNotFound)
		return
	}
	var taskList []TaskRecord
	if err := json.Unmarshal(taskRaw, &taskList); err != nil || len(taskList) == 0 {
		shared.WriteJSONError(w, "task not found", http.StatusNotFound)
		return
	}
	targetTask := taskList[0]

	// Tenant check: Task must belong to the user's family
	if targetTask.FamilyID != "" && claims.FamilyID != "" && targetTask.FamilyID != claims.FamilyID {
		shared.WriteJSONError(w, "access denied: task belongs to another family", http.StatusForbidden)
		return
	}

	// Personal task authorization: USER scope must match authenticated UID
	if targetTask.TargetScope == "USER" && targetTask.TargetUserUID != uid {
		shared.WriteJSONError(w, "access denied: task is assigned to another user", http.StatusForbidden)
		return
	}

	// Endorsement consent check: user must explicitly opt in before submitting endorsement tasks
	if isEndorsementConfig(targetTask.Config) {
		consent := getEndorsementConsent(ctx, a.client, uid)
		if consent == "OPTED_OUT" {
			shared.WriteJSONError(w, "Kamu memilih tidak mengikuti tugas endorsement", http.StatusForbidden)
			return
		}
		if consent != "OPTED_IN" {
			shared.WriteJSONError(w, "Harap konfirmasi persetujuan tugas endorsement terlebih dahulu", http.StatusForbidden)
			return
		}
	}

	// Same-month catch-up & active window check
	if targetTask.ActiveDate != "" {
		tzName := fetchSystemTimezone(ctx, a.client)
		loc, err := time.LoadLocation(tzName)
		if err != nil {
			loc = time.FixedZone("WIB", 7*3600)
		}
		nowInTz := time.Now().In(loc)
		todayStr := nowInTz.Format("2006-01-02")
		monthStartStr := time.Date(nowInTz.Year(), nowInTz.Month(), 1, 0, 0, 0, 0, loc).Format("2006-01-02")
		if targetTask.ActiveDate < monthStartStr || targetTask.ActiveDate > todayStr {
			shared.WriteJSONError(w, "tugas di luar periode bulan berjalan tidak dapat dikerjakan", http.StatusBadRequest)
			return
		}
	}

	// 2. Check if already approved (Anti-double-claim check at API level)
	existingSubRaw, _ := a.client.Get(ctx, "odyssey_task_submissions", fmt.Sprintf("task_id=eq.%d&user_uid=eq.%s", taskID, uid))
	var existingSubs []SubmissionRecord
	if len(existingSubRaw) > 0 {
		_ = json.Unmarshal(existingSubRaw, &existingSubs)
		if len(existingSubs) > 0 && existingSubs[0].Status == "APPROVED" {
			shared.WriteJSONError(w, "task already completed and rewarded", http.StatusBadRequest)
			return
		}
	}

	// 3. Determine if Auto-Graded vs Manual Verification
	// NOTE: VIDEO + essay prompt resolves to ADMIN_REVIEW even when the
	// stored evaluation_type is a legacy AUTO (see ResolveEvaluationTypeForConfig).
	resolvedEval := tasks.ResolveEvaluationTypeForConfig(targetTask.TaskType, targetTask.EvaluationType, targetTask.Config)
	// ADMIN_REVIEW tasks always take the manual path, even if the client
	// explicitly requests AUTO_QUIZ — this closes an instant-approval /
	// instant-reward bypass for essay/photo/document submissions.
	isAuto := resolvedEval == "AUTO" && reqBody.SubmissionType != "MANUAL_VERIFY"

	if isAuto {
		answers := reqBody.Answers
		if answers == nil {
			answers = reqBody.Payload
		}
		if answers == nil {
			answers = make(map[string]any)
		}

		// Decision/finance scenario (MINI_GAME + config.scenario): never trust
		// the client-reported score/balance. Recompute authoritatively from
		// the task config stored in DB.
		if targetTask.TaskType == "MINI_GAME" {
			if _, hasScenario := tasks.GetDecisionScenario(targetTask.Config); hasScenario {
				var choices map[string]any
				if cRaw, ok := answers["choices"]; ok && cRaw != nil {
					if cMap, ok := cRaw.(map[string]any); ok {
						choices = cMap
					}
				}

				gameName, _ := targetTask.Config["game"].(string)
				if strings.TrimSpace(gameName) == "DECISION_PRIORITY" {
					score, finalBalance, err := tasks.EvaluateDecisionPriorityScore(targetTask.Config, choices)
					if err != nil {
						shared.WriteJSONError(w, "hasil permainan tidak valid: "+err.Error(), http.StatusBadRequest)
						return
					}
					answers["choices"] = choices
					answers["final_balance"] = finalBalance
					answers["score"] = score
				} else {
					finalBalance, err := tasks.ValidateDecisionChoices(targetTask.Config, choices)
					if err != nil {
						shared.WriteJSONError(w, "hasil permainan tidak valid: "+err.Error(), http.StatusBadRequest)
						return
					}
					answers["choices"] = choices
					answers["final_balance"] = finalBalance
					answers["score"] = 100
				}
			} else {
				gameName, _ := targetTask.Config["game"].(string)
				normGame := strings.ToUpper(strings.TrimSpace(gameName))
				if normGame == "MEMORY" || normGame == "MEMORY_MATCH" {
					recomputedScore, err := validateAndScoreMemoryGame(targetTask.Config, answers)
					if err != nil {
						shared.WriteJSONError(w, "hasil permainan tidak valid: "+err.Error(), http.StatusBadRequest)
						return
					}
					answers["score"] = recomputedScore
				}
			}
		}

		rpcPayload := map[string]any{
			"p_task_id":  taskID,
			"p_user_uid": uid,
			"p_answers":  answers,
		}
		rpcRes, err := a.client.RPC(ctx, "odyssey_submit_auto_task", rpcPayload)
		if err != nil {
			shared.WriteJSONError(w, "submission failed: "+err.Error(), http.StatusBadRequest)
			return
		}
		var result map[string]any
		_ = json.Unmarshal(rpcRes, &result)
		// Post-task ticket claim hook (server-authoritative daily ticket)
		if ok, _ := result["success"].(bool); ok {
			claimRes, claimErr := a.client.RPC(ctx, "odyssey_claim_daily_ticket", map[string]any{"p_user_uid": uid})
			if claimErr == nil && len(claimRes) > 0 {
				var claimData map[string]any
				if err := json.Unmarshal(claimRes, &claimData); err == nil {
					result["ticket_granted"] = claimData["granted"]
					result["ticket_balance"] = claimData["tickets"]
				}
			}
		}
		shared.WriteJSON(w, http.StatusOK, result)
		return
	}

	// Manual verification (PHOTO_UPLOAD, DOCUMENT_UPLOAD, TEXT_RESPONSE, PHOTO_PROOF)
	payload := reqBody.Payload
	if payload == nil {
		payload = reqBody.Answers
	}
	if payload == nil {
		payload = make(map[string]any)
	}

	rpcPayload := map[string]any{
		"p_task_id":  taskID,
		"p_user_uid": uid,
		"p_payload":  payload,
	}
	rpcRes, err := a.client.RPC(ctx, "odyssey_submit_manual_task", rpcPayload)
	if err != nil {
		shared.WriteJSONError(w, "manual submission failed: "+err.Error(), http.StatusBadRequest)
		return
	}
	var result map[string]any
	_ = json.Unmarshal(rpcRes, &result)
	shared.WriteJSON(w, http.StatusOK, result)
}

// Disallowed dangerous extensions
var disallowedExtensions = map[string]bool{
	".exe": true, ".dll": true, ".so": true, ".sh": true,
	".bat": true, ".cmd": true, ".msi": true, ".com": true,
	".vbs": true, ".ps1": true, ".php": true, ".phtml": true,
	".js": true, ".jsp": true, ".asp": true, ".aspx": true,
	".py": true, ".rb": true, ".cgi": true, ".jar": true,
}

// sanitizeFilename strips path traversal sequences and unprintable control characters.
func sanitizeFilename(raw string) string {
	base := filepath.Base(raw)
	base = strings.ReplaceAll(base, "\\", "_")
	base = strings.ReplaceAll(base, "/", "_")
	base = strings.ReplaceAll(base, "..", "")
	base = strings.TrimSpace(base)

	var sb strings.Builder
	for _, r := range base {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '.' || r == '_' || r == '-' || r == ' ' {
			sb.WriteRune(r)
		} else {
			sb.WriteRune('_')
		}
	}
	res := strings.TrimSpace(sb.String())
	if res == "" || res == "." {
		return "uploaded_file"
	}
	return res
}

func (a *API) HandleUploadProof(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		shared.WriteUnauthorized(w)
		return
	}
	uid := claims.UID
	if isUserBlocked(ctx, a.client, uid) {
		shared.WriteJSONError(w, "akun Anda diblokir", http.StatusForbidden)
		return
	}
	familyID := claims.FamilyID
	if familyID == "" {
		familyID = "family_default"
	}

	// Max upload payload (single shared limit, see shared.DefaultMaxUploadBytes)
	if err := r.ParseMultipartForm(shared.DefaultMaxUploadBytes); err != nil {
		shared.WriteJSONError(w, "file too large (max 10MB)", http.StatusBadRequest)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		shared.WriteJSONError(w, "file field is required: "+err.Error(), http.StatusBadRequest)
		return
	}
	defer file.Close()

	if header.Size <= 0 {
		shared.WriteJSONError(w, "file cannot be empty", http.StatusBadRequest)
		return
	}
	if header.Size > shared.DefaultMaxUploadBytes {
		shared.WriteJSONError(w, "file size exceeds 10MB limit", http.StatusBadRequest)
		return
	}

	ext := strings.ToLower(filepath.Ext(header.Filename))
	if disallowedExtensions[ext] {
		shared.WriteJSONError(w, "tipe file executable / script tidak diizinkan", http.StatusBadRequest)
		return
	}

	fileBytes := make([]byte, header.Size)
	if _, err := file.Read(fileBytes); err != nil {
		shared.WriteJSONError(w, "failed to read file: "+err.Error(), http.StatusBadRequest)
		return
	}

	declaredType := header.Header.Get("Content-Type")
	detectedType := http.DetectContentType(fileBytes)
	contentType := declaredType
	if contentType == "" || contentType == "application/octet-stream" {
		contentType = detectedType
	}

	// Reject HTML / script content types to prevent stored XSS (check both declared and detected)
	lowerDeclared := strings.ToLower(declaredType)
	lowerDetected := strings.ToLower(detectedType)
	lowerContent := strings.ToLower(contentType)
	if strings.Contains(lowerContent, "text/html") || strings.Contains(lowerContent, "javascript") || strings.Contains(lowerContent, "application/x-sh") ||
		strings.Contains(lowerDetected, "text/html") || strings.Contains(lowerDetected, "javascript") ||
		strings.Contains(lowerDeclared, "text/html") || strings.Contains(lowerDeclared, "javascript") {
		shared.WriteJSONError(w, "invalid content type", http.StatusBadRequest)
		return
	}

	cleanFileName := sanitizeFilename(header.Filename)

	// Generate secure random nonce for storage path
	randBytes := make([]byte, 4)
	_, _ = rand.Read(randBytes)
	randHex := hex.EncodeToString(randBytes)

	storagePath := fmt.Sprintf("%s/%s/%d_%s_%s", familyID, uid, time.Now().Unix(), randHex, cleanFileName)

	publicURL, err := a.client.UploadStorage(ctx, "task-proofs", storagePath, contentType, fileBytes)
	if err != nil {
		shared.WriteJSONError(w, "failed to upload to storage: "+err.Error(), http.StatusInternalServerError)
		return
	}

	shared.WriteJSON(w, http.StatusOK, map[string]any{
		"file_url":     publicURL,
		"file_name":    cleanFileName,
		"file_size":    len(fileBytes),
		"storage_path": storagePath,
	})
}

func (a *API) HandleGetTask(w http.ResponseWriter, r *http.Request, taskID int64) {
	ctx := r.Context()
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		shared.WriteUnauthorized(w)
		return
	}
	uid := claims.UID
	familyID := claims.FamilyID

	taskRaw, err := a.client.Get(ctx, "odyssey_tasks", fmt.Sprintf("id=eq.%d", taskID))
	if err != nil {
		shared.WriteJSONError(w, "task not found", http.StatusNotFound)
		return
	}
	var taskList []TaskRecord
	if err := json.Unmarshal(taskRaw, &taskList); err != nil || len(taskList) == 0 {
		shared.WriteJSONError(w, "task not found", http.StatusNotFound)
		return
	}
	targetTask := taskList[0]

	// Tenant check: Task must belong to the user's family
	if targetTask.FamilyID != "" && familyID != "" && targetTask.FamilyID != familyID {
		shared.WriteJSONError(w, "access denied: task belongs to another family", http.StatusForbidden)
		return
	}

	// Personal task authorization: USER scope must match authenticated UID
	if targetTask.TargetScope == "USER" && targetTask.TargetUserUID != uid {
		shared.WriteJSONError(w, "access denied: task is assigned to another user", http.StatusForbidden)
		return
	}

	// Endorsement consent check: user must explicitly opt in before submitting endorsement tasks
	if isEndorsementConfig(targetTask.Config) {
		consent := getEndorsementConsent(ctx, a.client, uid)
		if consent == "OPTED_OUT" {
			shared.WriteJSONError(w, "Kamu memilih tidak mengikuti tugas endorsement", http.StatusForbidden)
			return
		}
		if consent != "OPTED_IN" {
			shared.WriteJSONError(w, "Harap konfirmasi persetujuan tugas endorsement terlebih dahulu", http.StatusForbidden)
			return
		}
	}

	// Same-month catch-up & active window check
	if targetTask.ActiveDate != "" {
		tzName := fetchSystemTimezone(ctx, a.client)
		loc, err := time.LoadLocation(tzName)
		if err != nil {
			loc = time.FixedZone("WIB", 7*3600)
		}
		nowInTz := time.Now().In(loc)
		todayStr := nowInTz.Format("2006-01-02")
		monthStartStr := time.Date(nowInTz.Year(), nowInTz.Month(), 1, 0, 0, 0, 0, loc).Format("2006-01-02")
		if targetTask.ActiveDate < monthStartStr || targetTask.ActiveDate > todayStr {
			shared.WriteJSONError(w, "tugas di luar periode bulan berjalan tidak dapat dikerjakan", http.StatusBadRequest)
			return
		}
	}

	// Fetch user's submission for this task if any
	subRaw, _ := a.client.Get(ctx, "odyssey_task_submissions", fmt.Sprintf("task_id=eq.%d&user_uid=eq.%s", taskID, uid))
	var submissions []SubmissionRecord
	if len(subRaw) > 0 {
		_ = json.Unmarshal(subRaw, &submissions)
	}

	cfg := targetTask.Config
	if cfg == nil {
		cfg = make(map[string]any)
	} else {
		cfgCopy := make(map[string]any)
		for k, v := range cfg {
			cfgCopy[k] = v
		}
		cfg = cfgCopy
	}

	if targetTask.YoutubeURL != "" && cfg["youtube_url"] == nil {
		cfg["youtube_url"] = targetTask.YoutubeURL
	}
	if targetTask.Questions != nil && cfg["questions"] == nil {
		cfg["questions"] = targetTask.Questions
	}

	// Sanitize config and questions
	if sanitizedCfg, ok := sanitizeValue(cfg).(map[string]any); ok {
		cfg = sanitizedCfg
	}
	if cfg["questions"] != nil {
		cfg["questions"] = sanitizeQuestions(cfg["questions"])
	}

	evalType := tasks.ResolveEvaluationTypeForConfig(targetTask.TaskType, targetTask.EvaluationType, cfg)

	view := TaskView{
		ID:             targetTask.ID,
		Title:          targetTask.Title,
		Description:    targetTask.Description,
		TaskType:       targetTask.TaskType,
		EvaluationType: evalType,
		StepOrder:      targetTask.StepOrder,
		RewardCoins:    targetTask.RewardCoins,
		RewardXP:       targetTask.RewardXP,
		TargetScope:    targetTask.TargetScope,
		TargetUserUID:  targetTask.TargetUserUID,
		Config:         cfg,
		Status:         "UNLOCKED",
		IsLocked:       false,
	}

	if len(submissions) > 0 {
		sub := submissions[0]
		view.Status = sub.Status
		view.CoinsEarned = sub.CoinsEarned
		view.XPEarned = sub.XPEarned
		view.AdminNotes = sub.AdminNotes
		createdAt := sub.CreatedAt
		view.SubmittedAt = &createdAt
	}

	shared.WriteJSON(w, http.StatusOK, view)
}

func isEndorsementConfig(cfg any) bool {
	if cfg == nil {
		return false
	}
	switch v := cfg.(type) {
	case map[string]any:
		flag, _ := v["is_endorsement"].(bool)
		return flag
	case json.RawMessage:
		if len(v) == 0 {
			return false
		}
		var m map[string]any
		if err := json.Unmarshal(v, &m); err == nil {
			flag, _ := m["is_endorsement"].(bool)
			return flag
		}
	case string:
		if strings.TrimSpace(v) == "" {
			return false
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(v), &m); err == nil {
			flag, _ := m["is_endorsement"].(bool)
			return flag
		}
	}
	return false
}

func getEndorsementConsent(ctx context.Context, client db.SupabaseClient, uid string) string {
	raw, err := client.Get(ctx, "odyssey_user_profiles", fmt.Sprintf("uid=eq.%s&select=endorsement_consent", uid))
	if err != nil || len(raw) == 0 {
		return "PENDING"
	}
	var rows []struct {
		EndorsementConsent string `json:"endorsement_consent"`
	}
	if err := json.Unmarshal(raw, &rows); err == nil && len(rows) > 0 && rows[0].EndorsementConsent != "" {
		return rows[0].EndorsementConsent
	}
	return "PENDING"
}

func (a *API) HandleSetEndorsementConsent(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		shared.WriteUnauthorized(w)
		return
	}
	uid := claims.UID

	var req struct {
		Consent string `json:"consent"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		shared.WriteJSONError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	consent := strings.ToUpper(strings.TrimSpace(req.Consent))
	if consent != "OPTED_IN" && consent != "OPTED_OUT" {
		shared.WriteJSONError(w, "consent harus OPTED_IN atau OPTED_OUT", http.StatusBadRequest)
		return
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	patch := map[string]any{
		"endorsement_consent":            consent,
		"endorsement_consent_updated_at": nowStr,
	}
	if _, err := a.client.Mutate(ctx, http.MethodPatch, "odyssey_user_profiles", patch, fmt.Sprintf("uid=eq.%s", uid)); err != nil {
		shared.WriteJSONError(w, "gagal menyimpan persetujuan endorsement: "+err.Error(), http.StatusInternalServerError)
		return
	}

	shared.WriteJSON(w, http.StatusOK, map[string]any{
		"endorsement_consent":            consent,
		"endorsement_consent_updated_at": nowStr,
	})
}

func (a *API) HandleDeferTask(w http.ResponseWriter, r *http.Request, taskID int64) {
	ctx := r.Context()
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		shared.WriteUnauthorized(w)
		return
	}
	uid := claims.UID

	tRaw, err := a.client.Get(ctx, "odyssey_tasks", fmt.Sprintf("id=eq.%d", taskID))
	if err != nil || len(tRaw) == 0 || strings.TrimSpace(string(tRaw)) == "[]" {
		shared.WriteJSONError(w, "tugas tidak ditemukan", http.StatusNotFound)
		return
	}
	var rows []map[string]any
	if err := json.Unmarshal(tRaw, &rows); err != nil || len(rows) == 0 {
		shared.WriteJSONError(w, "tugas tidak ditemukan", http.StatusNotFound)
		return
	}
	t := rows[0]

	isActive, _ := t["is_active"].(bool)
	if !isActive {
		shared.WriteJSONError(w, "tugas sudah tidak aktif", http.StatusBadRequest)
		return
	}
	famID, _ := t["family_id"].(string)
	if claims.FamilyID != "" && famID != "" && famID != claims.FamilyID {
		shared.WriteJSONError(w, "akses ditolak", http.StatusForbidden)
		return
	}
	scope, _ := t["target_scope"].(string)
	targetUID, _ := t["target_user_uid"].(string)
	if scope == "USER" && targetUID != uid {
		shared.WriteJSONError(w, "tugas ini bukan untuk akun Anda", http.StatusForbidden)
		return
	}

	cfg := map[string]any{}
	if existingCfg, ok := t["config"].(map[string]any); ok && existingCfg != nil {
		for k, v := range existingCfg {
			cfg[k] = v
		}
	}
	allowDefer, _ := cfg["allow_defer_to_tomorrow"].(bool)
	if !allowDefer {
		shared.WriteJSONError(w, "tugas ini tidak dapat dipindahkan ke besok oleh anggota", http.StatusBadRequest)
		return
	}

	subRaw, _ := a.client.Get(ctx, "odyssey_task_submissions", fmt.Sprintf("task_id=eq.%d&user_uid=eq.%s&select=id&limit=1", taskID, uid))
	if len(subRaw) > 2 && strings.TrimSpace(string(subRaw)) != "[]" {
		shared.WriteJSONError(w, "tugas sudah memiliki submission sehingga tidak dapat dipindahkan", http.StatusBadRequest)
		return
	}

	origDate, _ := t["active_date"].(string)
	if len(origDate) >= 10 {
		origDate = origDate[:10]
	}
	parsedDate, err := time.Parse("2006-01-02", origDate)
	if err != nil {
		shared.WriteJSONError(w, "tanggal tugas tidak valid", http.StatusInternalServerError)
		return
	}
	nextDate := parsedDate.AddDate(0, 0, 1).Format("2006-01-02")

	maxParams := fmt.Sprintf("family_id=eq.%s&active_date=eq.%s&is_active=eq.true&select=step_order&order=step_order.desc&limit=1", famID, nextDate)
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

	nowStr := time.Now().UTC().Format(time.RFC3339)
	cfg["allow_defer_to_tomorrow"] = false
	cfg["deferred_from_date"] = origDate
	cfg["deferred_by_uid"] = uid
	cfg["deferred_at"] = nowStr

	patch := map[string]any{
		"active_date": nextDate,
		"step_order":  nextStep,
		"config":      cfg,
	}
	if _, err := a.client.Mutate(ctx, http.MethodPatch, "odyssey_tasks", patch, fmt.Sprintf("id=eq.%d", taskID)); err != nil {
		shared.WriteJSONError(w, "gagal memindahkan tugas ke besok: "+err.Error(), http.StatusInternalServerError)
		return
	}

	shared.WriteJSON(w, http.StatusOK, map[string]any{
		"success":            true,
		"task_id":            taskID,
		"active_date":        nextDate,
		"deferred_from_date": origDate,
		"step_order":         nextStep,
		"deferred_at":        nowStr,
	})
}

func (a *API) Handler(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	if r.Method == http.MethodGet && path == "/api/tasks/today" {
		a.HandleGetToday(w, r)
		return
	}
	if r.Method == http.MethodPost && path == "/api/tasks/endorsement-consent" {
		a.HandleSetEndorsementConsent(w, r)
		return
	}
	if r.Method == http.MethodPost && path == "/api/tasks/upload" {
		a.HandleUploadProof(w, r)
		return
	}
	if r.Method == http.MethodPost && strings.HasPrefix(path, "/api/tasks/") && strings.HasSuffix(path, "/defer") {
		taskIDStr := strings.TrimSuffix(strings.TrimPrefix(path, "/api/tasks/"), "/defer")
		if taskID, err := strconv.ParseInt(taskIDStr, 10, 64); err == nil && taskID > 0 {
			a.HandleDeferTask(w, r, taskID)
			return
		}
		shared.WriteJSONError(w, "invalid task id", http.StatusBadRequest)
		return
	}
	if r.Method == http.MethodPost && strings.HasPrefix(path, "/api/tasks/") && strings.HasSuffix(path, "/submit") {
		a.HandleSubmit(w, r)
		return
	}
	if r.Method == http.MethodGet && strings.HasPrefix(path, "/api/tasks/") {
		taskIDStr := strings.TrimPrefix(path, "/api/tasks/")
		if taskID, err := strconv.ParseInt(taskIDStr, 10, 64); err == nil && taskID > 0 {
			a.HandleGetTask(w, r, taskID)
			return
		}
	}
	http.NotFound(w, r)
}
