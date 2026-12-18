package admin_tasks

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"odyssey/pkg/auth"
)

type recordingMockClient struct {
	mockSupabaseClient
	mutatedTables []string
	rpcCalls      []string
	rpcPayloads   []map[string]any
	customGet     func(ctx context.Context, table, params string) ([]byte, error)
	customRPC     func(ctx context.Context, fnName string, payload any) ([]byte, error)
}

func (m *recordingMockClient) Get(ctx context.Context, table string, params string) ([]byte, error) {
	if m.customGet != nil {
		return m.customGet(ctx, table, params)
	}
	return m.mockSupabaseClient.Get(ctx, table, params)
}

func (m *recordingMockClient) Mutate(ctx context.Context, method, table string, payload any, params string) ([]byte, error) {
	m.mutatedTables = append(m.mutatedTables, table)
	return m.mockSupabaseClient.Mutate(ctx, method, table, payload, params)
}

func (m *recordingMockClient) MutateAtomic(ctx context.Context, method, table string, payload any, params string, prefer string) ([]byte, error) {
	m.mutatedTables = append(m.mutatedTables, table)
	return m.mockSupabaseClient.MutateAtomic(ctx, method, table, payload, params, prefer)
}

func (m *recordingMockClient) RPC(ctx context.Context, fnName string, payload any) ([]byte, error) {
	m.rpcCalls = append(m.rpcCalls, fnName)
	if p, ok := payload.(map[string]any); ok {
		m.rpcPayloads = append(m.rpcPayloads, p)
	}
	if m.customRPC != nil {
		return m.customRPC(ctx, fnName, payload)
	}
	return m.mockSupabaseClient.RPC(ctx, fnName, payload)
}

func TestHandleUpdateAdminConfig_AtomicValidationAndRPCRouting(t *testing.T) {
	client := &recordingMockClient{
		mockSupabaseClient: mockSupabaseClient{
			getResp: []byte(`[{"key":"max_monthly_earning_cap_ceiling","value":"10000"},{"key":"default_monthly_earning_cap","value":"3320"}]`),
		},
	}
	api := NewAPI(client)
	claims := &auth.SessionClaims{UID: "admin-1", FamilyID: "fam-1", Role: "ADMIN"}

	// Partial-write regression: invalid default_monthly_earning_cap alongside ceiling must reject BEFORE writing ceiling
	req := httptest.NewRequest(http.MethodPost, "/api/admin/config", strings.NewReader(`{"max_monthly_earning_cap_ceiling":5000,"default_monthly_earning_cap":6000}`))
	req = req.WithContext(auth.ContextWithClaims(req.Context(), claims))
	rec := httptest.NewRecorder()
	api.Handler(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request, got %d", rec.Code)
	}
	if len(client.rpcCalls) > 0 || len(client.mutatedTables) > 0 {
		t.Fatalf("expected zero DB writes on validation failure, got rpc=%v mutate=%v", client.rpcCalls, client.mutatedTables)
	}

	// Routing max_monthly_earning_cap_ceiling & timezone through dedicated RPCs
	req2 := httptest.NewRequest(http.MethodPost, "/api/admin/config", strings.NewReader(`{"max_monthly_earning_cap_ceiling":8000,"timezone":"Asia/Makassar"}`))
	req2 = req2.WithContext(auth.ContextWithClaims(req2.Context(), claims))
	rec2 := httptest.NewRecorder()
	api.Handler(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rec2.Code, rec2.Body.String())
	}
	if len(client.rpcCalls) != 2 || client.rpcCalls[0] != "odyssey_admin_set_system_timezone" && client.rpcCalls[1] != "odyssey_admin_set_system_timezone" {
		t.Fatalf("expected ceiling and timezone RPC calls, got %v", client.rpcCalls)
	}

	// Ceiling RPC P0029 error maps to 409 Conflict
	client.rpcCalls = nil
	client.customRPC = func(ctx context.Context, fnName string, payload any) ([]byte, error) {
		if fnName == "odyssey_admin_set_global_earning_cap_ceiling" {
			return nil, errors.New("P0029: commitment exceeded")
		}
		return []byte("{}"), nil
	}
	req3 := httptest.NewRequest(http.MethodPost, "/api/admin/config", strings.NewReader(`{"max_monthly_earning_cap_ceiling":0,"default_monthly_earning_cap":0}`))
	req3 = req3.WithContext(auth.ContextWithClaims(req3.Context(), claims))
	rec3 := httptest.NewRecorder()
	api.Handler(rec3, req3)
	if rec3.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on P0029 ceiling reduction, got %d: %s", rec3.Code, rec3.Body.String())
	}
}

func TestHandleListTasks_MonthCoverageSummary(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	now := time.Now().In(loc)
	curMonth := now.Format("2006-01")
	firstDay := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc).Format("2006-01-02")

	client := &recordingMockClient{
		customGet: func(ctx context.Context, table, params string) ([]byte, error) {
			if table == "odyssey_system_config" {
				return json.Marshal([]map[string]string{{"value": "Asia/Jakarta"}})
			}
			if table == "odyssey_tasks" {
				return json.Marshal([]map[string]any{
					{"id": 1, "family_id": "fam-1", "active_date": firstDay, "is_active": true, "reward_coins": 100},
				})
			}
			return []byte("[]"), nil
		},
	}
	api := NewAPI(client)
	req := httptest.NewRequest(http.MethodGet, "/api/admin/tasks?month="+curMonth+"&summary=true", nil)
	req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.SessionClaims{UID: "admin-1", FamilyID: "fam-1", Role: "ADMIN"}))
	rec := httptest.NewRecorder()
	api.Handler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var res struct {
		Period              string   `json:"period"`
		CoveredDates        []string `json:"covered_dates"`
		MissingDatesToToday []string `json:"missing_dates_to_today"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if res.Period != curMonth || len(res.CoveredDates) != 1 || res.CoveredDates[0] != firstDay {
		t.Fatalf("unexpected coverage summary: %+v", res)
	}
	if now.Day() > 1 && len(res.MissingDatesToToday) != now.Day()-1 {
		t.Fatalf("expected %d missing dates up to today, got %d", now.Day()-1, len(res.MissingDatesToToday))
	}
}

func TestHandleDuplicateTask_BatchAndIdempotencyConflict(t *testing.T) {
	client := &recordingMockClient{
		customRPC: func(ctx context.Context, fnName string, payload any) ([]byte, error) {
			if fnName == "odyssey_admin_duplicate_task_to_dates" {
				p := payload.(map[string]any)
				if p["p_idempotency_key"] == "conflict-key" {
					return nil, errors.New("P0030: fingerprint mismatch")
				}
				return []byte(`{"success":true,"created_count":2,"skipped_count":0,"replayed":false,"items":[]}`), nil
			}
			return []byte("{}"), nil
		},
	}
	api := NewAPI(client)
	claims := &auth.SessionClaims{UID: "admin-1", FamilyID: "fam-1", Role: "ADMIN"}

	// Happy path batch duplicate
	req := httptest.NewRequest(http.MethodPost, "/api/admin/tasks/42/duplicate", strings.NewReader(`{"target_dates":["2026-12-02","2026-12-03"],"idempotency_key":"batch-1"}`))
	req = req.WithContext(auth.ContextWithClaims(req.Context(), claims))
	rec := httptest.NewRecorder()
	api.Handler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Idempotency payload mismatch -> 409 Conflict
	req2 := httptest.NewRequest(http.MethodPost, "/api/admin/tasks/42/duplicate", strings.NewReader(`{"target_dates":["2026-12-02"],"idempotency_key":"conflict-key"}`))
	req2 = req2.WithContext(auth.ContextWithClaims(req2.Context(), claims))
	rec2 := httptest.NewRecorder()
	api.Handler(rec2, req2)
	if rec2.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on P0030, got %d: %s", rec2.Code, rec2.Body.String())
	}
}
