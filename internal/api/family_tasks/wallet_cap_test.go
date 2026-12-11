package family_tasks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"odyssey/pkg/auth"
)

func TestHandleGetToday_WalletHardCap(t *testing.T) {
	capVal := 3200
	profBytes, _ := json.Marshal([]map[string]any{
		{
			"uid":                 "mem-selvi-test",
			"family_id":           "fam-1",
			"role":                "MEMBER",
			"is_active":           true,
			"income_status":       "CONFIGURED",
			"monthly_earning_cap": 4637,
			"wallet_balance_cap":  capVal,
			"coins":               2960,
			"created_at":          "2026-08-31T17:19:58Z",
		},
	})
	tasksBytes, _ := json.Marshal([]TaskRecord{
		{ID: 1, FamilyID: "fam-1", Title: "Mission 1", TaskType: "MINI_GAME", StepOrder: 1, RewardCoins: 50, RewardXP: 100, IsActive: true},
	})
	subsBytes, _ := json.Marshal([]SubmissionRecord{
		{ID: 10, TaskID: 99, UserUID: "mem-selvi-test", Status: "PENDING", ReservedCoins: 240},
	})
	txsBytes, _ := json.Marshal([]map[string]any{
		{"amount": 100},
	})

	client := &mockSupabaseClient{
		getFunc: func(ctx context.Context, table string, params string) ([]byte, error) {
			switch table {
			case "odyssey_user_profiles":
				return profBytes, nil
			case "odyssey_tasks":
				return tasksBytes, nil
			case "odyssey_task_submissions":
				return subsBytes, nil
			case "odyssey_coin_transactions":
				return txsBytes, nil
			}
			return []byte("[]"), nil
		},
	}

	api := NewAPI(client)
	req := httptest.NewRequest(http.MethodGet, "/api/tasks/today", nil)
	ctx := auth.ContextWithClaims(req.Context(), &auth.SessionClaims{UID: "mem-selvi-test", FamilyID: "fam-1", Role: "MEMBER"})
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	api.HandleGetToday(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if resp["wallet_cap_reached"] != true {
		t.Errorf("expected wallet_cap_reached=true (2960 + 240 == 3200), got %v", resp["wallet_cap_reached"])
	}
	if resp["earning_locked"] != false {
		t.Errorf("expected monthly earning_locked=false (100 < 4637), got %v", resp["earning_locked"])
	}
	if int(resp["wallet_headroom"].(float64)) != 0 {
		t.Errorf("expected wallet_headroom=0, got %v", resp["wallet_headroom"])
	}
	if int(resp["pending_reserved_coins"].(float64)) != 240 {
		t.Errorf("expected pending_reserved_coins=240, got %v", resp["pending_reserved_coins"])
	}
	if !strings.Contains(w.Body.String(), `"earning_locked":true`) {
		t.Errorf("expected task item earning_locked=true when wallet headroom is 0")
	}
}

func TestHandleGetToday_WalletHardCapIncludesPendingClaims(t *testing.T) {
	capVal := 3200
	profBytes, _ := json.Marshal([]map[string]any{
		{
			"uid":                 "mem-selvi-test",
			"family_id":           "fam-1",
			"role":                "MEMBER",
			"is_active":           true,
			"income_status":       "CONFIGURED",
			"monthly_earning_cap": 4637,
			"wallet_balance_cap":  capVal,
			"coins":               2000,
			"created_at":          "2026-08-31T17:19:58Z",
		},
	})
	tasksBytes, _ := json.Marshal([]TaskRecord{
		{ID: 1, FamilyID: "fam-1", Title: "Mission 1", TaskType: "MINI_GAME", StepOrder: 1, RewardCoins: 50, RewardXP: 100, IsActive: true},
	})
	subsBytes, _ := json.Marshal([]SubmissionRecord{
		{ID: 10, TaskID: 99, UserUID: "mem-selvi-test", Status: "PENDING", ReservedCoins: 200},
	})
	claimsBytes, _ := json.Marshal([]map[string]any{
		{"coins_redeemed": 1000},
	})

	client := &mockSupabaseClient{
		getFunc: func(ctx context.Context, table string, params string) ([]byte, error) {
			switch table {
			case "odyssey_user_profiles":
				return profBytes, nil
			case "odyssey_tasks":
				return tasksBytes, nil
			case "odyssey_task_submissions":
				return subsBytes, nil
			case "odyssey_claims":
				return claimsBytes, nil
			case "odyssey_coin_transactions":
				return []byte("[]"), nil
			}
			return []byte("[]"), nil
		},
	}

	api := NewAPI(client)
	req := httptest.NewRequest(http.MethodGet, "/api/tasks/today", nil)
	ctx := auth.ContextWithClaims(req.Context(), &auth.SessionClaims{UID: "mem-selvi-test", FamilyID: "fam-1", Role: "MEMBER"})
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	api.HandleGetToday(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if resp["wallet_cap_reached"] != true {
		t.Errorf("expected wallet_cap_reached=true (2000 + 200 + 1000 == 3200), got %v", resp["wallet_cap_reached"])
	}
	if int(resp["pending_claims_coins"].(float64)) != 1000 {
		t.Errorf("expected pending_claims_coins=1000, got %v", resp["pending_claims_coins"])
	}
	if int(resp["wallet_headroom"].(float64)) != 0 {
		t.Errorf("expected wallet_headroom=0, got %v", resp["wallet_headroom"])
	}
}
