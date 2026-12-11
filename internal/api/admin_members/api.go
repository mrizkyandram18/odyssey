package admin_members

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"odyssey/pkg/auth"
	"odyssey/pkg/db"
	"odyssey/pkg/payout"
	"odyssey/pkg/shared"
)

type API struct {
	client db.SupabaseClient
	hasher auth.PasswordHasher
}

func NewAPI(client db.SupabaseClient) *API {
	return &API{
		client: client,
		hasher: auth.NewBcryptHasher(),
	}
}

type MemberView struct {
	UID                        string     `json:"uid"`
	FamilyID                   string     `json:"family_id"`
	ExplorerName               string     `json:"explorer_name"`
	Username                   string     `json:"username"`
	Role                       string     `json:"role"`
	IsActive                   bool       `json:"is_active"`
	IncomeStatus               string     `json:"income_status"`
	Level                      int        `json:"level"`
	XP                         int64      `json:"xp"`
	Coins                      int64      `json:"coins"`
	MonthlyCoinTarget          *int       `json:"monthly_coin_target,omitempty"`
	MonthlyEarningCap          *int       `json:"monthly_earning_cap,omitempty"`
	WalletBalanceCap           *int       `json:"wallet_balance_cap,omitempty"`
	PendingReservedCoins       int        `json:"pending_reserved_coins"`
	PendingClaimsCoins         int        `json:"pending_claims_coins"`
	WalletHeadroom             *int       `json:"wallet_headroom,omitempty"`
	BaseEarningCap             *int       `json:"base_earning_cap,omitempty"`
	MonthlyAdjustment          int        `json:"monthly_adjustment"`
	EffectiveEarningCap        *int       `json:"effective_earning_cap,omitempty"`
	EarnedThisPeriod           int        `json:"earned_this_period,omitempty"`
	EarningStatus              string     `json:"earning_status,omitempty"`
	EarningLocked              bool       `json:"earning_locked"`
	BlockedAt                  *time.Time `json:"blocked_at,omitempty"`
	BlockedBy                  *string    `json:"blocked_by,omitempty"`
	BlockReason                *string    `json:"block_reason,omitempty"`
	CurrentCycleStart          string     `json:"current_cycle_start,omitempty"`
	CurrentCycleEnd            string     `json:"current_cycle_end,omitempty"`
	LastCompletedAt            *time.Time `json:"last_completed_at,omitempty"`
	LastCompletedDate          *string    `json:"last_completed_date,omitempty"`
	CompletedTasksCurrentCycle int        `json:"completed_tasks_current_cycle"`
	InactiveDays               *int       `json:"inactive_days,omitempty"`
	HasCurrentCycleActivity    bool       `json:"has_current_cycle_activity"`
	InactivityStatus           string     `json:"inactivity_status"`
	PayoutFrequency            string     `json:"payout_frequency,omitempty"`
	MinimumWithdrawalCoins     *int       `json:"minimum_withdrawal_coins,omitempty"`
	PayoutConfigSource         string     `json:"payout_config_source,omitempty"`
	AvatarFrame                string     `json:"avatar_frame,omitempty"`
	AvatarEffect               string     `json:"avatar_effect,omitempty"`
	CreatedAt                  time.Time  `json:"created_at"`
}

type CreateMemberRequest struct {
	Username               string  `json:"username"`
	Password               string  `json:"password"`
	ExplorerName           string  `json:"explorer_name"`
	Role                   string  `json:"role,omitempty"`
	IncomeStatus           *string `json:"income_status,omitempty"`
	MonthlyCoinTarget      *int    `json:"monthly_coin_target,omitempty"`
	MonthlyEarningCap      *int    `json:"monthly_earning_cap,omitempty"`
	WalletBalanceCap       *int    `json:"wallet_balance_cap,omitempty"`
	ClearWalletBalanceCap  *bool   `json:"clear_wallet_balance_cap,omitempty"`
	PayoutFrequency        *string `json:"payout_frequency,omitempty"`
	MinimumWithdrawalCoins *int    `json:"minimum_withdrawal_coins,omitempty"`
	PayoutWeekday          *int    `json:"payout_weekday,omitempty"`
	PayoutMonthStartDay    *int    `json:"payout_month_start_day,omitempty"`
	PayoutMonthEndDay      *int    `json:"payout_month_end_day,omitempty"`
}

type UpdateMemberRequest struct {
	ExplorerName           *string `json:"explorer_name,omitempty"`
	Role                   *string `json:"role,omitempty"`
	IncomeStatus           *string `json:"income_status,omitempty"`
	Reason                 *string `json:"reason,omitempty"`
	IsActive               *bool   `json:"is_active,omitempty"`
	Password               *string `json:"password,omitempty"`
	ResetDevice            *bool   `json:"reset_device,omitempty"`
	MonthlyCoinTarget      *int    `json:"monthly_coin_target,omitempty"`
	MonthlyEarningCap      *int    `json:"monthly_earning_cap,omitempty"`
	WalletBalanceCap       *int    `json:"wallet_balance_cap,omitempty"`
	ClearWalletBalanceCap  *bool   `json:"clear_wallet_balance_cap,omitempty"`
	PayoutFrequency        *string `json:"payout_frequency,omitempty"`
	MinimumWithdrawalCoins *int    `json:"minimum_withdrawal_coins,omitempty"`
	PayoutWeekday          *int    `json:"payout_weekday,omitempty"`
	PayoutMonthStartDay    *int    `json:"payout_month_start_day,omitempty"`
	PayoutMonthEndDay      *int    `json:"payout_month_end_day,omitempty"`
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

var usernameRegex = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

func generateID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s_%d_%s", prefix, time.Now().Unix(), hex.EncodeToString(b))
}

func getDefaultMonthlyTarget(ctx context.Context, client db.SupabaseClient) int {
	raw, err := client.Get(ctx, "odyssey_system_config", "key=eq.default_monthly_coin_target&select=value")
	if err == nil && len(raw) > 0 {
		var rows []struct {
			Value string `json:"value"`
		}
		if err := json.Unmarshal(raw, &rows); err == nil && len(rows) > 0 {
			var n int
			if _, err := fmt.Sscanf(rows[0].Value, "%d", &n); err == nil && n >= 0 && n <= 10000 {
				return n
			}
		}
	}
	return shared.DefaultMonthlyCoinTarget
}

func getDefaultMonthlyEarningCap(ctx context.Context, client db.SupabaseClient) int {
	raw, err := client.Get(ctx, "odyssey_system_config", "key=eq.default_monthly_earning_cap&select=value")
	if err == nil && len(raw) > 0 {
		var rows []struct {
			Value string `json:"value"`
		}
		if err := json.Unmarshal(raw, &rows); err == nil && len(rows) > 0 {
			var n int
			if _, err := fmt.Sscanf(strings.TrimSpace(rows[0].Value), "%d", &n); err == nil && n >= 0 {
				return n
			}
		}
	}
	// Return -1 to indicate unconfigured state (never silently default to 0 = unlimited)
	return -1
}

func resolveEarningCap(ctx context.Context, client db.SupabaseClient, profileCap *int) (eff int, isLimited bool) {
	if profileCap != nil {
		return *profileCap, *profileCap > 0
	}
	def := getDefaultMonthlyEarningCap(ctx, client)
	if def < 0 {
		return -1, false
	}
	return def, def > 0
}

// getCapBonusConfig hoists the level-bonus map and ceiling clamp used by the
// effective earning cap, so list endpoints avoid per-member Supabase reads.
// Math mirrors family_tasks.getEffectiveEarningCap and SQL odyssey_get_effective_earning_cap.
func getCapBonusConfig(ctx context.Context, client db.SupabaseClient) (bonusValue string, ceiling int) {
	ceiling = -1
	if raw, err := client.Get(ctx, "odyssey_system_config", "key=eq.level_cap_bonus&select=value"); err == nil && len(raw) > 0 {
		var rows []struct {
			Value string `json:"value"`
		}
		if err := json.Unmarshal(raw, &rows); err == nil && len(rows) > 0 {
			bonusValue = strings.TrimSpace(rows[0].Value)
		}
	}
	if raw, err := client.Get(ctx, "odyssey_system_config", "key=eq.max_monthly_earning_cap_ceiling&select=value"); err == nil && len(raw) > 0 {
		var rows []struct {
			Value string `json:"value"`
		}
		if err := json.Unmarshal(raw, &rows); err == nil && len(rows) > 0 {
			if v, err := strconv.Atoi(strings.TrimSpace(rows[0].Value)); err == nil && v > 0 {
				ceiling = v
			}
		}
	}
	return
}

// applyCapBonusCeiling resolves the effective cap for a member.
// Non-negotiable financial invariant: the administrator-authorized cap is the
// absolute limit. Level bonuses and derived formulas must NEVER increase the cap
// above the authorized amount. 0 = unlimited, <0 = unconfigured.
func applyCapBonusCeiling(baseCap, userLevel int, bonusValue string, ceiling int) int {
	if baseCap < 0 {
		return -1
	}
	if baseCap == 0 {
		return 0
	}
	return baseCap
}

func earningStatus(cap, earned int) (status string, locked bool) {
	if cap < 0 {
		return "CONFIG_ERROR", false
	}
	if cap == 0 {
		return "HALTED", true
	}
	if earned >= cap {
		return "HALTED", true
	}
	return "ACTIVE", false
}

func getAutoBlockThreshold(ctx context.Context, client db.SupabaseClient) int {
	for _, key := range []string{"auto_block_inactivity_days", "AUTO_BLOCK_INACTIVITY_DAYS"} {
		raw, err := client.Get(ctx, "odyssey_system_config", fmt.Sprintf("key=eq.%s&select=value", key))
		if err == nil && len(raw) > 0 {
			var rows []struct {
				Value string `json:"value"`
			}
			if err := json.Unmarshal(raw, &rows); err == nil && len(rows) > 0 {
				v := strings.TrimSpace(rows[0].Value)
				if v != "" {
					var n int
					if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
						if n <= 0 {
							return 0
						}
						if n > 365 {
							return shared.DefaultAutoBlockInactivityDays
						}
						return n
					}
				}
			}
		}
	}
	return shared.DefaultAutoBlockInactivityDays
}

func upsertPayoutConfig(ctx context.Context, client db.SupabaseClient, uid string, freq *string, min *int, wd *int, ms *int, me *int) error {
	// Resolve effective values: use provided or system defaults for required fields
	effFreq := payout.DefaultFrequency
	if freq != nil && payout.IsValidFrequency(*freq) {
		effFreq = payout.NormalizeFrequency(*freq)
	} else if freq != nil {
		return fmt.Errorf("invalid frequency")
	} else {
		// If freq not provided, try to keep existing or use default
		if existing, err := client.Get(ctx, "odyssey_user_payout_config", "user_uid=eq."+uid+"&select=payout_frequency"); err == nil && len(existing) > 2 {
			var rows []struct {
				PayoutFrequency string `json:"payout_frequency"`
			}
			if err := json.Unmarshal(existing, &rows); err == nil && len(rows) > 0 && payout.IsValidFrequency(rows[0].PayoutFrequency) {
				effFreq = payout.NormalizeFrequency(rows[0].PayoutFrequency)
			}
		}
	}
	effMin := payout.DefaultMinimumWithdrawal
	if min != nil {
		effMin = *min
	} else {
		// try existing
		if existing, err := client.Get(ctx, "odyssey_user_payout_config", "user_uid=eq."+uid+"&select=minimum_withdrawal_coins"); err == nil && len(existing) > 2 {
			var rows []struct {
				Minimum int `json:"minimum_withdrawal_coins"`
			}
			if err := json.Unmarshal(existing, &rows); err == nil && len(rows) > 0 && rows[0].Minimum > 0 {
				effMin = rows[0].Minimum
			}
		} else {
			// system default
			effMin = payout.GetSystemMinimumWithdrawal(ctx, client)
		}
	}
	// For monthly, ensure start/end present if freq is monthly
	payload := map[string]any{
		"user_uid":                 uid,
		"payout_frequency":         string(effFreq),
		"minimum_withdrawal_coins": effMin,
		"enabled":                  true,
		"updated_at":               time.Now().UTC().Format(time.RFC3339),
	}
	// Weekday
	if effFreq == payout.FrequencyWeekly {
		effWd := payout.DefaultWeeklyWeekday
		if wd != nil {
			effWd = *wd
		} else {
			if existing, err := client.Get(ctx, "odyssey_user_payout_config", "user_uid=eq."+uid+"&select=payout_weekday"); err == nil && len(existing) > 2 {
				var rows []struct {
					Wd *int `json:"payout_weekday"`
				}
				if err := json.Unmarshal(existing, &rows); err == nil && len(rows) > 0 && rows[0].Wd != nil {
					effWd = *rows[0].Wd
				}
			} else {
				// try system default weekday
				if raw, err := client.Get(ctx, "odyssey_system_config", "key=eq.default_payout_weekday&select=value"); err == nil {
					var r2 []struct{ Value string `json:"value"` }
					if err := json.Unmarshal(raw, &r2); err == nil && len(r2) > 0 {
						if v, err := strconv.Atoi(strings.TrimSpace(r2[0].Value)); err == nil && v >= 0 && v <= 6 {
							effWd = v
						}
					}
				}
			}
		}
		payload["payout_weekday"] = effWd
	} else if wd != nil {
		payload["payout_weekday"] = *wd
	}
	// Monthly window
	if effFreq == payout.FrequencyMonthly {
		effMs := 24
		effMe := 26
		if ms != nil {
			effMs = *ms
		} else {
			if raw, err := client.Get(ctx, "odyssey_system_config", "key=eq.redemption_start_day&select=value"); err == nil {
				var r2 []struct{ Value string `json:"value"` }
				if err := json.Unmarshal(raw, &r2); err == nil && len(r2) > 0 {
					if v, err := strconv.Atoi(strings.TrimSpace(r2[0].Value)); err == nil {
						effMs = v
					}
				}
			}
		}
		if me != nil {
			effMe = *me
		} else {
			if raw, err := client.Get(ctx, "odyssey_system_config", "key=eq.redemption_end_day&select=value"); err == nil {
				var r2 []struct{ Value string `json:"value"` }
				if err := json.Unmarshal(raw, &r2); err == nil && len(r2) > 0 {
					if v, err := strconv.Atoi(strings.TrimSpace(r2[0].Value)); err == nil {
						effMe = v
					}
				}
			}
		}
		if ms != nil || me != nil || true {
			payload["payout_month_start_day"] = effMs
			payload["payout_month_end_day"] = effMe
		}
	} else {
		if ms != nil {
			payload["payout_month_start_day"] = *ms
		}
		if me != nil {
			payload["payout_month_end_day"] = *me
		}
	}
	_, err := client.MutateAtomic(ctx, http.MethodPost, "odyssey_user_payout_config", payload, "", "resolution=merge-duplicates")
	if err != nil {
		_, err = client.Mutate(ctx, http.MethodPatch, "odyssey_user_payout_config", payload, "user_uid=eq."+uid)
		if err != nil {
			// try plain insert
			_, err = client.Mutate(ctx, http.MethodPost, "odyssey_user_payout_config", payload, "")
		}
	}
	return err
}

func getEarnedThisPeriod(ctx context.Context, client db.SupabaseClient, uids []string) map[string]int {
	if len(uids) == 0 {
		return map[string]int{}
	}
	tz := shared.LoadConfig().Timezone
	if tz == "" {
		tz = shared.DefaultTimezone
	}
	if raw, err := client.Get(ctx, "odyssey_system_config", "key=eq.timezone&select=value"); err == nil && len(raw) > 0 {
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
	// Calendar month: 1 → last day (earning cap), not target_earning 1-24
	lastDay := time.Date(nowInTz.Year(), nowInTz.Month()+1, 0, 0, 0, 0, 0, loc).Day()
	periodStart := time.Date(nowInTz.Year(), nowInTz.Month(), 1, 0, 0, 0, 0, loc).UTC().Format(time.RFC3339)
	periodEnd := time.Date(nowInTz.Year(), nowInTz.Month(), lastDay+1, 0, 0, 0, 0, loc).UTC().Format(time.RFC3339)
	params := fmt.Sprintf("user_uid=in.(%s)&type=eq.TASK_REWARD&created_at=gte.%s&created_at=lt.%s&select=user_uid,amount", strings.Join(uids, ","), periodStart, periodEnd)
	raw, err := client.Get(ctx, "odyssey_coin_transactions", params)
	if err != nil || len(raw) == 0 {
		return map[string]int{}
	}
	var rows []struct {
		UserUID string `json:"user_uid"`
		Amount  int    `json:"amount"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return map[string]int{}
	}
	m := make(map[string]int, len(uids))
	for _, r := range rows {
		m[r.UserUID] += r.Amount
	}
	return m
}

type inactivityInfo struct {
	LastCompletedAt   *time.Time
	LastCompletedDate *string
	Count             int
	InactiveDays      *int
	HasActivity       bool
	Status            string
	CurrentCycleStart string
	CurrentCycleEnd   string
}

func resolveTimezone(ctx context.Context, client db.SupabaseClient) (string, *time.Location) {
	tz := shared.LoadConfig().Timezone
	if tz == "" {
		tz = shared.DefaultTimezone
	}
	if raw, err := client.Get(ctx, "odyssey_system_config", "key=eq.timezone&select=value"); err == nil && len(raw) > 0 {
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
		tz = shared.DefaultTimezone
	}
	return tz, loc
}

func getEarnedThisPeriodWithLoc(ctx context.Context, client db.SupabaseClient, uids []string, loc *time.Location, startDay, endDay int) map[string]int {
	if len(uids) == 0 {
		return map[string]int{}
	}
	nowInTz := time.Now().In(loc)
	periodStart := time.Date(nowInTz.Year(), nowInTz.Month(), startDay, 0, 0, 0, 0, loc).UTC().Format(time.RFC3339)
	periodEnd := time.Date(nowInTz.Year(), nowInTz.Month(), endDay+1, 0, 0, 0, 0, loc).UTC().Format(time.RFC3339)
	params := fmt.Sprintf("user_uid=in.(%s)&type=eq.TASK_REWARD&created_at=gte.%s&created_at=lt.%s&select=user_uid,amount", strings.Join(uids, ","), periodStart, periodEnd)
	raw, err := client.Get(ctx, "odyssey_coin_transactions", params)
	if err != nil || len(raw) == 0 {
		return map[string]int{}
	}
	var rows []struct {
		UserUID string `json:"user_uid"`
		Amount  int    `json:"amount"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return map[string]int{}
	}
	m := make(map[string]int, len(uids))
	for _, r := range rows {
		m[r.UserUID] += r.Amount
	}
	return m
}

func getInactivityTrackingWithBounds(ctx context.Context, client db.SupabaseClient, uids []string, isActiveMap map[string]bool, periodStart, periodEnd time.Time, loc *time.Location, today time.Time, periodStartStr, periodEndStr string, threshold int) map[string]inactivityInfo {
	result := make(map[string]inactivityInfo, len(uids))
	if len(uids) == 0 {
		return result
	}
	if threshold < 0 {
		threshold = shared.DefaultAutoBlockInactivityDays
	}
	for _, uid := range uids {
		result[uid] = inactivityInfo{
			CurrentCycleStart: periodStartStr,
			CurrentCycleEnd:   periodEndStr,
		}
	}
	params := fmt.Sprintf("user_uid=in.(%s)&status=eq.APPROVED&select=user_uid,created_at,reviewed_at", strings.Join(uids, ","))
	raw, err := client.Get(ctx, "odyssey_task_submissions", params)
	if err != nil || len(raw) == 0 || string(raw) == "[]" {
		for uid, info := range result {
			if !isActiveMap[uid] {
				info.Status = "BLOCKED"
			} else {
				info.Status = "NO_ACTIVITY_THIS_CYCLE"
			}
			result[uid] = info
		}
		return result
	}
	var rows []struct {
		UserUID    string  `json:"user_uid"`
		CreatedAt  string  `json:"created_at"`
		ReviewedAt *string `json:"reviewed_at"`
	}
	_ = json.Unmarshal(raw, &rows)
	tmp := make(map[string][]time.Time)
	countMap := make(map[string]int)
	lastMap := make(map[string]time.Time)
	for _, r := range rows {
		tsStr := r.CreatedAt
		if r.ReviewedAt != nil && strings.TrimSpace(*r.ReviewedAt) != "" {
			tsStr = *r.ReviewedAt
		}
		var t time.Time
		var err error
		t, err = time.Parse(time.RFC3339, tsStr)
		if err != nil {
			t, err = time.Parse("2006-01-02T15:04:05", tsStr)
			if err != nil {
				continue
			}
		}
		localDateStr := t.In(loc).Format("2006-01-02")
		localDate, _ := time.ParseInLocation("2006-01-02", localDateStr, loc)
		psStr := periodStart.Format("2006-01-02")
		peStr := periodEnd.Format("2006-01-02")
		ps, _ := time.ParseInLocation("2006-01-02", psStr, loc)
		pe, _ := time.ParseInLocation("2006-01-02", peStr, loc)
		if localDate.Before(ps) || !localDate.Before(pe) {
			continue
		}
		tmp[r.UserUID] = append(tmp[r.UserUID], t)
		countMap[r.UserUID]++
		if existing, ok := lastMap[r.UserUID]; !ok || t.After(existing) {
			lastMap[r.UserUID] = t
		}
	}
	todayDateStr := today.Format("2006-01-02")
	todayDate, _ := time.ParseInLocation("2006-01-02", todayDateStr, loc)
	for uid, info := range result {
		if !isActiveMap[uid] {
			info.Status = "BLOCKED"
			result[uid] = info
			continue
		}
		last, ok := lastMap[uid]
		if !ok {
			info.Status = "NO_ACTIVITY_THIS_CYCLE"
			info.HasActivity = false
			info.Count = 0
			result[uid] = info
			continue
		}
		info.HasActivity = true
		info.Count = countMap[uid]
		cpy := last
		info.LastCompletedAt = &cpy
		ldStr := last.In(loc).Format("2006-01-02")
		info.LastCompletedDate = &ldStr
		lastDateStr := last.In(loc).Format("2006-01-02")
		lastDate, _ := time.ParseInLocation("2006-01-02", lastDateStr, loc)
		days := int(todayDate.Sub(lastDate) / (24 * time.Hour))
		if days < 0 {
			days = 0
		}
		d := days
		info.InactiveDays = &d
		if threshold != 0 && days >= threshold {
			info.Status = "INACTIVE"
		} else {
			info.Status = "ACTIVE"
		}
		result[uid] = info
	}
	return result
}

func (a *API) HandleListMembers(w http.ResponseWriter, r *http.Request) {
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

	// 1. Fetch user profiles strictly scoped to admin's family with deterministic pagination.
	// Deleted members (is_active=false AND login credential revoked) are excluded
	// here using the same discriminator as HandleDeleteMember; ordinary blocked
	// members (credential still present) remain visible. The exclusion is applied
	// in the DB query BEFORE limit/offset so pagination stays exact.
	// Step 1a: lightweight family UID + active flags (bounded by family size).
	famParams := fmt.Sprintf("family_id=eq.%s&select=uid,is_active", familyID)
	famRaw, err := a.client.Get(ctx, "odyssey_user_profiles", famParams)
	if err != nil {
		shared.WriteJSONError(w, "gagal mengambil daftar anggota: "+err.Error(), http.StatusInternalServerError)
		return
	}
	var famRows []struct {
		UID      string `json:"uid"`
		IsActive bool   `json:"is_active"`
	}
	_ = json.Unmarshal(famRaw, &famRows)
	if len(famRows) == 0 {
		shared.WriteJSON(w, http.StatusOK, shared.PaginatedResponse[MemberView]{
			Items: []MemberView{},
			Pagination: shared.PaginationMeta{
				Page:    page,
				Limit:   limit,
				Total:   0,
				HasNext: false,
			},
		})
		return
	}
	famUIDs := make([]string, len(famRows))
	inactiveSet := make(map[string]bool, len(famRows))
	for i, f := range famRows {
		famUIDs[i] = f.UID
		if !f.IsActive {
			inactiveSet[f.UID] = true
		}
	}
	// Step 1b: credential presence for family UIDs only (password_hash on profiles SOT).
	credParams := fmt.Sprintf("uid=in.(%s)&select=uid,password_hash", strings.Join(famUIDs, ","))
	credRaw, _ := a.client.Get(ctx, "odyssey_user_profiles", credParams)
	var credRows []struct {
		UID          string  `json:"uid"`
		PasswordHash *string `json:"password_hash"`
	}
	_ = json.Unmarshal(credRaw, &credRows)
	for _, c := range credRows {
		if c.PasswordHash != nil && strings.TrimSpace(*c.PasswordHash) != "" {
			delete(inactiveSet, c.UID)
		}
	}
	// Remaining inactiveSet = deleted members (inactive + no credential).
	excludeClause := ""
	if len(inactiveSet) > 0 {
		excluded := make([]string, 0, len(inactiveSet))
		for uid := range inactiveSet {
			excluded = append(excluded, uid)
		}
		excludeClause = fmt.Sprintf("&uid=not.in.(%s)", strings.Join(excluded, ","))
	}
	// Step 1c: paginated page with deleted members excluded at DB level.
	profParams := fmt.Sprintf("family_id=eq.%s%s&order=created_at.desc,uid.desc&limit=%d&offset=%d", familyID, excludeClause, limit, offset)

	profRaw, err := a.client.Get(ctx, "odyssey_user_profiles", profParams)
	if err != nil {
		shared.WriteJSONError(w, "gagal mengambil daftar anggota: "+err.Error(), http.StatusInternalServerError)
		return
	}

	type ProfRow struct {
		UID               string     `json:"uid"`
		Username          string     `json:"username"`
		FamilyID          string     `json:"family_id"`
		ExplorerName      string     `json:"explorer_name"`
		Role              string     `json:"role"`
		IsActive          bool       `json:"is_active"`
		IncomeStatus      string     `json:"income_status"`
		Level             int        `json:"level"`
		XP                int64      `json:"xp"`
		Coins             int64      `json:"coins"`
		MonthlyCoinTarget *int       `json:"monthly_coin_target"`
		MonthlyEarningCap *int       `json:"monthly_earning_cap"`
		WalletBalanceCap  *int       `json:"wallet_balance_cap"`
		BlockedAt         *time.Time `json:"blocked_at"`
		BlockedBy         *string    `json:"blocked_by"`
		BlockReason       *string    `json:"block_reason"`
		AvatarFrame       string     `json:"avatar_frame"`
		AvatarEffect      string     `json:"equipped_explorer_effect"`
		CreatedAt         time.Time  `json:"created_at"`
	}
	var profs []ProfRow
	_ = json.Unmarshal(profRaw, &profs)

	if len(profs) == 0 {
		shared.WriteJSON(w, http.StatusOK, shared.PaginatedResponse[MemberView]{
			Items: []MemberView{},
			Pagination: shared.PaginationMeta{
				Page:    page,
				Limit:   limit,
				Total:   0,
				HasNext: false,
			},
		})
		return
	}

	// 2. Username comes from the profile row itself (profiles.username SOT).
	uids := make([]string, len(profs))
	for i, p := range profs {
		uids[i] = p.UID
	}
	userMap := make(map[string]string, len(profs))
	for _, p := range profs {
		userMap[p.UID] = p.Username
	}

	// Hoist system config reads to avoid duplicate Supabase calls per member
	_, loc := resolveTimezone(ctx, a.client)
	// Earning cap uses calendar month (1 → last day), not 1-24 target period
	nowForCap := time.Now().In(loc)
	capLastDay := time.Date(nowForCap.Year(), nowForCap.Month()+1, 0, 0, 0, 0, 0, loc).Day()
	earnedMap := getEarnedThisPeriodWithLoc(ctx, a.client, uids, loc, 1, capLastDay)
	defaultTarget := getDefaultMonthlyTarget(ctx, a.client)
	// Hoisted once: level-bonus map + ceiling for the effective cap (no per-member reads).
	_, capCeiling := getCapBonusConfig(ctx, a.client)
	// Inactivity tracking (read-only, cycle-aware) — reuse hoisted loc/days
	isActiveMap := make(map[string]bool, len(profs))
	for _, p := range profs {
		isActiveMap[p.UID] = p.IsActive
	}
	nowInTz := time.Now().In(loc)
	// Activity/earning cycle = full calendar month (092 reward window), same as cap math above.
	cycleLastDay := time.Date(nowInTz.Year(), nowInTz.Month()+1, 0, 0, 0, 0, 0, loc).Day()
	periodStart := time.Date(nowInTz.Year(), nowInTz.Month(), 1, 0, 0, 0, 0, loc)
	periodEnd := time.Date(nowInTz.Year(), nowInTz.Month(), cycleLastDay+1, 0, 0, 0, 0, loc)
	periodStartStr := periodStart.Format("2006-01-02")
	periodEndStr := periodEnd.AddDate(0, 0, -1).Format("2006-01-02")
	today := nowInTz
	threshold := getAutoBlockThreshold(ctx, a.client)
	trackingMap := getInactivityTrackingWithBounds(ctx, a.client, uids, isActiveMap, periodStart, periodEnd, loc, today, periodStartStr, periodEndStr, threshold)
	payoutMap, _ := payout.GetEffectivePayoutConfigs(ctx, a.client, uids, time.Now())

	// Batch monthly adjustments for current period (Asia/Jakarta)
	adjMap := make(map[string]int, len(uids))
	adjParams := fmt.Sprintf("user_uid=in.(%s)&period_year=eq.%d&period_month=eq.%d&select=user_uid,deduction_amount", strings.Join(uids, ","), nowInTz.Year(), int(nowInTz.Month()))
	if adjRaw, err := a.client.Get(ctx, "odyssey_member_monthly_adjustments", adjParams); err == nil && len(adjRaw) > 0 {
		var adjRows []struct {
			UserUID         string `json:"user_uid"`
			DeductionAmount int    `json:"deduction_amount"`
		}
		if err := json.Unmarshal(adjRaw, &adjRows); err == nil {
			for _, r := range adjRows {
				adjMap[r.UserUID] = r.DeductionAmount
			}
		}
	}

	// Batch pending reserved coins across ALL periods per user
	pendingReservedMap := make(map[string]int, len(uids))
	pendParams := fmt.Sprintf("user_uid=in.(%s)&status=eq.PENDING&reserved_coins=gt.0&select=user_uid,reserved_coins", strings.Join(uids, ","))
	if pendRaw, err := a.client.Get(ctx, "odyssey_task_submissions", pendParams); err == nil && len(pendRaw) > 0 {
		var pendRows []struct {
			UserUID       string `json:"user_uid"`
			ReservedCoins int    `json:"reserved_coins"`
		}
		if err := json.Unmarshal(pendRaw, &pendRows); err == nil {
			for _, r := range pendRows {
				pendingReservedMap[r.UserUID] += r.ReservedCoins
			}
		}
	}

	// Batch pending claims across users
	pendingClaimsMap := make(map[string]int, len(uids))
	claimParams := fmt.Sprintf("user_uid=in.(%s)&status=eq.PENDING&select=user_uid,coins_redeemed", strings.Join(uids, ","))
	if claimRaw, err := a.client.Get(ctx, "odyssey_claims", claimParams); err == nil && len(claimRaw) > 0 {
		var claimRows []struct {
			UserUID       string `json:"user_uid"`
			CoinsRedeemed int    `json:"coins_redeemed"`
		}
		if err := json.Unmarshal(claimRaw, &claimRows); err == nil {
			for _, r := range claimRows {
				if r.CoinsRedeemed > 0 {
					pendingClaimsMap[r.UserUID] += r.CoinsRedeemed
				}
			}
		}
	}

	items := make([]MemberView, len(profs))
	for i, p := range profs {
		username := userMap[p.UID]
		if username == "" {
			username = p.UID
		}
		tgt := p.MonthlyCoinTarget
		if tgt == nil && p.Role == "MEMBER" {
			q := defaultTarget
			tgt = &q
		}
		earned := earnedMap[p.UID]
		tr := trackingMap[p.UID]
		pc := payoutMap[p.UID]
		minVal := pc.MinimumWithdrawalCoins
		pcMin := &minVal

		incomeStatus := strings.ToUpper(strings.TrimSpace(p.IncomeStatus))
		if incomeStatus == "" {
			incomeStatus = "NOT_CONFIGURED"
		}

		var effCap int
		if p.Role != "MEMBER" || incomeStatus != "CONFIGURED" || p.MonthlyEarningCap == nil || *p.MonthlyEarningCap <= 0 {
			effCap = 0
		} else {
			base := *p.MonthlyEarningCap
			if capCeiling > 0 && base > capCeiling {
				base = capCeiling
			}
			adj := adjMap[p.UID]
			effCap = base - adj
			if effCap < 0 {
				effCap = 0
			}
		}
		eStatus, eLocked := earningStatus(effCap, earned)
		pendRes := pendingReservedMap[p.UID]
		pendClaims := pendingClaimsMap[p.UID]
		var walletCapPtr *int
		var walletHeadroomPtr *int
		if p.Role == "MEMBER" && p.WalletBalanceCap != nil && *p.WalletBalanceCap > 0 {
			wc := *p.WalletBalanceCap
			walletCapPtr = &wc
			hr := wc - int(p.Coins) - pendRes - pendClaims
			if hr < 0 {
				hr = 0
			}
			walletHeadroomPtr = &hr
		}

		items[i] = MemberView{
			UID:                        p.UID,
			FamilyID:                   p.FamilyID,
			ExplorerName:               p.ExplorerName,
			Username:                   username,
			Role:                       p.Role,
			IsActive:                   p.IsActive,
			IncomeStatus:               incomeStatus,
			Level:                      p.Level,
			XP:                         p.XP,
			Coins:                      p.Coins,
			MonthlyCoinTarget:          tgt,
			MonthlyEarningCap:          p.MonthlyEarningCap,
			WalletBalanceCap:           walletCapPtr,
			PendingReservedCoins:       pendRes,
			PendingClaimsCoins:         pendClaims,
			WalletHeadroom:             walletHeadroomPtr,
			BaseEarningCap:             p.MonthlyEarningCap,
			MonthlyAdjustment:          adjMap[p.UID],
			EffectiveEarningCap:        &effCap,
			EarnedThisPeriod:           earned,
			EarningStatus:              eStatus,
			EarningLocked:              eLocked,
			BlockedAt:                  p.BlockedAt,
			BlockedBy:                  p.BlockedBy,
			BlockReason:                p.BlockReason,
			CurrentCycleStart:          tr.CurrentCycleStart,
			CurrentCycleEnd:            tr.CurrentCycleEnd,
			LastCompletedAt:            tr.LastCompletedAt,
			LastCompletedDate:          tr.LastCompletedDate,
			CompletedTasksCurrentCycle: tr.Count,
			InactiveDays:               tr.InactiveDays,
			HasCurrentCycleActivity:    tr.HasActivity,
			InactivityStatus:           tr.Status,
			PayoutFrequency:            string(pc.Frequency),
			MinimumWithdrawalCoins:     pcMin,
			PayoutConfigSource:         pc.Source,
			AvatarFrame:                p.AvatarFrame,
			AvatarEffect:               p.AvatarEffect,
			CreatedAt:                  p.CreatedAt,
		}
	}

	hasNext := len(profs) == limit
	total := offset + len(items)
	if hasNext {
		total += 1 // indicate there are more records beyond current page
	}

	shared.WriteJSON(w, http.StatusOK, shared.PaginatedResponse[MemberView]{
		Items: items,
		Pagination: shared.PaginationMeta{
			Page:    page,
			Limit:   limit,
			Total:   total,
			HasNext: hasNext,
		},
	})
}

func (a *API) HandleCreateMember(w http.ResponseWriter, r *http.Request) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()

	var req CreateMemberRequest
	if err := shared.ReadJSON(r, &req); err != nil {
		shared.WriteJSONError(w, "invalid json body: "+err.Error(), http.StatusBadRequest)
		return
	}

	req.Username = strings.TrimSpace(req.Username)
	req.ExplorerName = strings.TrimSpace(req.ExplorerName)
	req.Password = strings.TrimSpace(req.Password)

	if req.Username == "" || len(req.Username) < 3 {
		shared.WriteJSONError(w, "username minimal 3 karakter", http.StatusBadRequest)
		return
	}
	if !usernameRegex.MatchString(req.Username) {
		shared.WriteJSONError(w, "username hanya boleh berisi huruf, angka, titik, strip, dan underscore", http.StatusBadRequest)
		return
	}
	if req.Password == "" || len(req.Password) < 6 {
		shared.WriteJSONError(w, "password minimal 6 karakter", http.StatusBadRequest)
		return
	}
	if req.ExplorerName == "" {
		shared.WriteJSONError(w, "nama anggota wajib diisi", http.StatusBadRequest)
		return
	}

	role := string(auth.NormalizeRole(req.Role))
	if req.MonthlyCoinTarget != nil {
		if *req.MonthlyCoinTarget < 0 || *req.MonthlyCoinTarget > 10000 {
			shared.WriteJSONError(w, "target koin bulanan harus 0..10000", http.StatusBadRequest)
			return
		}
	}
	if req.MonthlyEarningCap != nil {
		if *req.MonthlyEarningCap < 0 || *req.MonthlyEarningCap > 10000 {
			shared.WriteJSONError(w, "monthly_earning_cap harus 0..10000", http.StatusBadRequest)
			return
		}
	}
	// Validate payout config fields if provided (canonical rules in pkg/payout)
	if req.PayoutFrequency != nil {
		if verr := payout.ValidatePayoutFrequencyValue(*req.PayoutFrequency); verr != nil {
			shared.WriteJSONError(w, "payout_frequency tidak valid (THRESHOLD|WEEKLY|MONTHLY)", http.StatusBadRequest)
			return
		}
	}
	if req.MinimumWithdrawalCoins != nil {
		sysMin := payout.GetSystemMinimumWithdrawal(ctx, a.client)
		if verr := payout.ValidateMinimumWithdrawalValue(*req.MinimumWithdrawalCoins, sysMin); verr != nil {
			if verr.Rule == payout.PayoutRuleBelowSystem {
				shared.WriteJSONError(w, fmt.Sprintf("minimum_withdrawal_coins (%d) di bawah system minimum (%d)", *req.MinimumWithdrawalCoins, sysMin), http.StatusBadRequest)
			} else {
				shared.WriteJSONError(w, "minimum_withdrawal_coins harus 1..100000", http.StatusBadRequest)
			}
			return
		}
	}
	if req.PayoutWeekday != nil {
		if verr := payout.ValidatePayoutWeekdayValue(*req.PayoutWeekday); verr != nil {
			shared.WriteJSONError(w, "payout_weekday harus 0..6", http.StatusBadRequest)
			return
		}
	}
	if req.PayoutMonthStartDay != nil {
		if verr := payout.ValidatePayoutMonthDayValue(payout.PayoutFieldMonthStart, *req.PayoutMonthStartDay); verr != nil {
			shared.WriteJSONError(w, "payout_month_start_day harus 1..31", http.StatusBadRequest)
			return
		}
	}
	if req.PayoutMonthEndDay != nil {
		if verr := payout.ValidatePayoutMonthDayValue(payout.PayoutFieldMonthEnd, *req.PayoutMonthEndDay); verr != nil {
			shared.WriteJSONError(w, "payout_month_end_day harus 1..31", http.StatusBadRequest)
			return
		}
	}
	if req.PayoutMonthStartDay != nil && req.PayoutMonthEndDay != nil {
		if verr := payout.ValidatePayoutMonthOrder(*req.PayoutMonthStartDay, *req.PayoutMonthEndDay); verr != nil {
			shared.WriteJSONError(w, "payout_month_start_day tidak boleh > end_day", http.StatusBadRequest)
			return
		}
	}

	// 1. Check username uniqueness (profiles.username SOT)
	existingRaw, err := a.client.Get(ctx, "odyssey_user_profiles", fmt.Sprintf("username=eq.%s&select=uid", req.Username))
	if err == nil && len(existingRaw) > 2 && string(existingRaw) != "[]" {
		shared.WriteJSONError(w, "username sudah digunakan, pilih username lain", http.StatusBadRequest)
		return
	}

	// 2. Hash password server-side with bcrypt
	passHash, err := a.hasher.Hash(req.Password)
	if err != nil {
		shared.WriteJSONError(w, "gagal memproses enkripsi password", http.StatusInternalServerError)
		return
	}

	familyID := claims.FamilyID
	if familyID == "" {
		familyID = "family_default"
	}

	uid := generateID("usr")

	// 3. Resolve target (explicit or global default)
	target := getDefaultMonthlyTarget(ctx, a.client)
	if req.MonthlyCoinTarget != nil {
		target = *req.MonthlyCoinTarget
	}
	var targetVal *int
	if role == "MEMBER" || role == "SEEKER" {
		q := target
		targetVal = &q
	}

	// 4. Insert user profile (username + password_hash SOT on profiles)
	now := time.Now().UTC()
	profPayload := map[string]any{
		"uid":                  uid,
		"username":             req.Username,
		"password_hash":        passHash,
		"family_id":            familyID,
		"explorer_name":        req.ExplorerName,
		"role":                 role,
		"level":                1,
		"xp":                   0,
		"coins":                0,
		"streak_days":          0,
		"is_active":            true,
		"must_change_password": true,
		"created_at":           now.Format(time.RFC3339),
		"updated_at":           now.Format(time.RFC3339),
	}
	incomeStatus := "NOT_CONFIGURED"
	if req.IncomeStatus != nil {
		norm := strings.ToUpper(strings.TrimSpace(*req.IncomeStatus))
		if norm == "CONFIGURED" || norm == "DISABLED" {
			incomeStatus = norm
		}
	}
	profPayload["income_status"] = incomeStatus
	if targetVal != nil {
		profPayload["monthly_coin_target"] = *targetVal
	}
	if req.MonthlyEarningCap != nil {
		profPayload["monthly_earning_cap"] = *req.MonthlyEarningCap
	}

	_, err = a.client.MutateAtomic(ctx, http.MethodPost, "odyssey_user_profiles", profPayload, "", "return=representation")
	if err != nil {
		shared.WriteJSONError(w, "gagal membuat profil anggota: "+err.Error(), http.StatusInternalServerError)
		return
	}

	if incomeStatus == "CONFIGURED" && req.MonthlyEarningCap != nil {
		_, _ = a.client.MutateAtomic(ctx, http.MethodPost, "odyssey_cap_audit_logs", map[string]any{
			"user_uid":          uid,
			"changed_by":        claims.UID,
			"old_income_status": "NOT_CONFIGURED",
			"new_income_status": "CONFIGURED",
			"old_cap":           nil,
			"new_cap":           *req.MonthlyEarningCap,
			"reason":            "Initial member income configuration on creation",
		}, "", "")
	}

	// 6. Create current-period target history (best-effort)
	if targetVal != nil {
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
		if loc, err := time.LoadLocation(tz); err == nil {
			nowInTz := time.Now().In(loc)
			// Snapshot period = full calendar month (092 reward window).
			lastDay := time.Date(nowInTz.Year(), nowInTz.Month()+1, 0, 0, 0, 0, 0, loc).Day()
			ps := time.Date(nowInTz.Year(), nowInTz.Month(), 1, 0, 0, 0, 0, loc).UTC().Format("2006-01-02")
			pe := time.Date(nowInTz.Year(), nowInTz.Month(), lastDay+1, 0, 0, 0, 0, loc).UTC().Format("2006-01-02")
			_, _ = a.client.Mutate(ctx, http.MethodPost, "odyssey_member_monthly_targets", map[string]any{
				"user_uid":     uid,
				"period_start": ps,
				"period_end":   pe,
				"target":       *targetVal,
				"created_at":   now.Format(time.RFC3339),
			}, "")
		}
	}
	// 7. Upsert payout config if any payout fields provided (best-effort)
	if req.PayoutFrequency != nil || req.MinimumWithdrawalCoins != nil || req.PayoutWeekday != nil || req.PayoutMonthStartDay != nil || req.PayoutMonthEndDay != nil {
		_ = upsertPayoutConfig(ctx, a.client, uid, req.PayoutFrequency, req.MinimumWithdrawalCoins, req.PayoutWeekday, req.PayoutMonthStartDay, req.PayoutMonthEndDay)
	}
	effPayout, _ := payout.GetEffectivePayoutConfig(ctx, a.client, uid, time.Now())
	minWd := effPayout.MinimumWithdrawalCoins
	capVal := req.MonthlyEarningCap
	if capVal == nil {
		defCap := getDefaultMonthlyEarningCap(ctx, a.client)
		capVal = &defCap
	}
	capInt := 0
	if capVal != nil {
		capInt = *capVal
	}
	// New members start at level 1; still resolve the effective cap so the
	// response matches backend enforcement (bonus/ceiling aware).
	createBonusValue, createCeiling := getCapBonusConfig(ctx, a.client)
	createEffCap := applyCapBonusCeiling(capInt, 1, createBonusValue, createCeiling)
	eStatus, eLocked := earningStatus(createEffCap, 0)
	shared.WriteJSON(w, http.StatusCreated, MemberView{
		UID:                    uid,
		FamilyID:               familyID,
		ExplorerName:           req.ExplorerName,
		Username:               req.Username,
		Role:                   role,
		IsActive:               true,
		Level:                  1,
		XP:                     0,
		Coins:                  0,
		MonthlyCoinTarget:      targetVal,
		MonthlyEarningCap:      capVal,
		EffectiveEarningCap:    &createEffCap,
		EarnedThisPeriod:       0,
		EarningStatus:          eStatus,
		EarningLocked:          eLocked,
		PayoutFrequency:        string(effPayout.Frequency),
		MinimumWithdrawalCoins: &minWd,
		PayoutConfigSource:     effPayout.Source,
		CreatedAt:              now,
	})
}

func (a *API) HandleUpdateMember(w http.ResponseWriter, r *http.Request, targetUID string) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()

	// Tenant check: target profile must belong to admin's family
	targetRaw, err := a.client.Get(ctx, "odyssey_user_profiles", fmt.Sprintf("uid=eq.%s", targetUID))
	if err != nil || len(targetRaw) == 0 {
		shared.WriteJSONError(w, "anggota tidak ditemukan", http.StatusNotFound)
		return
	}

	type ProfileCheck struct {
		UID      string `json:"uid"`
		FamilyID string `json:"family_id"`
	}
	var checks []ProfileCheck
	_ = json.Unmarshal(targetRaw, &checks)
	if len(checks) == 0 || claims.FamilyID == "" || checks[0].FamilyID == "" || checks[0].FamilyID != claims.FamilyID {
		shared.WriteJSONError(w, "akses ditolak: anggota bukan bagian dari keluarga Anda", http.StatusForbidden)
		return
	}

	var req UpdateMemberRequest
	if err := shared.ReadJSON(r, &req); err != nil {
		shared.WriteJSONError(w, "invalid json body: "+err.Error(), http.StatusBadRequest)
		return
	}

	if req.MonthlyCoinTarget != nil {
		if *req.MonthlyCoinTarget < 0 || *req.MonthlyCoinTarget > 10000 {
			shared.WriteJSONError(w, "target koin bulanan harus 0..10000", http.StatusBadRequest)
			return
		}
	}
	if req.MonthlyEarningCap != nil {
		if *req.MonthlyEarningCap < 0 || *req.MonthlyEarningCap > 10000 {
			shared.WriteJSONError(w, "monthly_earning_cap harus 0..10000", http.StatusBadRequest)
			return
		}
	}
	// Validate payout fields (canonical rules in pkg/payout)
	if req.PayoutFrequency != nil {
		if verr := payout.ValidatePayoutFrequencyValue(*req.PayoutFrequency); verr != nil {
			shared.WriteJSONError(w, "payout_frequency tidak valid", http.StatusBadRequest)
			return
		}
	}
	if req.MinimumWithdrawalCoins != nil {
		sysMin := payout.GetSystemMinimumWithdrawal(ctx, a.client)
		if verr := payout.ValidateMinimumWithdrawalValue(*req.MinimumWithdrawalCoins, sysMin); verr != nil {
			if verr.Rule == payout.PayoutRuleBelowSystem {
				shared.WriteJSONError(w, fmt.Sprintf("minimum_withdrawal_coins (%d) di bawah system minimum (%d)", *req.MinimumWithdrawalCoins, sysMin), http.StatusBadRequest)
			} else {
				shared.WriteJSONError(w, "minimum_withdrawal_coins harus 1..100000", http.StatusBadRequest)
			}
			return
		}
	}
	if req.PayoutWeekday != nil {
		if verr := payout.ValidatePayoutWeekdayValue(*req.PayoutWeekday); verr != nil {
			shared.WriteJSONError(w, "payout_weekday harus 0..6", http.StatusBadRequest)
			return
		}
	}
	if req.PayoutMonthStartDay != nil {
		if verr := payout.ValidatePayoutMonthDayValue(payout.PayoutFieldMonthStart, *req.PayoutMonthStartDay); verr != nil {
			shared.WriteJSONError(w, "payout_month_start_day harus 1..31", http.StatusBadRequest)
			return
		}
	}
	if req.PayoutMonthEndDay != nil {
		if verr := payout.ValidatePayoutMonthDayValue(payout.PayoutFieldMonthEnd, *req.PayoutMonthEndDay); verr != nil {
			shared.WriteJSONError(w, "payout_month_end_day harus 1..31", http.StatusBadRequest)
			return
		}
	}
	if req.PayoutMonthStartDay != nil && req.PayoutMonthEndDay != nil {
		if verr := payout.ValidatePayoutMonthOrder(*req.PayoutMonthStartDay, *req.PayoutMonthEndDay); verr != nil {
			shared.WriteJSONError(w, "payout_month_start_day tidak boleh > end_day", http.StatusBadRequest)
			return
		}
	}
	profPatch := map[string]any{}
	if req.ExplorerName != nil {
		name := strings.TrimSpace(*req.ExplorerName)
		if name == "" {
			shared.WriteJSONError(w, "nama anggota tidak boleh kosong", http.StatusBadRequest)
			return
		}
		profPatch["explorer_name"] = name
	}
	if req.Role != nil {
		role := strings.ToUpper(strings.TrimSpace(*req.Role))
		if role != "MEMBER" && role != "ADMIN" && role != "SEEKER" && role != "GUIDE" {
			shared.WriteJSONError(w, "role tidak valid", http.StatusBadRequest)
			return
		}
		profPatch["role"] = role
	}
	if req.IsActive != nil {
		profPatch["is_active"] = *req.IsActive
		if !*req.IsActive {
			// Blocking via is_active toggle: set audit fields atomically if not already blocked
			profPatch["blocked_at"] = time.Now().UTC().Format(time.RFC3339)
			profPatch["blocked_by"] = claims.UID
			profPatch["block_reason"] = "manual block via admin"
		} else {
			profPatch["blocked_at"] = nil
			profPatch["blocked_by"] = nil
			profPatch["block_reason"] = nil
		}
	}
	if req.MonthlyCoinTarget != nil {
		profPatch["monthly_coin_target"] = *req.MonthlyCoinTarget
	}

	// Atomic income configuration update & audit log via single PostgreSQL RPC
	if req.IncomeStatus != nil || req.MonthlyEarningCap != nil {
		var normStatus *string
		if req.IncomeStatus != nil {
			norm := strings.ToUpper(strings.TrimSpace(*req.IncomeStatus))
			if norm != "NOT_CONFIGURED" && norm != "CONFIGURED" && norm != "DISABLED" {
				shared.WriteJSONError(w, "income_status tidak valid (NOT_CONFIGURED|CONFIGURED|DISABLED)", http.StatusBadRequest)
				return
			}
			normStatus = &norm
		}

		auditReason := "Perubahan konfigurasi budget bulanan oleh admin"
		if req.Reason != nil && strings.TrimSpace(*req.Reason) != "" {
			auditReason = strings.TrimSpace(*req.Reason)
		}

		rpcPayload := map[string]any{
			"p_target_uid": targetUID,
			"p_admin_uid":  claims.UID,
			"p_reason":     auditReason,
		}
		if normStatus != nil {
			rpcPayload["p_income_status"] = *normStatus
		}
		if req.MonthlyEarningCap != nil {
			rpcPayload["p_monthly_cap"] = *req.MonthlyEarningCap
		}

		if _, err := a.client.RPC(ctx, "odyssey_admin_update_member_income_config", rpcPayload); err != nil {
			shared.WriteJSONError(w, "gagal update budget earning: "+err.Error(), http.StatusBadRequest)
			return
		}
	}
	if req.WalletBalanceCap != nil || (req.ClearWalletBalanceCap != nil && *req.ClearWalletBalanceCap) {
		auditReason := "Perubahan batas maksimal saldo wallet oleh admin"
		if req.Reason != nil && strings.TrimSpace(*req.Reason) != "" {
			auditReason = strings.TrimSpace(*req.Reason)
		}
		walletPayload := map[string]any{
			"p_target_uid": targetUID,
			"p_admin_uid":  claims.UID,
			"p_reason":     auditReason,
		}
		if req.ClearWalletBalanceCap != nil && *req.ClearWalletBalanceCap {
			walletPayload["p_wallet_cap"] = nil
		} else if req.WalletBalanceCap != nil {
			walletPayload["p_wallet_cap"] = *req.WalletBalanceCap
		}
		if _, err := a.client.RPC(ctx, "odyssey_admin_set_wallet_balance_cap", walletPayload); err != nil {
			shared.WriteJSONError(w, "gagal update batas saldo wallet: "+err.Error(), http.StatusBadRequest)
			return
		}
	}
	if req.ResetDevice != nil && *req.ResetDevice {
		profPatch["device_id"] = nil
		profPatch["device_bound_at"] = nil
		if _, err := a.client.RPC(ctx, "odyssey_admin_reset_device", map[string]any{"p_target_uid": targetUID}); err != nil {
			shared.WriteJSONError(w, "gagal reset device binding: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	// Handle password reset if provided
	if req.Password != nil && strings.TrimSpace(*req.Password) != "" {
		pass := strings.TrimSpace(*req.Password)
		if len(pass) < 6 {
			shared.WriteJSONError(w, "password baru minimal 6 karakter", http.StatusBadRequest)
			return
		}
		profPatch["must_change_password"] = true

		hash, err := a.hasher.Hash(pass)
		if err != nil {
			shared.WriteJSONError(w, "gagal memproses password", http.StatusInternalServerError)
			return
		}
		profPatch["password_hash"] = hash
		profPatch["updated_at"] = time.Now().UTC().Format(time.RFC3339)
	}

	if len(profPatch) > 0 {
		profPatch["updated_at"] = time.Now().UTC().Format(time.RFC3339)
		_, err := a.client.Mutate(ctx, http.MethodPatch, "odyssey_user_profiles", profPatch, fmt.Sprintf("uid=eq.%s", targetUID))
		if err != nil {
			shared.WriteJSONError(w, "gagal update profil anggota: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	if req.MonthlyCoinTarget != nil {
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
		if loc, err := time.LoadLocation(tz); err == nil {
			now := time.Now().In(loc)
			// Snapshot period = full calendar month (092 reward window).
			lastDay := time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, loc).Day()
			ps := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc).UTC().Format("2006-01-02")
			pe := time.Date(now.Year(), now.Month(), lastDay+1, 0, 0, 0, 0, loc).UTC().Format("2006-01-02")
			_, _ = a.client.Mutate(ctx, http.MethodPost, "odyssey_member_monthly_targets", map[string]any{
				"user_uid": targetUID, "period_start": ps, "period_end": pe, "target": *req.MonthlyCoinTarget, "assigned_by": claims.UID, "created_at": time.Now().UTC().Format(time.RFC3339),
			}, "")
			_, _ = a.client.Mutate(ctx, http.MethodPatch, "odyssey_member_monthly_targets", map[string]any{"target": *req.MonthlyCoinTarget, "assigned_by": claims.UID}, fmt.Sprintf("user_uid=eq.%s&period_start=eq.%s", targetUID, ps))
		}
	}
	// Upsert payout config if any payout fields provided
	if req.PayoutFrequency != nil || req.MinimumWithdrawalCoins != nil || req.PayoutWeekday != nil || req.PayoutMonthStartDay != nil || req.PayoutMonthEndDay != nil {
		_ = upsertPayoutConfig(ctx, a.client, targetUID, req.PayoutFrequency, req.MinimumWithdrawalCoins, req.PayoutWeekday, req.PayoutMonthStartDay, req.PayoutMonthEndDay)
	}

	// Return reloaded member view
	updatedRaw, _ := a.client.Get(ctx, "odyssey_user_profiles", fmt.Sprintf("uid=eq.%s", targetUID))
	var updatedProfs []db.UserProfile
	_ = json.Unmarshal(updatedRaw, &updatedProfs)

	var username string
	if len(updatedProfs) > 0 && strings.TrimSpace(updatedProfs[0].Username) != "" {
		username = updatedProfs[0].Username
	} else {
		username = targetUID
	}

	if len(updatedProfs) > 0 {
		up := updatedProfs[0]
		defaultTarget := getDefaultMonthlyTarget(ctx, a.client)
		tgt := up.MonthlyCoinTarget
		if tgt == nil {
			q := defaultTarget
			tgt = &q
		}
		incomeStatus := up.IncomeStatus
		if incomeStatus == "" {
			incomeStatus = "NOT_CONFIGURED"
		}
		_, loc := resolveTimezone(ctx, a.client)
		nowInTz := time.Now().In(loc)
		deduction := 0
		adjRaw, _ := a.client.Get(ctx, "odyssey_member_monthly_adjustments", fmt.Sprintf("user_uid=eq.%s&period_year=eq.%d&period_month=eq.%d&select=deduction_amount", targetUID, nowInTz.Year(), int(nowInTz.Month())))
		if len(adjRaw) > 0 {
			var adjRows []struct {
				DeductionAmount int `json:"deduction_amount"`
			}
			if err := json.Unmarshal(adjRaw, &adjRows); err == nil && len(adjRows) > 0 {
				deduction = adjRows[0].DeductionAmount
			}
		}

		_, capCeiling := getCapBonusConfig(ctx, a.client)
		var effCap int
		if incomeStatus != "CONFIGURED" || up.MonthlyEarningCap == nil || *up.MonthlyEarningCap <= 0 {
			effCap = 0
		} else {
			base := *up.MonthlyEarningCap
			if capCeiling > 0 && base > capCeiling {
				base = capCeiling
			}
			effCap = base - deduction
			if effCap < 0 {
				effCap = 0
			}
		}

		earnedMap := getEarnedThisPeriod(ctx, a.client, []string{targetUID})
		earned := earnedMap[targetUID]
		eStatus, eLocked := earningStatus(effCap, earned)
		effPayout, _ := payout.GetEffectivePayoutConfig(ctx, a.client, targetUID, time.Now())
		minWd := effPayout.MinimumWithdrawalCoins
		shared.WriteJSON(w, http.StatusOK, MemberView{
			UID:                    up.UID,
			FamilyID:               up.FamilyID,
			ExplorerName:           up.ExplorerName,
			Username:               username,
			Role:                   up.Role,
			IsActive:               up.IsActive,
			IncomeStatus:           incomeStatus,
			Level:                  up.Level,
			XP:                     up.XP,
			Coins:                  up.Coins,
			MonthlyCoinTarget:      tgt,
			MonthlyEarningCap:      up.MonthlyEarningCap,
			BaseEarningCap:         up.MonthlyEarningCap,
			MonthlyAdjustment:      deduction,
			EffectiveEarningCap:    &effCap,
			EarnedThisPeriod:       earned,
			EarningStatus:          eStatus,
			EarningLocked:          eLocked,
			BlockedAt:              up.BlockedAt,
			BlockedBy:              up.BlockedBy,
			BlockReason:            up.BlockReason,
			PayoutFrequency:        string(effPayout.Frequency),
			MinimumWithdrawalCoins: &minWd,
			PayoutConfigSource:     effPayout.Source,
			CreatedAt:              up.CreatedAt,
		})
		return
	}

	shared.WriteJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (a *API) HandleBlockMember(w http.ResponseWriter, r *http.Request, targetUID string) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	targetRaw, err := a.client.Get(ctx, "odyssey_user_profiles", fmt.Sprintf("uid=eq.%s", targetUID))
	if err != nil || len(targetRaw) == 0 || strings.TrimSpace(string(targetRaw)) == "[]" {
		shared.WriteJSONError(w, "anggota tidak ditemukan", http.StatusNotFound)
		return
	}
	var checks []struct {
		UID      string `json:"uid"`
		FamilyID string `json:"family_id"`
		Role     string `json:"role"`
		IsActive bool   `json:"is_active"`
	}
	_ = json.Unmarshal(targetRaw, &checks)
	if len(checks) == 0 {
		shared.WriteJSONError(w, "anggota tidak ditemukan", http.StatusNotFound)
		return
	}
	if claims.FamilyID != "" && checks[0].FamilyID != "" && checks[0].FamilyID != claims.FamilyID {
		shared.WriteJSONError(w, "akses ditolak: anggota bukan bagian dari keluarga Anda", http.StatusForbidden)
		return
	}
	if checks[0].Role == "ADMIN" || checks[0].Role == "GUIDE" || checks[0].Role == "BUILDER" {
		shared.WriteJSONError(w, "akun admin tidak dapat diblokir", http.StatusBadRequest)
		return
	}
	if !checks[0].IsActive {
		shared.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "uid": targetUID, "already_blocked": true, "is_active": false})
		return
	}
	var req struct {
		Reason *string `json:"reason"`
	}
	_ = shared.ReadJSON(r, &req)
	reason := "manual block via admin"
	if req.Reason != nil && strings.TrimSpace(*req.Reason) != "" {
		reason = strings.TrimSpace(*req.Reason)
	}
	// Try RPC first for atomic audit
	if _, err := a.client.RPC(ctx, "odyssey_block_user", map[string]any{"p_target_uid": targetUID, "p_admin_uid": claims.UID, "p_reason": reason}); err == nil {
		shared.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "uid": targetUID, "is_active": false})
		return
	}
	// Fallback direct patch with conditional check is_active=true to avoid race
	patch := map[string]any{
		"is_active":    false,
		"blocked_at":   time.Now().UTC().Format(time.RFC3339),
		"blocked_by":   claims.UID,
		"block_reason": reason,
		"updated_at":   time.Now().UTC().Format(time.RFC3339),
	}
	if _, err := a.client.Mutate(ctx, http.MethodPatch, "odyssey_user_profiles", patch, fmt.Sprintf("uid=eq.%s&is_active=eq.true", targetUID)); err != nil {
		shared.WriteJSONError(w, "gagal memblokir anggota: "+err.Error(), http.StatusInternalServerError)
		return
	}
	shared.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "uid": targetUID, "is_active": false})
}

func (a *API) HandleUnblockMember(w http.ResponseWriter, r *http.Request, targetUID string) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	targetRaw, err := a.client.Get(ctx, "odyssey_user_profiles", fmt.Sprintf("uid=eq.%s", targetUID))
	if err != nil || len(targetRaw) == 0 || strings.TrimSpace(string(targetRaw)) == "[]" {
		shared.WriteJSONError(w, "anggota tidak ditemukan", http.StatusNotFound)
		return
	}
	var checks []struct {
		UID      string `json:"uid"`
		FamilyID string `json:"family_id"`
		IsActive bool   `json:"is_active"`
	}
	_ = json.Unmarshal(targetRaw, &checks)
	if len(checks) == 0 {
		shared.WriteJSONError(w, "anggota tidak ditemukan", http.StatusNotFound)
		return
	}
	if claims.FamilyID != "" && checks[0].FamilyID != "" && checks[0].FamilyID != claims.FamilyID {
		shared.WriteJSONError(w, "akses ditolak: anggota bukan bagian dari keluarga Anda", http.StatusForbidden)
		return
	}
	if checks[0].IsActive {
		shared.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "uid": targetUID, "already_active": true, "is_active": true})
		return
	}
	// A deleted member (login credential revoked) must not be resurrected into
	// an active-but-locked-out state: unblock requires the credential to exist
	// (profiles.password_hash IS NOT NULL).
	credRaw, _ := a.client.Get(ctx, "odyssey_user_profiles", fmt.Sprintf("uid=eq.%s&select=password_hash", targetUID))
	var credRows []struct {
		PasswordHash *string `json:"password_hash"`
	}
	_ = json.Unmarshal(credRaw, &credRows)
	hasCred := len(credRows) > 0 && credRows[0].PasswordHash != nil && strings.TrimSpace(*credRows[0].PasswordHash) != ""
	if !hasCred {
		shared.WriteJSONError(w, "anggota sudah dihapus dan tidak dapat diaktifkan kembali", http.StatusBadRequest)
		return
	}
	if _, err := a.client.RPC(ctx, "odyssey_unblock_user", map[string]any{"p_target_uid": targetUID, "p_admin_uid": claims.UID}); err == nil {
		shared.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "uid": targetUID, "is_active": true})
		return
	}
	patch := map[string]any{
		"is_active":    true,
		"blocked_at":   nil,
		"blocked_by":   nil,
		"block_reason": nil,
		"updated_at":   time.Now().UTC().Format(time.RFC3339),
	}
	if _, err := a.client.Mutate(ctx, http.MethodPatch, "odyssey_user_profiles", patch, fmt.Sprintf("uid=eq.%s&is_active=eq.false", targetUID)); err != nil {
		shared.WriteJSONError(w, "gagal membuka blokir: "+err.Error(), http.StatusInternalServerError)
		return
	}
	shared.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "uid": targetUID, "is_active": true})
}

func (a *API) HandleDeleteMember(w http.ResponseWriter, r *http.Request, targetUID string) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	targetRaw, err := a.client.Get(ctx, "odyssey_user_profiles", fmt.Sprintf("uid=eq.%s", targetUID))
	if err != nil || len(targetRaw) == 0 || strings.TrimSpace(string(targetRaw)) == "[]" {
		shared.WriteJSONError(w, "anggota tidak ditemukan", http.StatusNotFound)
		return
	}
	var checks []struct {
		UID      string `json:"uid"`
		FamilyID string `json:"family_id"`
		Role     string `json:"role"`
		IsActive bool   `json:"is_active"`
	}
	_ = json.Unmarshal(targetRaw, &checks)
	if len(checks) == 0 {
		shared.WriteJSONError(w, "anggota tidak ditemukan", http.StatusNotFound)
		return
	}
	// Tenant check without existence leak: cross-family reads as not found
	// (same convention as HandleResetPassword).
	if claims.FamilyID != "" && checks[0].FamilyID != "" && checks[0].FamilyID != claims.FamilyID {
		shared.WriteJSONError(w, "anggota tidak ditemukan", http.StatusNotFound)
		return
	}
	if checks[0].Role == "ADMIN" || checks[0].Role == "GUIDE" || checks[0].Role == "BUILDER" {
		shared.WriteJSONError(w, "akun admin tidak dapat dihapus", http.StatusBadRequest)
		return
	}
	if claims.UID == targetUID {
		shared.WriteJSONError(w, "tidak dapat menghapus akun sendiri", http.StatusBadRequest)
		return
	}
	var req struct {
		Reason *string `json:"reason"`
	}
	_ = shared.ReadJSON(r, &req)
	reason := "deleted by admin"
	if req.Reason != nil && strings.TrimSpace(*req.Reason) != "" {
		reason = strings.TrimSpace(*req.Reason)
	}

	// Idempotency discriminator: a deleted member is inactive AND has no login
	// credential (profiles.password_hash IS NULL). Block alone never clears the hash.
	credRaw, _ := a.client.Get(ctx, "odyssey_user_profiles", fmt.Sprintf("uid=eq.%s&select=password_hash", targetUID))
	var credRows []struct {
		PasswordHash *string `json:"password_hash"`
	}
	_ = json.Unmarshal(credRaw, &credRows)
	hasCredential := len(credRows) > 0 && credRows[0].PasswordHash != nil && strings.TrimSpace(*credRows[0].PasswordHash) != ""
	if !checks[0].IsActive && !hasCredential {
		shared.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "uid": targetUID, "already_deleted": true, "is_active": false})
		return
	}

	// 1. Deactivate via the existing block mechanism (RPC first, conditional
	// PATCH fallback) so every is_active guard (login, tasks, submit) applies.
	// Only step 2 distinguishes delete from block; the profile row itself is
	// never removed, preserving all historical FK relationships.
	if _, err := a.client.RPC(ctx, "odyssey_block_user", map[string]any{"p_target_uid": targetUID, "p_admin_uid": claims.UID, "p_reason": reason}); err != nil {
		patch := map[string]any{
			"is_active":    false,
			"blocked_at":   time.Now().UTC().Format(time.RFC3339),
			"blocked_by":   claims.UID,
			"block_reason": reason,
			"updated_at":   time.Now().UTC().Format(time.RFC3339),
		}
		params := fmt.Sprintf("uid=eq.%s", targetUID)
		if checks[0].IsActive {
			params += "&is_active=eq.true"
		}
		if _, err := a.client.Mutate(ctx, http.MethodPatch, "odyssey_user_profiles", patch, params); err != nil {
			shared.WriteJSONError(w, "gagal menghapus anggota: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	// 2. Revoke the login credential by clearing profiles.password_hash and
	// profiles.username (mirrors the old DELETE local_users row, which removed
	// both the hash and the username and freed it for reuse).
	// Profile + submissions + claims + ledger stay intact.
	if hasCredential {
		revokePatch := map[string]any{
			"password_hash": nil,
			"username":      nil,
			"updated_at":    time.Now().UTC().Format(time.RFC3339),
		}
		if _, err := a.client.Mutate(ctx, http.MethodPatch, "odyssey_user_profiles", revokePatch, fmt.Sprintf("uid=eq.%s", targetUID)); err != nil {
			shared.WriteJSONError(w, "gagal menghapus kredensial anggota: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}
	shared.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "uid": targetUID, "is_active": false, "deleted": true})
}

func generateTemporaryPassword() (string, error) {
	const charset = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%*"
	const length = 14
	result := make([]byte, length)
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(charset))))
		if err != nil {
			return "", fmt.Errorf("generate temporary password: %w", err)
		}
		result[i] = charset[n.Int64()]
	}
	return string(result), nil
}

func (a *API) HandleResetPassword(w http.ResponseWriter, r *http.Request, targetUID string) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		shared.WriteJSONError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ctx := r.Context()

	// Tenant check: target profile must belong to admin's family
	targetRaw, err := a.client.Get(ctx, "odyssey_user_profiles", fmt.Sprintf("uid=eq.%s", targetUID))
	if err != nil || len(targetRaw) == 0 || strings.TrimSpace(string(targetRaw)) == "[]" {
		shared.WriteJSONError(w, "anggota tidak ditemukan", http.StatusNotFound)
		return
	}
	type ProfileCheck struct {
		UID      string `json:"uid"`
		FamilyID string `json:"family_id"`
	}
	var checks []ProfileCheck
	_ = json.Unmarshal(targetRaw, &checks)
	if len(checks) == 0 {
		shared.WriteJSONError(w, "anggota tidak ditemukan", http.StatusNotFound)
		return
	}
	if claims.FamilyID != "" && checks[0].FamilyID != "" && checks[0].FamilyID != claims.FamilyID {
		shared.WriteJSONError(w, "anggota tidak ditemukan", http.StatusNotFound)
		return
	}

	// Generate cryptographically secure temporary password
	tempPassword, err := generateTemporaryPassword()
	if err != nil {
		shared.WriteJSONError(w, "gagal membuat temporary password", http.StatusInternalServerError)
		return
	}

	hash, err := a.hasher.Hash(tempPassword)
	if err != nil {
		shared.WriteJSONError(w, "gagal memproses password", http.StatusInternalServerError)
		return
	}

	// Update password hash + force-change flag on user profile (SOT).
	profPatch := map[string]any{
		"password_hash":        hash,
		"must_change_password": true,
		"updated_at":           time.Now().UTC().Format(time.RFC3339),
	}
	_, err = a.client.Mutate(ctx, http.MethodPatch, "odyssey_user_profiles", profPatch, fmt.Sprintf("uid=eq.%s", targetUID))
	if err != nil {
		shared.WriteJSONError(w, "gagal reset password anggota: "+err.Error(), http.StatusInternalServerError)
		return
	}

	shared.WriteJSON(w, http.StatusOK, map[string]string{
		"temporary_password": tempPassword,
	})
}

func (a *API) Handler(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")

	if path == "/api/admin/members" {
		if r.Method == http.MethodGet {
			a.HandleListMembers(w, r)
			return
		}
		if r.Method == http.MethodPost {
			a.HandleCreateMember(w, r)
			return
		}
	}
	if strings.HasPrefix(path, "/api/admin/members/") {
		trimmed := strings.TrimPrefix(path, "/api/admin/members/")
		// Handle reset-password sub-route: /api/admin/members/{uid}/reset-password
		if strings.HasSuffix(trimmed, "/reset-password") {
			targetUID := strings.TrimSuffix(trimmed, "/reset-password")
			targetUID = strings.TrimSuffix(targetUID, "/")
			if targetUID != "" {
				a.HandleResetPassword(w, r, targetUID)
				return
			}
		}
		// block / unblock sub-routes
		if strings.HasSuffix(trimmed, "/block") {
			targetUID := strings.TrimSuffix(trimmed, "/block")
			targetUID = strings.TrimSuffix(targetUID, "/")
			if targetUID != "" && r.Method == http.MethodPost {
				a.HandleBlockMember(w, r, targetUID)
				return
			}
		}
		if strings.HasSuffix(trimmed, "/unblock") {
			targetUID := strings.TrimSuffix(trimmed, "/unblock")
			targetUID = strings.TrimSuffix(targetUID, "/")
			if targetUID != "" && r.Method == http.MethodPost {
				a.HandleUnblockMember(w, r, targetUID)
				return
			}
		}
		targetUID := trimmed
		if targetUID != "" && !strings.Contains(targetUID, "/") && r.Method == http.MethodPatch {
			a.HandleUpdateMember(w, r, targetUID)
			return
		}
		if targetUID != "" && !strings.Contains(targetUID, "/") && r.Method == http.MethodDelete {
			a.HandleDeleteMember(w, r, targetUID)
			return
		}
	}

	http.NotFound(w, r)
}
