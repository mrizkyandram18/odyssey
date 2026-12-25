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
	"sort"
	"strconv"
	"strings"
	"time"

	"odyssey/pkg/auth"
	"odyssey/pkg/db"
	"odyssey/pkg/payout"
	"odyssey/pkg/shared"
	"odyssey/pkg/tasks"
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

type MonthlyCapHistoryEntry struct {
	PeriodYear        int     `json:"period_year"`
	PeriodMonth       int     `json:"period_month"`
	Period            string  `json:"period"`
	IncomeStatus      string  `json:"income_status"`
	MonthlyEarningCap *int    `json:"monthly_earning_cap,omitempty"`
	EffectiveCap      int     `json:"effective_cap"`
	CapSource         string  `json:"cap_source"`
	AssignedBy        *string `json:"assigned_by,omitempty"`
	UpdatedAt         string  `json:"updated_at,omitempty"`
}

type MemberView struct {
	UID                           string                   `json:"uid"`
	FamilyID                      string                   `json:"family_id"`
	ExplorerName                  string                   `json:"explorer_name"`
	Username                      string                   `json:"username"`
	Role                          string                   `json:"role"`
	IsActive                      bool                     `json:"is_active"`
	IncomeStatus                  string                   `json:"income_status"`
	Level                         int                      `json:"level"`
	XP                            int64                    `json:"xp"`
	Coins                         int64                    `json:"coins"`
	MonthlyCoinTarget             *int                     `json:"monthly_coin_target,omitempty"`
	MonthlyEarningCap             *int                     `json:"monthly_earning_cap,omitempty"`
	WalletBalanceCap              *int                     `json:"wallet_balance_cap,omitempty"`
	PendingReservedCoins          int                      `json:"pending_reserved_coins"`
	PendingClaimsCoins            int                      `json:"pending_claims_coins"`
	WalletHeadroom                *int                     `json:"wallet_headroom,omitempty"`
	BaseEarningCap                *int                     `json:"base_earning_cap,omitempty"`
	MonthlyAdjustment             int                      `json:"monthly_adjustment"`
	EffectiveEarningCap           *int                     `json:"effective_earning_cap,omitempty"`
	EarnedThisPeriod              int                      `json:"earned_this_period,omitempty"`
	ReservedThisPeriod            int                      `json:"reserved_this_period"`
	RemainingAllowance            int                      `json:"remaining_allowance"`
	EarningStatus                 string                   `json:"earning_status,omitempty"`
	EarningLocked                 bool                     `json:"earning_locked"`
	CapSource                     string                   `json:"cap_source,omitempty"`
	CapPeriod                     string                   `json:"cap_period,omitempty"`
	CapConfirmedForPeriod         bool                     `json:"cap_confirmed_for_period"`
	InheritedFromPeriod           string                   `json:"inherited_from_period,omitempty"`
	MonthlyHistory                []MonthlyCapHistoryEntry `json:"monthly_history,omitempty"`
	EligibleTaskRewardTotal       int                      `json:"eligible_task_reward_total"`
	OpenTaskRewardTotal           int                      `json:"open_task_reward_total"`
	OpenAutoRewardTotal           int                      `json:"open_auto_reward_total"`
	OpenManualRewardTotal         int                      `json:"open_manual_reward_total"`
	ProjectedAdditionalAchievable int                      `json:"projected_additional_achievable"`
	ProjectedAchievableThisMonth  int                      `json:"projected_achievable_this_month"`
	HistoricalExceededCap         bool                     `json:"historical_exceeded_cap"`
	ScheduleGap                   int                      `json:"schedule_gap"`
	ProjectedGap                  int                      `json:"projected_gap"`
	OpportunityStatus             string                   `json:"opportunity_status,omitempty"`
	BlockedAt                     *time.Time               `json:"blocked_at,omitempty"`
	BlockedBy                     *string                  `json:"blocked_by,omitempty"`
	BlockReason                   *string                  `json:"block_reason,omitempty"`
	EndorsementConsent            string                   `json:"endorsement_consent"`
	EndorsementConsentUpdatedAt   *time.Time               `json:"endorsement_consent_updated_at,omitempty"`
	CurrentCycleStart             string                   `json:"current_cycle_start,omitempty"`
	CurrentCycleEnd               string                   `json:"current_cycle_end,omitempty"`
	LastCompletedAt               *time.Time               `json:"last_completed_at,omitempty"`
	LastCompletedDate             *string                  `json:"last_completed_date,omitempty"`
	CompletedTasksCurrentCycle    int                      `json:"completed_tasks_current_cycle"`
	InactiveDays                  *int                     `json:"inactive_days,omitempty"`
	HasCurrentCycleActivity       bool                     `json:"has_current_cycle_activity"`
	InactivityStatus              string                   `json:"inactivity_status"`
	PayoutFrequency               string                   `json:"payout_frequency,omitempty"`
	MinimumWithdrawalCoins        *int                     `json:"minimum_withdrawal_coins,omitempty"`
	PayoutConfigSource            string                   `json:"payout_config_source,omitempty"`
	AvatarFrame                   string                   `json:"avatar_frame,omitempty"`
	AvatarEffect                  string                   `json:"avatar_effect,omitempty"`
	CreatedAt                     time.Time                `json:"created_at"`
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
	PeriodYear             *int    `json:"period_year,omitempty"`
	PeriodMonth            *int    `json:"period_month,omitempty"`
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
			if v, err := strconv.Atoi(strings.TrimSpace(rows[0].Value)); err == nil && v >= 0 {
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
					var r2 []struct {
						Value string `json:"value"`
					}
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
				var r2 []struct {
					Value string `json:"value"`
				}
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
				var r2 []struct {
					Value string `json:"value"`
				}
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

type monthlyTargetRow struct {
	UserUID           string  `json:"user_uid"`
	PeriodStart       string  `json:"period_start"`
	PeriodEnd         string  `json:"period_end"`
	Target            *int    `json:"target"`
	MonthlyEarningCap *int    `json:"monthly_earning_cap"`
	IncomeStatus      string  `json:"income_status"`
	AssignedBy        *string `json:"assigned_by"`
	UpdatedAt         string  `json:"updated_at"`
	CreatedAt         string  `json:"created_at"`
}

type opportunityTask struct {
	ID             int64          `json:"id"`
	Title          string         `json:"title"`
	TaskType       string         `json:"task_type"`
	EvaluationType string         `json:"evaluation_type"`
	StepOrder      int            `json:"step_order"`
	ActiveDate     string         `json:"active_date"`
	RewardCoins    int            `json:"reward_coins"`
	Config         map[string]any `json:"config"`
	TargetScope    string         `json:"target_scope"`
	TargetUserUID  string         `json:"target_user_uid"`
	IsActive       bool           `json:"is_active"`
}

type memberOpportunityMetrics struct {
	RemainingAllowance            int
	EligibleTaskRewardTotal       int
	OpenTaskRewardTotal           int
	OpenAutoRewardTotal           int
	OpenManualRewardTotal         int
	ProjectedAdditionalAchievable int
	ProjectedAchievableThisMonth  int
	HistoricalExceededCap         bool
	ScheduleGap                   int
	ProjectedGap                  int
	OpportunityStatus             string
}

func computeEffectiveCapForConfig(role, incomeStatus string, baseCap *int, ceiling, deduction int) int {
	if role != "MEMBER" || incomeStatus != "CONFIGURED" || baseCap == nil || *baseCap <= 0 {
		return 0
	}
	base := *baseCap
	if ceiling >= 0 && base > ceiling {
		base = ceiling
	}
	eff := base - deduction
	if eff < 0 {
		return 0
	}
	return eff
}

func resolveMemberMonthlyCapContinuity(
	rows []monthlyTargetRow,
	profRole, profIncomeStatus string,
	profCap *int,
	reqYear, reqMonth, ceiling int,
	curAdj int,
	adjByPeriod map[string]int,
) (effStatus string, baseCap *int, effCap int, capSource string, capConfirmed bool, inheritedFrom string, history []MonthlyCapHistoryEntry) {
	reqPeriodStr := fmt.Sprintf("%04d-%02d", reqYear, reqMonth)
	reqPeriodStart := fmt.Sprintf("%04d-%02d-01", reqYear, reqMonth)

	// Sort a defensive copy of configured rows descending by period_start
	configured := make([]monthlyTargetRow, 0, len(rows))
	for _, r := range rows {
		st := strings.ToUpper(strings.TrimSpace(r.IncomeStatus))
		if st == "" {
			continue
		}
		r.IncomeStatus = st
		configured = append(configured, r)
	}
	sort.Slice(configured, func(i, j int) bool {
		return configured[i].PeriodStart > configured[j].PeriodStart
	})

	// Build monthly history entries for UI inspection
	if len(configured) > 0 {
		history = make([]MonthlyCapHistoryEntry, 0, len(configured))
		for _, r := range configured {
			if len(r.PeriodStart) < 7 {
				continue
			}
			yr, _ := strconv.Atoi(r.PeriodStart[0:4])
			mo, _ := strconv.Atoi(r.PeriodStart[5:7])
			pStr := r.PeriodStart[:7]
			ded := adjByPeriod[pStr]
			if pStr == reqPeriodStr && ded == 0 && curAdj > 0 {
				ded = curAdj
			}
			histEff := computeEffectiveCapForConfig(profRole, r.IncomeStatus, r.MonthlyEarningCap, ceiling, ded)
			history = append(history, MonthlyCapHistoryEntry{
				PeriodYear:        yr,
				PeriodMonth:       mo,
				Period:            pStr,
				IncomeStatus:      r.IncomeStatus,
				MonthlyEarningCap: r.MonthlyEarningCap,
				EffectiveCap:      histEff,
				CapSource:         "MONTHLY_EXPLICIT",
				AssignedBy:        r.AssignedBy,
				UpdatedAt:         r.UpdatedAt,
			})
		}
	}

	var explicitRow *monthlyTargetRow
	var carryRow *monthlyTargetRow
	for idx := range configured {
		r := &configured[idx]
		if r.PeriodStart == reqPeriodStart {
			explicitRow = r
			break
		}
		if carryRow == nil && r.PeriodStart < reqPeriodStart {
			carryRow = r
		}
	}

	if explicitRow != nil {
		effStatus = explicitRow.IncomeStatus
		baseCap = explicitRow.MonthlyEarningCap
		capConfirmed = true
		capSource = "MONTHLY_EXPLICIT"
	} else if carryRow != nil {
		effStatus = carryRow.IncomeStatus
		baseCap = carryRow.MonthlyEarningCap
		capConfirmed = false
		capSource = "CARRIED_FORWARD"
		if len(carryRow.PeriodStart) >= 7 {
			inheritedFrom = carryRow.PeriodStart[:7]
		}
	} else {
		// Legacy fallback when no monthly row exists
		normProf := strings.ToUpper(strings.TrimSpace(profIncomeStatus))
		if normProf == "" {
			normProf = "NOT_CONFIGURED"
		}
		effStatus = normProf
		baseCap = profCap
		capConfirmed = false
		switch normProf {
		case "CONFIGURED":
			capSource = "CARRIED_FORWARD"
		case "DISABLED":
			capSource = "DISABLED"
		default:
			capSource = "NOT_CONFIGURED"
		}
	}

	effCap = computeEffectiveCapForConfig(profRole, effStatus, baseCap, ceiling, curAdj)
	return
}

func computePerUserOpportunity(
	memberUID, role, incomeStatus string,
	effCap, settled, reserved int,
	joinDateStr string,
	monthTasks []opportunityTask,
	subStatusByTask map[int64]string,
) memberOpportunityMetrics {
	rem := effCap - settled - reserved
	if rem < 0 {
		rem = 0
	}

	eligible := make([]opportunityTask, 0, len(monthTasks))
	eligibleTotal := 0
	openAuto := 0
	openManual := 0
	openTasks := make([]opportunityTask, 0, len(monthTasks))

	for _, t := range monthTasks {
		if !t.IsActive {
			continue
		}
		if strings.ToUpper(strings.TrimSpace(t.TargetScope)) == "USER" && t.TargetUserUID != memberUID {
			continue
		}
		if joinDateStr != "" && t.ActiveDate != "" && t.ActiveDate < joinDateStr {
			continue
		}
		eligible = append(eligible, t)
		if t.RewardCoins > 0 {
			eligibleTotal += t.RewardCoins
		}
		st := ""
		if subStatusByTask != nil {
			st = subStatusByTask[t.ID]
		}
		if st == "APPROVED" || st == "PENDING" {
			continue
		}
		openTasks = append(openTasks, t)
		evalType := tasks.ResolveEvaluationTypeForConfig(t.TaskType, t.EvaluationType, t.Config)
		if evalType == "AUTO" {
			openAuto += t.RewardCoins
		} else {
			openManual += t.RewardCoins
		}
	}
	_ = eligible

	sort.Slice(openTasks, func(i, j int) bool {
		if openTasks[i].ActiveDate != openTasks[j].ActiveDate {
			return openTasks[i].ActiveDate < openTasks[j].ActiveDate
		}
		if openTasks[i].StepOrder != openTasks[j].StepOrder {
			return openTasks[i].StepOrder < openTasks[j].StepOrder
		}
		return openTasks[i].ID < openTasks[j].ID
	})

	simRem := rem
	projAdd := 0
	for _, t := range openTasks {
		if simRem <= 0 || t.RewardCoins <= 0 {
			continue
		}
		evalType := tasks.ResolveEvaluationTypeForConfig(t.TaskType, t.EvaluationType, t.Config)
		if evalType == "AUTO" {
			grant := t.RewardCoins
			if simRem < grant {
				grant = simRem
			}
			projAdd += grant
			simRem -= grant
		} else {
			// ADMIN_REVIEW manual tasks are strictly all-or-nothing
			if simRem >= t.RewardCoins {
				projAdd += t.RewardCoins
				simRem -= t.RewardCoins
			}
		}
	}

	openTotal := openAuto + openManual
	projTotal := settled + reserved + projAdd
	histExceeded := settled > effCap
	scheduleGap := rem - openTotal
	if scheduleGap < 0 {
		scheduleGap = 0
	}
	projectedGap := rem - projAdd
	if projectedGap < 0 {
		projectedGap = 0
	}

	var oppStatus string
	if role != "MEMBER" || incomeStatus != "CONFIGURED" || effCap <= 0 {
		oppStatus = "UNCONFIGURED"
	} else if rem == 0 {
		oppStatus = "CAP_REACHED"
	} else if projectedGap == 0 {
		oppStatus = "SUFFICIENT"
	} else if openTotal >= rem {
		oppStatus = "GRANULARITY_BLOCKED"
	} else {
		oppStatus = "SHORTFALL"
	}

	return memberOpportunityMetrics{
		RemainingAllowance:            rem,
		EligibleTaskRewardTotal:       eligibleTotal,
		OpenTaskRewardTotal:           openTotal,
		OpenAutoRewardTotal:           openAuto,
		OpenManualRewardTotal:         openManual,
		ProjectedAdditionalAchievable: projAdd,
		ProjectedAchievableThisMonth:  projTotal,
		HistoricalExceededCap:         histExceeded,
		ScheduleGap:                   scheduleGap,
		ProjectedGap:                  projectedGap,
		OpportunityStatus:             oppStatus,
	}
}

func fetchPeriodEarnedAndReserved(
	ctx context.Context,
	client db.SupabaseClient,
	familyID string,
	uids []string,
	loc *time.Location,
	year, month int,
) (map[string]int, map[string]int) {
	earnedMap := make(map[string]int, len(uids))
	reservedMap := make(map[string]int, len(uids))
	if len(uids) == 0 {
		return earnedMap, reservedMap
	}

	if rpcRaw, err := client.RPC(ctx, "odyssey_get_family_monthly_earning_summary", map[string]any{
		"p_family_id":    familyID,
		"p_period_year":  year,
		"p_period_month": month,
	}); err == nil && len(rpcRaw) > 0 && strings.HasPrefix(strings.TrimSpace(string(rpcRaw)), "[") {
		var rows []struct {
			UserUID       string `json:"user_uid"`
			EarnedCoins   int    `json:"earned_coins"`
			ReservedCoins int    `json:"reserved_coins"`
		}
		if err := json.Unmarshal(rpcRaw, &rows); err == nil {
			for _, r := range rows {
				earnedMap[r.UserUID] = r.EarnedCoins
				reservedMap[r.UserUID] = r.ReservedCoins
			}
			return earnedMap, reservedMap
		}
	}

	// Fallback query using explicit (period_year, period_month) when available,
	// with legacy created_at bounds only when period columns are null.
	periodStart := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, loc)
	periodEnd := periodStart.AddDate(0, 1, 0)
	txParams := fmt.Sprintf("user_uid=in.(%s)&type=eq.TASK_REWARD&select=user_uid,amount,period_year,period_month,created_at", strings.Join(uids, ","))
	if txRaw, err := client.Get(ctx, "odyssey_coin_transactions", txParams); err == nil && len(txRaw) > 0 {
		var txRows []struct {
			UserUID     string    `json:"user_uid"`
			Amount      int       `json:"amount"`
			PeriodYear  *int      `json:"period_year"`
			PeriodMonth *int      `json:"period_month"`
			CreatedAt   time.Time `json:"created_at"`
		}
		if err := json.Unmarshal(txRaw, &txRows); err == nil {
			for _, r := range txRows {
				if r.PeriodYear != nil && r.PeriodMonth != nil {
					if *r.PeriodYear == year && *r.PeriodMonth == month {
						earnedMap[r.UserUID] += r.Amount
					}
					continue
				}
				// Legacy fallback when period columns are absent/null
				if r.CreatedAt.IsZero() || (!r.CreatedAt.Before(periodStart) && r.CreatedAt.Before(periodEnd)) {
					earnedMap[r.UserUID] += r.Amount
				}
			}
		}
	}
	return earnedMap, reservedMap
}

func (a *API) HandleListMembers(w http.ResponseWriter, r *http.Request) {
	claims, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()

	page, limit, offset := shared.ParsePagination(r, 50, 100)

	// Optional ?year=YYYY&month=MM query selector for monthly cap continuity
	_, tzLoc := resolveTimezone(ctx, a.client)
	nowInTzInit := time.Now().In(tzLoc)
	targetYear := nowInTzInit.Year()
	targetMonth := int(nowInTzInit.Month())
	if ys := strings.TrimSpace(r.URL.Query().Get("year")); ys != "" {
		parsedY, err := strconv.Atoi(ys)
		if err != nil || parsedY < 2024 || parsedY > 2100 {
			shared.WriteJSONError(w, "parameter year harus 2024..2100", http.StatusBadRequest)
			return
		}
		targetYear = parsedY
	}
	if ms := strings.TrimSpace(r.URL.Query().Get("month")); ms != "" {
		parsedM, err := strconv.Atoi(ms)
		if err != nil || parsedM < 1 || parsedM > 12 {
			shared.WriteJSONError(w, "parameter month harus 1..12", http.StatusBadRequest)
			return
		}
		targetMonth = parsedM
	}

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
		UID                         string     `json:"uid"`
		Username                    string     `json:"username"`
		FamilyID                    string     `json:"family_id"`
		ExplorerName                string     `json:"explorer_name"`
		Role                        string     `json:"role"`
		IsActive                    bool       `json:"is_active"`
		IncomeStatus                string     `json:"income_status"`
		Level                       int        `json:"level"`
		XP                          int64      `json:"xp"`
		Coins                       int64      `json:"coins"`
		MonthlyCoinTarget           *int       `json:"monthly_coin_target"`
		MonthlyEarningCap           *int       `json:"monthly_earning_cap"`
		WalletBalanceCap            *int       `json:"wallet_balance_cap"`
		BlockedAt                   *time.Time `json:"blocked_at"`
		BlockedBy                   *string    `json:"blocked_by"`
		BlockReason                 *string    `json:"block_reason"`
		EndorsementConsent          string     `json:"endorsement_consent"`
		EndorsementConsentUpdatedAt *time.Time `json:"endorsement_consent_updated_at"`
		AvatarFrame                 string     `json:"avatar_frame"`
		AvatarEffect                string     `json:"equipped_explorer_effect"`
		CreatedAt                   time.Time  `json:"created_at"`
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
	earnedMap, reservedPeriodMap := fetchPeriodEarnedAndReserved(ctx, a.client, familyID, uids, loc, targetYear, targetMonth)
	defaultTarget := getDefaultMonthlyTarget(ctx, a.client)
	// Hoisted once: level-bonus map + ceiling for the effective cap (no per-member reads).
	_, capCeiling := getCapBonusConfig(ctx, a.client)
	// Inactivity tracking (read-only, cycle-aware) — reuse hoisted loc/days
	isActiveMap := make(map[string]bool, len(profs))
	for _, p := range profs {
		isActiveMap[p.UID] = p.IsActive
	}
	nowInTz := time.Now().In(loc)
	reqMonthStart := time.Date(targetYear, time.Month(targetMonth), 1, 0, 0, 0, 0, loc)
	reqMonthEnd := reqMonthStart.AddDate(0, 1, 0)
	periodStart := reqMonthStart
	periodEnd := reqMonthEnd
	periodStartStr := periodStart.Format("2006-01-02")
	periodEndStr := periodEnd.AddDate(0, 0, -1).Format("2006-01-02")
	today := nowInTz
	threshold := getAutoBlockThreshold(ctx, a.client)
	trackingMap := getInactivityTrackingWithBounds(ctx, a.client, uids, isActiveMap, periodStart, periodEnd, loc, today, periodStartStr, periodEndStr, threshold)
	payoutMap, _ := payout.GetEffectivePayoutConfigs(ctx, a.client, uids, time.Now())

	// Batch monthly targets / cap continuity history for users
	monthlyTargetsMap := make(map[string][]monthlyTargetRow, len(uids))
	mtParams := fmt.Sprintf("user_uid=in.(%s)&order=period_start.desc", strings.Join(uids, ","))
	if mtRaw, err := a.client.Get(ctx, "odyssey_member_monthly_targets", mtParams); err == nil && len(mtRaw) > 0 {
		var mtRows []monthlyTargetRow
		if err := json.Unmarshal(mtRaw, &mtRows); err == nil {
			for _, r := range mtRows {
				monthlyTargetsMap[r.UserUID] = append(monthlyTargetsMap[r.UserUID], r)
			}
		}
	}

	// Batch monthly adjustments for requested & historical periods
	adjMap := make(map[string]int, len(uids))
	adjHistoryMap := make(map[string]map[string]int, len(uids))
	adjParams := fmt.Sprintf("user_uid=in.(%s)&select=user_uid,period_year,period_month,deduction_amount", strings.Join(uids, ","))
	if adjRaw, err := a.client.Get(ctx, "odyssey_member_monthly_adjustments", adjParams); err == nil && len(adjRaw) > 0 {
		var adjRows []struct {
			UserUID         string `json:"user_uid"`
			PeriodYear      int    `json:"period_year"`
			PeriodMonth     int    `json:"period_month"`
			DeductionAmount int    `json:"deduction_amount"`
		}
		if err := json.Unmarshal(adjRaw, &adjRows); err == nil {
			for _, r := range adjRows {
				if (r.PeriodYear == 0 && r.PeriodMonth == 0) || (r.PeriodYear == targetYear && r.PeriodMonth == targetMonth) {
					adjMap[r.UserUID] = r.DeductionAmount
				}
				if r.PeriodYear > 0 && r.PeriodMonth > 0 {
					if adjHistoryMap[r.UserUID] == nil {
						adjHistoryMap[r.UserUID] = make(map[string]int)
					}
					adjHistoryMap[r.UserUID][fmt.Sprintf("%04d-%02d", r.PeriodYear, r.PeriodMonth)] = r.DeductionAmount
				}
			}
		}
	}

	// Batch submissions across users (serves wallet pending sum, period reserved fallback, and per-task opp simulation)
	pendingReservedMap := make(map[string]int, len(uids))
	subStatusByUserTask := make(map[string]map[int64]string, len(uids))
	hasRPCReserved := len(reservedPeriodMap) > 0
	subParams := fmt.Sprintf("user_uid=in.(%s)&select=id,task_id,user_uid,status,reserved_coins,reserved_period_year,reserved_period_month,created_at", strings.Join(uids, ","))
	if subRaw, err := a.client.Get(ctx, "odyssey_task_submissions", subParams); err == nil && len(subRaw) > 0 {
		var subRows []struct {
			ID                  int64     `json:"id"`
			TaskID              int64     `json:"task_id"`
			UserUID             string    `json:"user_uid"`
			Status              string    `json:"status"`
			ReservedCoins       int       `json:"reserved_coins"`
			ReservedPeriodYear  *int      `json:"reserved_period_year"`
			ReservedPeriodMonth *int      `json:"reserved_period_month"`
			CreatedAt           time.Time `json:"created_at"`
		}
		if err := json.Unmarshal(subRaw, &subRows); err == nil {
			for _, r := range subRows {
				if r.TaskID > 0 {
					if subStatusByUserTask[r.UserUID] == nil {
						subStatusByUserTask[r.UserUID] = make(map[int64]string)
					}
					subStatusByUserTask[r.UserUID][r.TaskID] = r.Status
				}
				if r.Status == "PENDING" && r.ReservedCoins > 0 {
					pendingReservedMap[r.UserUID] += r.ReservedCoins
					if !hasRPCReserved {
						if r.ReservedPeriodYear != nil && r.ReservedPeriodMonth != nil {
							if *r.ReservedPeriodYear == targetYear && *r.ReservedPeriodMonth == targetMonth {
								reservedPeriodMap[r.UserUID] += r.ReservedCoins
							}
						} else if r.CreatedAt.IsZero() || (!r.CreatedAt.Before(reqMonthStart) && r.CreatedAt.Before(reqMonthEnd)) {
							reservedPeriodMap[r.UserUID] += r.ReservedCoins
						}
					}
				}
			}
		}
	}

	// Fetch active family tasks for requested month to compute per-user earning opportunity
	var monthTasks []opportunityTask
	taskParams := fmt.Sprintf("family_id=eq.%s&active_date=gte.%s&active_date=lte.%s&is_active=eq.true&order=active_date.asc,step_order.asc,id.asc", familyID, periodStartStr, periodEndStr)
	if tRaw, err := a.client.Get(ctx, "odyssey_tasks", taskParams); err == nil && len(tRaw) > 0 {
		_ = json.Unmarshal(tRaw, &monthTasks)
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
	reqPeriodLabel := fmt.Sprintf("%04d-%02d", targetYear, targetMonth)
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
		reservedThisPeriod := reservedPeriodMap[p.UID]
		tr := trackingMap[p.UID]
		pc := payoutMap[p.UID]
		minVal := pc.MinimumWithdrawalCoins
		pcMin := &minVal

		incomeStatus, resolvedBaseCap, effCap, capSource, capConfirmed, inheritedFrom, monthlyHistory := resolveMemberMonthlyCapContinuity(
			monthlyTargetsMap[p.UID],
			p.Role,
			p.IncomeStatus,
			p.MonthlyEarningCap,
			targetYear,
			targetMonth,
			capCeiling,
			adjMap[p.UID],
			adjHistoryMap[p.UID],
		)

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

		joinDateStr := ""
		if !p.CreatedAt.IsZero() {
			joinDateStr = p.CreatedAt.In(loc).Format("2006-01-02")
		}
		memberEndorsementConsent := p.EndorsementConsent
		if memberEndorsementConsent == "" {
			memberEndorsementConsent = "PENDING"
		}
		eligibleMonthTasks := monthTasks
		if memberEndorsementConsent == "OPTED_OUT" {
			eligibleMonthTasks = make([]opportunityTask, 0, len(monthTasks))
			for _, mt := range monthTasks {
				if isEndorsement, _ := mt.Config["is_endorsement"].(bool); isEndorsement {
					continue
				}
				eligibleMonthTasks = append(eligibleMonthTasks, mt)
			}
		}
		opp := computePerUserOpportunity(
			p.UID, p.Role, incomeStatus, effCap, earned, reservedThisPeriod, joinDateStr, eligibleMonthTasks, subStatusByUserTask[p.UID],
		)

		items[i] = MemberView{
			UID:                           p.UID,
			FamilyID:                      p.FamilyID,
			ExplorerName:                  p.ExplorerName,
			Username:                      username,
			Role:                          p.Role,
			IsActive:                      p.IsActive,
			IncomeStatus:                  incomeStatus,
			Level:                         p.Level,
			XP:                            p.XP,
			Coins:                         p.Coins,
			MonthlyCoinTarget:             tgt,
			MonthlyEarningCap:             resolvedBaseCap,
			WalletBalanceCap:              walletCapPtr,
			PendingReservedCoins:          pendRes,
			PendingClaimsCoins:            pendClaims,
			WalletHeadroom:                walletHeadroomPtr,
			BaseEarningCap:                resolvedBaseCap,
			MonthlyAdjustment:             adjMap[p.UID],
			EffectiveEarningCap:           &effCap,
			EarnedThisPeriod:              earned,
			ReservedThisPeriod:            reservedThisPeriod,
			RemainingAllowance:            opp.RemainingAllowance,
			EarningStatus:                 eStatus,
			EarningLocked:                 eLocked,
			CapSource:                     capSource,
			CapPeriod:                     reqPeriodLabel,
			CapConfirmedForPeriod:         capConfirmed,
			InheritedFromPeriod:           inheritedFrom,
			MonthlyHistory:                monthlyHistory,
			EligibleTaskRewardTotal:       opp.EligibleTaskRewardTotal,
			OpenTaskRewardTotal:           opp.OpenTaskRewardTotal,
			OpenAutoRewardTotal:           opp.OpenAutoRewardTotal,
			OpenManualRewardTotal:         opp.OpenManualRewardTotal,
			ProjectedAdditionalAchievable: opp.ProjectedAdditionalAchievable,
			ProjectedAchievableThisMonth:  opp.ProjectedAchievableThisMonth,
			HistoricalExceededCap:         opp.HistoricalExceededCap,
			ScheduleGap:                   opp.ScheduleGap,
			ProjectedGap:                  opp.ProjectedGap,
			OpportunityStatus:             opp.OpportunityStatus,
			BlockedAt:                     p.BlockedAt,
			BlockedBy:                     p.BlockedBy,
			BlockReason:                   p.BlockReason,
			EndorsementConsent:            memberEndorsementConsent,
			EndorsementConsentUpdatedAt:   p.EndorsementConsentUpdatedAt,
			CurrentCycleStart:             tr.CurrentCycleStart,
			CurrentCycleEnd:               tr.CurrentCycleEnd,
			LastCompletedAt:               tr.LastCompletedAt,
			LastCompletedDate:             tr.LastCompletedDate,
			CompletedTasksCurrentCycle:    tr.Count,
			InactiveDays:                  tr.InactiveDays,
			HasCurrentCycleActivity:       tr.HasActivity,
			InactivityStatus:              tr.Status,
			PayoutFrequency:               string(pc.Frequency),
			MinimumWithdrawalCoins:        pcMin,
			PayoutConfigSource:            pc.Source,
			AvatarFrame:                   p.AvatarFrame,
			AvatarEffect:                  p.AvatarEffect,
			CreatedAt:                     p.CreatedAt,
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
		if *req.MonthlyEarningCap < 0 {
			shared.WriteJSONError(w, "monthly_earning_cap harus >= 0", http.StatusBadRequest)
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
	createBonusValue, createCeiling := getCapBonusConfig(ctx, a.client)
	if incomeStatus == "CONFIGURED" {
		if req.MonthlyEarningCap == nil || *req.MonthlyEarningCap <= 0 {
			shared.WriteJSONError(w, "monthly_earning_cap harus > 0 untuk status CONFIGURED", http.StatusBadRequest)
			return
		}
		if createCeiling >= 0 && *req.MonthlyEarningCap > createCeiling {
			shared.WriteJSONError(w, fmt.Sprintf("monthly_earning_cap (%d) melebihi ceiling global (%d)", *req.MonthlyEarningCap, createCeiling), http.StatusBadRequest)
			return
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

	_, createLoc := resolveTimezone(ctx, a.client)
	createNowInTz := time.Now().In(createLoc)
	createYear, createMonth := createNowInTz.Year(), int(createNowInTz.Month())
	createPeriodStr := fmt.Sprintf("%04d-%02d", createYear, createMonth)
	capConfirmed := false

	// Atomically persist current-month income configuration + audit log when configured on creation
	if role == "MEMBER" && (req.IncomeStatus != nil || req.MonthlyEarningCap != nil) {
		capRPC := map[string]any{
			"p_target_uid":    uid,
			"p_admin_uid":     claims.UID,
			"p_period_year":   createYear,
			"p_period_month":  createMonth,
			"p_income_status": incomeStatus,
			"p_reason":        "Initial member income configuration on creation",
		}
		if req.MonthlyEarningCap != nil {
			capRPC["p_monthly_cap"] = *req.MonthlyEarningCap
		}
		if _, rpcErr := a.client.RPC(ctx, "odyssey_admin_set_member_monthly_income_config", capRPC); rpcErr != nil {
			shared.WriteJSONError(w, "gagal menyimpan konfigurasi budget awal member: "+rpcErr.Error(), http.StatusBadRequest)
			return
		}
		capConfirmed = true
	} else if targetVal != nil {
		// Create current-period target history (best-effort)
		ps := time.Date(createYear, time.Month(createMonth), 1, 0, 0, 0, 0, createLoc).Format("2006-01-02")
		pe := time.Date(createYear, time.Month(createMonth)+1, 1, 0, 0, 0, 0, createLoc).Format("2006-01-02")
		_, _ = a.client.Mutate(ctx, http.MethodPost, "odyssey_member_monthly_targets", map[string]any{
			"user_uid":     uid,
			"period_start": ps,
			"period_end":   pe,
			"target":       *targetVal,
			"created_at":   now.Format(time.RFC3339),
		}, "")
	}
	// 7. Upsert payout config if any payout fields provided (best-effort)
	if req.PayoutFrequency != nil || req.MinimumWithdrawalCoins != nil || req.PayoutWeekday != nil || req.PayoutMonthStartDay != nil || req.PayoutMonthEndDay != nil {
		_ = upsertPayoutConfig(ctx, a.client, uid, req.PayoutFrequency, req.MinimumWithdrawalCoins, req.PayoutWeekday, req.PayoutMonthStartDay, req.PayoutMonthEndDay)
	}
	effPayout, _ := payout.GetEffectivePayoutConfig(ctx, a.client, uid, time.Now())
	minWd := effPayout.MinimumWithdrawalCoins
	capVal := req.MonthlyEarningCap
	createEffCap := computeEffectiveCapForConfig(role, incomeStatus, capVal, createCeiling, 0)
	_ = createBonusValue
	eStatus, eLocked := earningStatus(createEffCap, 0)
	capSource := "NOT_CONFIGURED"
	if capConfirmed {
		capSource = "MONTHLY_EXPLICIT"
	} else if incomeStatus == "DISABLED" {
		capSource = "DISABLED"
	}
	shared.WriteJSON(w, http.StatusCreated, MemberView{
		UID:                    uid,
		FamilyID:               familyID,
		ExplorerName:           req.ExplorerName,
		Username:               req.Username,
		Role:                   role,
		IsActive:               true,
		IncomeStatus:           incomeStatus,
		Level:                  1,
		XP:                     0,
		Coins:                  0,
		MonthlyCoinTarget:      targetVal,
		MonthlyEarningCap:      capVal,
		BaseEarningCap:         capVal,
		EffectiveEarningCap:    &createEffCap,
		EarnedThisPeriod:       0,
		EarningStatus:          eStatus,
		EarningLocked:          eLocked,
		CapSource:              capSource,
		CapPeriod:              createPeriodStr,
		CapConfirmedForPeriod:  capConfirmed,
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
		if *req.MonthlyEarningCap < 0 {
			shared.WriteJSONError(w, "monthly_earning_cap harus >= 0", http.StatusBadRequest)
			return
		}
	}
	if req.PeriodYear != nil && (*req.PeriodYear < 2024 || *req.PeriodYear > 2100) {
		shared.WriteJSONError(w, "period_year harus 2024..2100", http.StatusBadRequest)
		return
	}
	if req.PeriodMonth != nil && (*req.PeriodMonth < 1 || *req.PeriodMonth > 12) {
		shared.WriteJSONError(w, "period_month harus 1..12", http.StatusBadRequest)
		return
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
	if req.IncomeStatus != nil || req.MonthlyEarningCap != nil || req.PeriodYear != nil || req.PeriodMonth != nil {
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

		rpcName := "odyssey_admin_update_member_income_config"
		if req.PeriodYear != nil || req.PeriodMonth != nil {
			_, updLoc := resolveTimezone(ctx, a.client)
			nowUpd := time.Now().In(updLoc)
			pYear := nowUpd.Year()
			pMonth := int(nowUpd.Month())
			if req.PeriodYear != nil {
				pYear = *req.PeriodYear
			}
			if req.PeriodMonth != nil {
				pMonth = *req.PeriodMonth
			}
			rpcPayload["p_period_year"] = pYear
			rpcPayload["p_period_month"] = pMonth
			rpcName = "odyssey_admin_set_member_monthly_income_config"
		}

		if _, err := a.client.RPC(ctx, rpcName, rpcPayload); err != nil {
			errStr := err.Error()
			statusCode := http.StatusBadRequest
			if strings.Contains(errStr, "P0029") {
				statusCode = http.StatusConflict
			} else if strings.Contains(errStr, "P0003") {
				statusCode = http.StatusForbidden
			}
			shared.WriteJSONError(w, "gagal update budget earning: "+errStr, statusCode)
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
			ps := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc).Format("2006-01-02")
			pe := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, loc).Format("2006-01-02")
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
		viewYear, viewMonth := nowInTz.Year(), int(nowInTz.Month())
		if req.PeriodYear != nil {
			viewYear = *req.PeriodYear
		}
		if req.PeriodMonth != nil {
			viewMonth = *req.PeriodMonth
		}

		deduction := 0
		adjHistory := make(map[string]int)
		adjRaw, _ := a.client.Get(ctx, "odyssey_member_monthly_adjustments", fmt.Sprintf("user_uid=eq.%s&select=period_year,period_month,deduction_amount", targetUID))
		if len(adjRaw) > 0 {
			var adjRows []struct {
				PeriodYear      int `json:"period_year"`
				PeriodMonth     int `json:"period_month"`
				DeductionAmount int `json:"deduction_amount"`
			}
			if err := json.Unmarshal(adjRaw, &adjRows); err == nil {
				for _, r := range adjRows {
					if (r.PeriodYear == 0 && r.PeriodMonth == 0) || (r.PeriodYear == viewYear && r.PeriodMonth == viewMonth) {
						deduction = r.DeductionAmount
					}
					if r.PeriodYear > 0 && r.PeriodMonth > 0 {
						adjHistory[fmt.Sprintf("%04d-%02d", r.PeriodYear, r.PeriodMonth)] = r.DeductionAmount
					}
				}
			}
		}

		var mtRows []monthlyTargetRow
		if mtRaw, err := a.client.Get(ctx, "odyssey_member_monthly_targets", fmt.Sprintf("user_uid=eq.%s&order=period_start.desc", targetUID)); err == nil && len(mtRaw) > 0 {
			_ = json.Unmarshal(mtRaw, &mtRows)
		}

		_, capCeiling := getCapBonusConfig(ctx, a.client)
		resolvedStatus, resolvedCap, effCap, capSource, capConfirmed, inheritedFrom, monthlyHistory := resolveMemberMonthlyCapContinuity(
			mtRows, up.Role, incomeStatus, up.MonthlyEarningCap, viewYear, viewMonth, capCeiling, deduction, adjHistory,
		)

		earnedMap, reservedMap := fetchPeriodEarnedAndReserved(ctx, a.client, up.FamilyID, []string{targetUID}, loc, viewYear, viewMonth)
		earned := earnedMap[targetUID]
		reserved := reservedMap[targetUID]
		rem := effCap - earned - reserved
		if rem < 0 {
			rem = 0
		}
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
			IncomeStatus:           resolvedStatus,
			Level:                  up.Level,
			XP:                     up.XP,
			Coins:                  up.Coins,
			MonthlyCoinTarget:      tgt,
			MonthlyEarningCap:      resolvedCap,
			BaseEarningCap:         resolvedCap,
			MonthlyAdjustment:      deduction,
			EffectiveEarningCap:    &effCap,
			EarnedThisPeriod:       earned,
			ReservedThisPeriod:     reserved,
			RemainingAllowance:     rem,
			EarningStatus:          eStatus,
			EarningLocked:          eLocked,
			CapSource:              capSource,
			CapPeriod:              fmt.Sprintf("%04d-%02d", viewYear, viewMonth),
			CapConfirmedForPeriod:  capConfirmed,
			InheritedFromPeriod:    inheritedFrom,
			MonthlyHistory:         monthlyHistory,
			HistoricalExceededCap:  earned > effCap,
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
