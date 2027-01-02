package family_tasks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"odyssey/pkg/auth"
)

type v34MockClient struct {
	getFunc    func(ctx context.Context, table, params string) ([]byte, error)
	mutateFunc func(ctx context.Context, method, table string, payload any, params string) ([]byte, error)
	rpcFunc    func(ctx context.Context, fnName string, payload any) ([]byte, error)
}

func (m *v34MockClient) Get(ctx context.Context, table, params string) ([]byte, error) {
	if m.getFunc != nil {
		return m.getFunc(ctx, table, params)
	}
	return []byte("[]"), nil
}
func (m *v34MockClient) Mutate(ctx context.Context, method, table string, payload any, params string) ([]byte, error) {
	if m.mutateFunc != nil {
		return m.mutateFunc(ctx, method, table, payload, params)
	}
	return []byte("{}"), nil
}
func (m *v34MockClient) MutateAtomic(ctx context.Context, method, table string, payload any, params string, prefer string) ([]byte, error) {
	return []byte("{}"), nil
}
func (m *v34MockClient) RPC(ctx context.Context, fnName string, payload any) ([]byte, error) {
	if m.rpcFunc != nil {
		return m.rpcFunc(ctx, fnName, payload)
	}
	return []byte("{}"), nil
}
func (m *v34MockClient) UploadStorage(ctx context.Context, bucket, path, contentType string, data []byte) (string, error) {
	return "", nil
}

func TestIsEarningHalted_ZeroCapHalts(t *testing.T) {
	client := &v34MockClient{
		getFunc: func(ctx context.Context, table, params string) ([]byte, error) {
			if table == "odyssey_user_profiles" {
				return json.Marshal([]map[string]any{{
					"uid": "u1", "role": "MEMBER", "income_status": "DISABLED", "monthly_earning_cap": 0,
				}})
			}
			return []byte("[]"), nil
		},
	}
	if !isEarningHalted(context.Background(), client, "u1") {
		t.Fatalf("expected isEarningHalted to return true when cap <= 0")
	}
}

func TestHandleGetToday_SameMonthCatchUpTasksAndPeriodIsolation(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	now := time.Now().In(loc)
	todayStr := now.Format("2006-01-02")
	prevYear, prevMonth := now.AddDate(0, -1, 0).Year(), int(now.AddDate(0, -1, 0).Month())
	curYear, curMonth := now.Year(), int(now.Month())
	yesterdayStr := now.AddDate(0, 0, -1).Format("2006-01-02")
	monthStartStr := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc).Format("2006-01-02")

	// Skip catch-up date assertion only if today is literally the 1st of the month
	hasCatchupDay := now.Day() > 1

	client := &v34MockClient{
		getFunc: func(ctx context.Context, table, params string) ([]byte, error) {
			switch table {
			case "odyssey_user_profiles":
				return json.Marshal([]map[string]any{{
					"uid": "u1", "family_id": "fam-1", "role": "MEMBER", "is_active": true,
					"income_status": "CONFIGURED", "monthly_earning_cap": 3200,
					"created_at": "2026-09-01T00:00:00Z",
				}})
			case "odyssey_system_config":
				if strings.Contains(params, "timezone") {
					return json.Marshal([]map[string]string{{"value": "Asia/Jakarta"}})
				}
				return []byte("[]"), nil
			case "odyssey_coin_transactions":
				// Include one settled tx from PREVIOUS month whose created_at is today (cross-month approval!)
				return json.Marshal([]map[string]any{
					{"amount": 500, "period_year": prevYear, "period_month": prevMonth, "created_at": time.Now().UTC().Format(time.RFC3339)},
					{"amount": 250, "period_year": curYear, "period_month": curMonth, "created_at": time.Now().UTC().Format(time.RFC3339)},
				})
			case "odyssey_tasks":
				tasks := []TaskRecord{
					{ID: 1, FamilyID: "fam-1", Title: "Today 1", TaskType: "TEXT_RESPONSE", EvaluationType: "ADMIN_REVIEW", StepOrder: 1, ActiveDate: todayStr, RewardCoins: 100, IsActive: true, TargetScope: "ALL"},
				}
				if hasCatchupDay {
					tasks = append(tasks,
						TaskRecord{ID: 2, FamilyID: "fam-1", Title: "Catchup Approved", TaskType: "VIDEO", EvaluationType: "AUTO", StepOrder: 1, ActiveDate: monthStartStr, RewardCoins: 100, IsActive: true, TargetScope: "ALL"},
						TaskRecord{ID: 3, FamilyID: "fam-1", Title: "Catchup Pending", TaskType: "TEXT_RESPONSE", EvaluationType: "ADMIN_REVIEW", StepOrder: 1, ActiveDate: yesterdayStr, RewardCoins: 150, IsActive: true, TargetScope: "ALL"},
						TaskRecord{ID: 4, FamilyID: "fam-1", Title: "Catchup Open", TaskType: "TEXT_RESPONSE", EvaluationType: "ADMIN_REVIEW", StepOrder: 2, ActiveDate: yesterdayStr, RewardCoins: 150, IsActive: true, TargetScope: "ALL"},
						TaskRecord{ID: 5, FamilyID: "fam-1", Title: "Other User Task", TaskType: "VIDEO", EvaluationType: "AUTO", StepOrder: 3, ActiveDate: yesterdayStr, RewardCoins: 500, IsActive: true, TargetScope: "USER", TargetUserUID: "u2"},
					)
				}
				return json.Marshal(tasks)
			case "odyssey_task_submissions":
				return json.Marshal([]SubmissionRecord{
					{ID: 101, TaskID: 2, UserUID: "u1", Status: "APPROVED", CoinsEarned: 100, CreatedAt: time.Now().UTC().Format(time.RFC3339)},
					{ID: 102, TaskID: 3, UserUID: "u1", Status: "PENDING", ReservedCoins: 150, ReservedPeriodYear: &curYear, ReservedPeriodMonth: &curMonth, CreatedAt: time.Now().UTC().Format(time.RFC3339)},
				})
			}
			return []byte("[]"), nil
		},
	}

	api := NewAPI(client)
	req := httptest.NewRequest(http.MethodGet, "/api/tasks/today", nil)
	req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.SessionClaims{UID: "u1", FamilyID: "fam-1", Role: "MEMBER"}))
	rec := httptest.NewRecorder()
	api.HandleGetToday(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Earned       int        `json:"earned"`
		Reserved     int        `json:"reserved"`
		Tasks        []TaskView `json:"tasks"`
		CatchupTasks []TaskView `json:"catchup_tasks"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Earned != 250 {
		t.Fatalf("expected earned=250 (prev-month cross-month settlement excluded), got %d", resp.Earned)
	}
	if resp.Reserved != 150 {
		t.Fatalf("expected reserved=150, got %d", resp.Reserved)
	}
	if hasCatchupDay {
		// Expect Catchup Pending (#3, status PENDING) + Catchup Open (#4, unlocked by #3 PENDING)
		// Task #2 APPROVED and Task #5 USER(u2) must be excluded.
		if len(resp.CatchupTasks) != 2 {
			t.Fatalf("expected 2 catchup_tasks, got %d: %+v", len(resp.CatchupTasks), resp.CatchupTasks)
		}
		if resp.CatchupTasks[0].ID != 3 || resp.CatchupTasks[0].Status != "PENDING" {
			t.Fatalf("expected first catchup task #3 PENDING, got %+v", resp.CatchupTasks[0])
		}
		if resp.CatchupTasks[1].ID != 4 || resp.CatchupTasks[1].Status != "UNLOCKED" {
			t.Fatalf("expected second catchup task #4 UNLOCKED, got %+v", resp.CatchupTasks[1])
		}
	}
}

func TestHandleSubmit_RejectsPreviousMonthAndFutureDates(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	now := time.Now().In(loc)
	prevMonthDate := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, 0, -1).Format("2006-01-02")
	futureDate := now.AddDate(0, 0, 2).Format("2006-01-02")

	for _, badDate := range []string{prevMonthDate, futureDate} {
		client := &v34MockClient{
			getFunc: func(ctx context.Context, table, params string) ([]byte, error) {
				if table == "odyssey_tasks" {
					return json.Marshal([]TaskRecord{{
						ID: 50, FamilyID: "fam-1", Title: "Out Of Window", TaskType: "VIDEO", EvaluationType: "AUTO",
						ActiveDate: badDate, RewardCoins: 100, IsActive: true, TargetScope: "ALL",
					}})
				}
				return []byte("[]"), nil
			},
		}
		api := NewAPI(client)
		req := httptest.NewRequest(http.MethodPost, "/api/tasks/50/submit", strings.NewReader(`{"submission_type":"AUTO_QUIZ","answers":{}}`))
		req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.SessionClaims{UID: "u1", FamilyID: "fam-1", Role: "MEMBER"}))
		rec := httptest.NewRecorder()
		api.HandleSubmit(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for active_date=%s, got %d: %s", badDate, rec.Code, rec.Body.String())
		}
	}
}

func TestHandleGetToday_EndorsementConsentFiltering(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	now := time.Now().In(loc)
	todayStr := now.Format("2006-01-02")

	buildClient := func(consent string) *v34MockClient {
		return &v34MockClient{
			getFunc: func(ctx context.Context, table, params string) ([]byte, error) {
				switch table {
				case "odyssey_user_profiles":
					return json.Marshal([]map[string]any{{
						"uid": "u1", "family_id": "fam-1", "role": "MEMBER", "is_active": true,
						"income_status": "CONFIGURED", "monthly_earning_cap": 3200,
						"endorsement_consent": consent,
						"created_at":          "2026-09-01T00:00:00Z",
					}})
				case "odyssey_tasks":
					return json.Marshal([]map[string]any{
						{
							"id": 10, "family_id": "fam-1", "title": "Normal Task", "task_type": "VIDEO",
							"evaluation_type": "AUTO", "step_order": 1, "active_date": todayStr,
							"reward_coins": 50, "reward_xp": 100, "is_active": true, "target_scope": "ALL",
							"config": map[string]any{},
						},
						{
							"id": 20, "family_id": "fam-1", "title": "Deodorant Endorse", "task_type": "PHOTO_UPLOAD",
							"evaluation_type": "ADMIN_REVIEW", "step_order": 2, "active_date": todayStr,
							"reward_coins": 100, "reward_xp": 100, "is_active": true, "target_scope": "ALL",
							"config": map[string]any{"is_endorsement": true, "endorsement_label": "FreshShield"},
						},
					})
				}
				return []byte("[]"), nil
			},
		}
	}

	// OPTED_OUT must hide endorsement tasks while keeping regular tasks and has_endorsement_tasks=true
	apiOut := NewAPI(buildClient("OPTED_OUT"))
	req := httptest.NewRequest(http.MethodGet, "/api/tasks/today", nil)
	req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.SessionClaims{UID: "u1", FamilyID: "fam-1", Role: "MEMBER"}))
	rec := httptest.NewRecorder()
	apiOut.HandleGetToday(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var outResp struct {
		Tasks               []TaskView `json:"tasks"`
		EndorsementConsent  string     `json:"endorsement_consent"`
		HasEndorsementTasks bool       `json:"has_endorsement_tasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &outResp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if outResp.EndorsementConsent != "OPTED_OUT" || !outResp.HasEndorsementTasks {
		t.Fatalf("unexpected consent/has_endorsement_tasks: %+v", outResp)
	}
	if len(outResp.Tasks) != 1 || outResp.Tasks[0].ID != 10 {
		t.Fatalf("expected only normal task ID=10 when OPTED_OUT, got %+v", outResp.Tasks)
	}

	// OPTED_IN must include endorsement tasks
	apiIn := NewAPI(buildClient("OPTED_IN"))
	rec2 := httptest.NewRecorder()
	apiIn.HandleGetToday(rec2, req)
	var inResp struct {
		Tasks []TaskView `json:"tasks"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &inResp)
	if len(inResp.Tasks) != 2 {
		t.Fatalf("expected 2 tasks when OPTED_IN, got %d", len(inResp.Tasks))
	}
}

func TestHandleSetEndorsementConsent_AndSubmitEnforcement(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	todayStr := time.Now().In(loc).Format("2006-01-02")

	var savedConsent string
	client := &v34MockClient{
		mutateFunc: func(ctx context.Context, method, table string, payload any, params string) ([]byte, error) {
			if table == "odyssey_user_profiles" {
				if m, ok := payload.(map[string]any); ok {
					savedConsent, _ = m["endorsement_consent"].(string)
				}
			}
			return []byte("{}"), nil
		},
		getFunc: func(ctx context.Context, table, params string) ([]byte, error) {
			if table == "odyssey_tasks" {
				return json.Marshal([]TaskRecord{{
					ID: 797, FamilyID: "fam-1", Title: "Endorse", TaskType: "PHOTO_UPLOAD",
					EvaluationType: "ADMIN_REVIEW", ActiveDate: todayStr, RewardCoins: 100, IsActive: true, TargetScope: "ALL",
					Config: map[string]any{"is_endorsement": true},
				}})
			}
			if table == "odyssey_user_profiles" {
				return json.Marshal([]map[string]any{{"endorsement_consent": savedConsent}})
			}
			return []byte("[]"), nil
		},
	}

	api := NewAPI(client)

	// Invalid consent rejected
	badReq := httptest.NewRequest(http.MethodPost, "/api/tasks/endorsement-consent", strings.NewReader(`{"consent":"MAYBE"}`))
	badReq = badReq.WithContext(auth.ContextWithClaims(badReq.Context(), &auth.SessionClaims{UID: "u1", FamilyID: "fam-1", Role: "MEMBER"}))
	badRec := httptest.NewRecorder()
	api.Handler(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid consent, got %d", badRec.Code)
	}

	// Valid OPTED_OUT saved and blocks submission with 403
	outReq := httptest.NewRequest(http.MethodPost, "/api/tasks/endorsement-consent", strings.NewReader(`{"consent":"OPTED_OUT"}`))
	outReq = outReq.WithContext(auth.ContextWithClaims(outReq.Context(), &auth.SessionClaims{UID: "u1", FamilyID: "fam-1", Role: "MEMBER"}))
	outRec := httptest.NewRecorder()
	api.Handler(outRec, outReq)
	if outRec.Code != http.StatusOK || savedConsent != "OPTED_OUT" {
		t.Fatalf("expected 200 and saved OPTED_OUT, got %d saved=%q", outRec.Code, savedConsent)
	}

	subReq := httptest.NewRequest(http.MethodPost, "/api/tasks/797/submit", strings.NewReader(`{"submission_type":"MANUAL_VERIFY","payload":{"file_url":"https://example.com/a.jpg"}}`))
	subReq = subReq.WithContext(auth.ContextWithClaims(subReq.Context(), &auth.SessionClaims{UID: "u1", FamilyID: "fam-1", Role: "MEMBER"}))
	subRec := httptest.NewRecorder()
	api.HandleSubmit(subRec, subReq)
	if subRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when submitting endorsement task after OPTED_OUT, got %d: %s", subRec.Code, subRec.Body.String())
	}
}
