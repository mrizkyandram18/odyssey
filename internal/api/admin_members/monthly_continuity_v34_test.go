package admin_members

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"odyssey/pkg/auth"
	"odyssey/pkg/shared"
)

func TestComputePerUserOpportunity_Scenarios(t *testing.T) {
	monthTasks := []opportunityTask{
		{ID: 1, Title: "Auto 1", TaskType: "VIDEO", EvaluationType: "AUTO", StepOrder: 1, ActiveDate: "2026-12-01", RewardCoins: 100, IsActive: true, TargetScope: "ALL"},
		{ID: 2, Title: "Manual 1", TaskType: "TEXT_RESPONSE", EvaluationType: "ADMIN_REVIEW", StepOrder: 2, ActiveDate: "2026-12-01", RewardCoins: 100, IsActive: true, TargetScope: "ALL"},
		{ID: 3, Title: "Personal C", TaskType: "VIDEO", EvaluationType: "AUTO", StepOrder: 1, ActiveDate: "2026-12-02", RewardCoins: 500, IsActive: true, TargetScope: "USER", TargetUserUID: "user_c"},
	}

	// Case 1: SUFFICIENT via AUTO partial clamp (rem=50, open Auto=100)
	oppSufficient := computePerUserOpportunity("user_a", "MEMBER", "CONFIGURED", 3200, 3150, 0, "2026-09-01", monthTasks[:1], nil)
	if oppSufficient.OpportunityStatus != "SUFFICIENT" || oppSufficient.ProjectedAdditionalAchievable != 50 || oppSufficient.ProjectedAchievableThisMonth != 3200 {
		t.Fatalf("expected SUFFICIENT(50, 3200), got %+v", oppSufficient)
	}

	// Case 2: GRANULARITY_BLOCKED (rem=50, open ADMIN_REVIEW=100 -> all-or-nothing 0)
	oppGran := computePerUserOpportunity("user_b", "MEMBER", "CONFIGURED", 3500, 3450, 0, "2026-09-01", monthTasks[1:2], nil)
	if oppGran.OpportunityStatus != "GRANULARITY_BLOCKED" || oppGran.ProjectedAdditionalAchievable != 0 || oppGran.ScheduleGap != 0 || oppGran.ProjectedGap != 50 {
		t.Fatalf("expected GRANULARITY_BLOCKED, got %+v", oppGran)
	}

	// Case 3: SHORTFALL + USER-scoped task inclusion for User C vs excluded for User A
	oppUserC := computePerUserOpportunity("user_c", "MEMBER", "CONFIGURED", 4000, 1000, 0, "2026-09-01", monthTasks, nil)
	if oppUserC.EligibleTaskRewardTotal != 700 || oppUserC.OpportunityStatus != "SHORTFALL" || oppUserC.ScheduleGap != 2300 {
		t.Fatalf("expected User C eligible=700, SHORTFALL, gap=2300, got %+v", oppUserC)
	}
	oppUserA := computePerUserOpportunity("user_a", "MEMBER", "CONFIGURED", 3200, 0, 0, "2026-09-01", monthTasks, nil)
	if oppUserA.EligibleTaskRewardTotal != 200 {
		t.Fatalf("expected User A eligible=200 (USER task for user_c excluded), got %d", oppUserA.EligibleTaskRewardTotal)
	}

	// Case 4: Historical exceeded cap (settled > effCap)
	oppHist := computePerUserOpportunity("user_d", "MEMBER", "CONFIGURED", 3000, 3500, 0, "2026-09-01", monthTasks, nil)
	if !oppHist.HistoricalExceededCap || oppHist.OpportunityStatus != "CAP_REACHED" || oppHist.ProjectedAchievableThisMonth != 3500 {
		t.Fatalf("expected historical_exceeded_cap=true, CAP_REACHED, total=3500, got %+v", oppHist)
	}
}

func TestResolveMemberMonthlyCapContinuity_RespectsDisabledAndCarryForward(t *testing.T) {
	// User had CONFIGURED=3500 in 2026-10, DISABLED in 2026-11, querying 2026-12 -> stays DISABLED (never resurrects 3500)
	rows := []monthlyTargetRow{
		{UserUID: "u_disabled", PeriodStart: "2026-10-01", IncomeStatus: "CONFIGURED", MonthlyEarningCap: intPtr(3500)},
		{UserUID: "u_disabled", PeriodStart: "2026-11-01", IncomeStatus: "DISABLED", MonthlyEarningCap: intPtr(0)},
	}
	effStatus, _, effCap, capSrc, confirmed, inheritedFrom, _ := resolveMemberMonthlyCapContinuity(rows, "MEMBER", "DISABLED", intPtr(0), 2026, 12, 10000, 0, nil)
	if effStatus != "DISABLED" || effCap != 0 || capSrc != "CARRIED_FORWARD" || confirmed || inheritedFrom != "2026-11" {
		t.Fatalf("expected DISABLED carried forward from 2026-11, got status=%s cap=%d src=%s confirmed=%v from=%s", effStatus, effCap, capSrc, confirmed, inheritedFrom)
	}

	// Carry-forward from CONFIGURED 4000 in 2026-11 -> 2026-12 unconfirmed
	rowsCfg := []monthlyTargetRow{
		{UserUID: "u_cfg", PeriodStart: "2026-11-01", IncomeStatus: "CONFIGURED", MonthlyEarningCap: intPtr(4000)},
	}
	effStatus, _, effCap, capSrc, confirmed, inheritedFrom, _ = resolveMemberMonthlyCapContinuity(rowsCfg, "MEMBER", "CONFIGURED", intPtr(4000), 2026, 12, 10000, 0, nil)
	if effStatus != "CONFIGURED" || effCap != 4000 || capSrc != "CARRIED_FORWARD" || confirmed || inheritedFrom != "2026-11" {
		t.Fatalf("expected CARRIED_FORWARD 4000 from 2026-11, got status=%s cap=%d src=%s confirmed=%v from=%s", effStatus, effCap, capSrc, confirmed, inheritedFrom)
	}

	// Ceiling = 0 clamps effective cap to 0
	_, _, effZero, _, _, _, _ := resolveMemberMonthlyCapContinuity(rowsCfg, "MEMBER", "CONFIGURED", intPtr(4000), 2026, 12, 0, 0, nil)
	if effZero != 0 {
		t.Fatalf("expected ceiling=0 to yield effCap=0, got %d", effZero)
	}
}

func TestHandleListMembers_IndependentCapsAndMonthlyCarryForward(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	now := time.Now().In(loc)
	prev := time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, loc)
	curStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc).Format("2006-01-02")
	prevStart := prev.Format("2006-01-02")

	mock := &rpcMockClient{
		mockSupabaseClient: mockSupabaseClient{
			getFunc: func(ctx context.Context, table string, params string) ([]byte, error) {
				switch table {
				case "odyssey_user_profiles":
					if strings.Contains(params, "select=uid,is_active") {
						return json.Marshal([]map[string]any{
							{"uid": "u_a", "is_active": true},
							{"uid": "u_b", "is_active": true},
							{"uid": "u_c", "is_active": true},
						})
					}
					if strings.Contains(params, "select=uid,password_hash") {
						return json.Marshal([]map[string]any{
							{"uid": "u_a", "password_hash": "h"},
							{"uid": "u_b", "password_hash": "h"},
							{"uid": "u_c", "password_hash": "h"},
						})
					}
					return json.Marshal([]map[string]any{
						{"uid": "u_a", "username": "a", "family_id": "fam_1", "explorer_name": "User A", "role": "MEMBER", "is_active": true, "income_status": "CONFIGURED", "monthly_earning_cap": 3200, "created_at": "2026-09-01T00:00:00Z"},
						{"uid": "u_b", "username": "b", "family_id": "fam_1", "explorer_name": "User B", "role": "MEMBER", "is_active": true, "income_status": "CONFIGURED", "monthly_earning_cap": 3500, "created_at": "2026-09-01T00:00:00Z"},
						{"uid": "u_c", "username": "c", "family_id": "fam_1", "explorer_name": "User C", "role": "MEMBER", "is_active": true, "income_status": "CONFIGURED", "monthly_earning_cap": 4000, "created_at": "2026-09-01T00:00:00Z"},
					})
				case "odyssey_member_monthly_targets":
					return json.Marshal([]monthlyTargetRow{
						{UserUID: "u_a", PeriodStart: curStart, IncomeStatus: "CONFIGURED", MonthlyEarningCap: intPtr(3200)},
						{UserUID: "u_b", PeriodStart: curStart, IncomeStatus: "CONFIGURED", MonthlyEarningCap: intPtr(3500)},
						{UserUID: "u_c", PeriodStart: prevStart, IncomeStatus: "CONFIGURED", MonthlyEarningCap: intPtr(4000)},
					})
				case "odyssey_system_config":
					if strings.Contains(params, "timezone") {
						return json.Marshal([]map[string]string{{"value": "Asia/Jakarta"}})
					}
					if strings.Contains(params, "max_monthly_earning_cap_ceiling") {
						return json.Marshal([]map[string]string{{"value": "10000"}})
					}
					return []byte("[]"), nil
				case "odyssey_tasks":
					return json.Marshal([]opportunityTask{
						{ID: 10, Title: "All Task", TaskType: "VIDEO", EvaluationType: "AUTO", StepOrder: 1, ActiveDate: curStart, RewardCoins: 3500, IsActive: true, TargetScope: "ALL"},
					})
				}
				return []byte("[]"), nil
			},
		},
		rpcFunc: func(ctx context.Context, fn string, payload any) ([]byte, error) {
			if fn == "odyssey_get_family_monthly_earning_summary" {
				return json.Marshal([]map[string]any{
					{"user_uid": "u_a", "earned_coins": 500, "reserved_coins": 200},
					{"user_uid": "u_b", "earned_coins": 0, "reserved_coins": 0},
					{"user_uid": "u_c", "earned_coins": 0, "reserved_coins": 0},
				})
			}
			return []byte("{}"), nil
		},
	}

	api := NewAPI(mock)
	req := httptest.NewRequest(http.MethodGet, "/api/admin/members", nil)
	req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.SessionClaims{UID: "admin_1", Role: "ADMIN", FamilyID: "fam_1"}))
	rec := httptest.NewRecorder()
	api.HandleListMembers(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp shared.PaginatedResponse[MemberView]
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if len(resp.Items) != 3 {
		t.Fatalf("expected 3 members, got %d", len(resp.Items))
	}
	byUID := map[string]MemberView{}
	for _, it := range resp.Items {
		byUID[it.UID] = it
	}
	if *byUID["u_a"].EffectiveEarningCap != 3200 || byUID["u_a"].ReservedThisPeriod != 200 || byUID["u_a"].RemainingAllowance != 2500 || !byUID["u_a"].CapConfirmedForPeriod {
		t.Fatalf("unexpected u_a view: %+v", byUID["u_a"])
	}
	if *byUID["u_b"].EffectiveEarningCap != 3500 || byUID["u_b"].OpportunityStatus != "SUFFICIENT" {
		t.Fatalf("unexpected u_b view: %+v", byUID["u_b"])
	}
	if *byUID["u_c"].EffectiveEarningCap != 4000 || byUID["u_c"].CapSource != "CARRIED_FORWARD" || byUID["u_c"].CapConfirmedForPeriod || byUID["u_c"].OpportunityStatus != "SHORTFALL" {
		t.Fatalf("unexpected u_c view: %+v", byUID["u_c"])
	}
}

func TestHandleUpdateMember_MonthlyPeriodAndP0029Conflict(t *testing.T) {
	var setCalled bool
	var calledPayload map[string]any
	mock := &rpcMockClient{
		mockSupabaseClient: mockSupabaseClient{
			getFunc: func(ctx context.Context, table string, params string) ([]byte, error) {
				if table == "odyssey_user_profiles" {
					return json.Marshal([]map[string]any{{
						"uid": "u1", "family_id": "fam_1", "role": "MEMBER", "is_active": true, "income_status": "CONFIGURED", "monthly_earning_cap": 4000,
					}})
				}
				return []byte("[]"), nil
			},
		},
		rpcFunc: func(ctx context.Context, fn string, payload any) ([]byte, error) {
			if fn == "odyssey_admin_set_member_monthly_income_config" {
				setCalled = true
				calledPayload, _ = payload.(map[string]any)
				if calledPayload["p_monthly_cap"] == 1000 {
					return nil, errors.New("P0029: komitmen melebihi cap baru")
				}
			}
			return []byte(`{"success":true}`), nil
		},
	}

	api := NewAPI(mock)
	yr, mo, capV, st := 2026, 12, 4000, "CONFIGURED"
	body, _ := json.Marshal(UpdateMemberRequest{PeriodYear: &yr, PeriodMonth: &mo, IncomeStatus: &st, MonthlyEarningCap: &capV})
	req := httptest.NewRequest(http.MethodPatch, "/api/admin/members/u1", bytes.NewReader(body))
	req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.SessionClaims{UID: "admin_1", Role: "ADMIN", FamilyID: "fam_1"}))
	rec := httptest.NewRecorder()
	api.HandleUpdateMember(rec, req, "u1")
	if rec.Code != http.StatusOK || !setCalled || calledPayload["p_period_year"] != 2026 || calledPayload["p_period_month"] != 12 {
		t.Fatalf("expected 200 and monthly RPC call, got %d setCalled=%v payload=%+v", rec.Code, setCalled, calledPayload)
	}

	// Verify P0029 maps to 409 Conflict
	lowCap := 1000
	body2, _ := json.Marshal(UpdateMemberRequest{PeriodYear: &yr, PeriodMonth: &mo, MonthlyEarningCap: &lowCap})
	req2 := httptest.NewRequest(http.MethodPatch, "/api/admin/members/u1", bytes.NewReader(body2))
	req2 = req2.WithContext(auth.ContextWithClaims(req2.Context(), &auth.SessionClaims{UID: "admin_1", Role: "ADMIN", FamilyID: "fam_1"}))
	rec2 := httptest.NewRecorder()
	api.HandleUpdateMember(rec2, req2, "u1")
	if rec2.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on P0029, got %d: %s", rec2.Code, rec2.Body.String())
	}
}

func intPtr(v int) *int { return &v }
