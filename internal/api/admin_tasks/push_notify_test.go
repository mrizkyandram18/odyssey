package admin_tasks

import (
	"context"
	"strings"
	"testing"
	"time"

	"odyssey/pkg/db"
	"odyssey/pkg/push"
)

type fakeTaskNotifier struct {
	sent []sentTaskNotif
}

type sentTaskNotif struct {
	uid   string
	notif push.Notification
}

func (f *fakeTaskNotifier) SendToUser(_ context.Context, uid string, n push.Notification) error {
	f.sent = append(f.sent, sentTaskNotif{uid: uid, notif: n})
	return nil
}

type fakeMembersClient struct {
	db.SupabaseClient
	membersJSON string
	tasksJSON   string
	subsJSON    string
	logsJSON    string
	insertedLog bool
}

func (c *fakeMembersClient) Get(_ context.Context, table, params string) ([]byte, error) {
	switch table {
	case "odyssey_user_profiles":
		return []byte(c.membersJSON), nil
	case "odyssey_tasks":
		return []byte(c.tasksJSON), nil
	case "odyssey_task_submissions":
		return []byte(c.subsJSON), nil
	case "odyssey_push_logs":
		if c.logsJSON != "" {
			return []byte(c.logsJSON), nil
		}
		return []byte("[]"), nil
	default:
		_ = params
		return []byte("[]"), nil
	}
}

func (c *fakeMembersClient) MutateAtomic(_ context.Context, _ string, table string, _ any, _ string, _ string) ([]byte, error) {
	if table == "odyssey_push_logs" {
		c.insertedLog = true
	}
	return []byte("[]"), nil
}

func TestNotifyTaskCreated_UserScope(t *testing.T) {
	notifier := &fakeTaskNotifier{}
	api := NewAPI(&fakeMembersClient{})
	api.SetPushNotifier(notifier)

	sent := api.notifyTaskCreated(
		context.Background(),
		"fam_1",
		"USER",
		"usr_selvi",
		"Endorsement Daster: Promo Tahun Baru",
		"",
		75,
		true,
	)

	if sent != 1 || len(notifier.sent) != 1 {
		t.Fatalf("expected 1 push notification, got sent=%d len=%d", sent, len(notifier.sent))
	}
	got := notifier.sent[0]
	if got.uid != "usr_selvi" {
		t.Fatalf("expected uid usr_selvi, got %q", got.uid)
	}
	if got.notif.Title != "Tugas Baru Tersedia! 🎯" {
		t.Fatalf("unexpected title: %q", got.notif.Title)
	}
	if got.notif.Body != "Endorsement Daster: Promo Tahun Baru (+75 Koin)" {
		t.Fatalf("unexpected body: %q", got.notif.Body)
	}
	if got.notif.URL != "/#/" {
		t.Fatalf("unexpected URL: %q", got.notif.URL)
	}
}

func TestNotifyTaskCreated_AllScope(t *testing.T) {
	notifier := &fakeTaskNotifier{}
	api := NewAPI(&fakeMembersClient{
		membersJSON: `[{"uid":"u1"},{"uid":"u2"}]`,
	})
	api.SetPushNotifier(notifier)

	sent := api.notifyTaskCreated(
		context.Background(),
		"fam_1",
		"ALL",
		"",
		"Misi Harian Baru",
		"2099-01-01",
		50,
		true,
	)

	if sent != 2 || len(notifier.sent) != 2 {
		t.Fatalf("expected 2 push notifications, got sent=%d len=%d", sent, len(notifier.sent))
	}
	if notifier.sent[0].notif.Title != "Tugas Baru Dijadwalkan 📅" {
		t.Fatalf("expected scheduled title, got %q", notifier.sent[0].notif.Title)
	}
}

func TestNotifyTaskCreated_InactiveSkipped(t *testing.T) {
	notifier := &fakeTaskNotifier{}
	api := NewAPI(&fakeMembersClient{})
	api.SetPushNotifier(notifier)

	sent := api.notifyTaskCreated(
		context.Background(),
		"fam_1",
		"USER",
		"usr_selvi",
		"Draft Task",
		"",
		50,
		false,
	)

	if sent != 0 || len(notifier.sent) != 0 {
		t.Fatalf("expected 0 notifications for inactive task, got sent=%d len=%d", sent, len(notifier.sent))
	}
}

func TestNotifySubmissionVerified_Approved(t *testing.T) {
	notifier := &fakeTaskNotifier{}
	api := NewAPI(&fakeMembersClient{
		subsJSON:  `[{"user_uid":"usr_selvi","task_id":878}]`,
		tasksJSON: `[{"title":"Promo Tahun Baru","reward_coins":75}]`,
	})
	api.SetPushNotifier(notifier)

	api.notifySubmissionVerified(context.Background(), 501, "APPROVED", "")
	if len(notifier.sent) != 1 {
		t.Fatalf("expected 1 notification, got %d", len(notifier.sent))
	}
	if notifier.sent[0].notif.Title != "Tugas Disetujui! 🎉" {
		t.Fatalf("unexpected title: %q", notifier.sent[0].notif.Title)
	}
	if !strings.Contains(notifier.sent[0].notif.Body, "+75 Koin") {
		t.Fatalf("expected reward in body, got %q", notifier.sent[0].notif.Body)
	}
}

func TestNotifySubmissionVerified_RejectedWithNotes(t *testing.T) {
	notifier := &fakeTaskNotifier{}
	api := NewAPI(&fakeMembersClient{
		subsJSON:  `[{"user_uid":"usr_selvi","task_id":879}]`,
		tasksJSON: `[{"title":"Game Tunjuk Siapa","reward_coins":75}]`,
	})
	api.SetPushNotifier(notifier)

	api.notifySubmissionVerified(context.Background(), 502, "REJECTED", "Kamera agak jauh sedikit ya")
	if len(notifier.sent) != 1 {
		t.Fatalf("expected 1 notification, got %d", len(notifier.sent))
	}
	if notifier.sent[0].notif.Title != "Perlu Revisi 🔄" {
		t.Fatalf("unexpected title: %q", notifier.sent[0].notif.Title)
	}
	if !strings.Contains(notifier.sent[0].notif.Body, "Kamera agak jauh sedikit ya") {
		t.Fatalf("expected notes in body, got %q", notifier.sent[0].notif.Body)
	}
}

func TestRunDailyReminders_ConsolidatedAndDeduped(t *testing.T) {
	wib := time.FixedZone("WIB", 7*3600)
	evening := time.Date(2027, 1, 1, 19, 0, 0, 0, wib)

	// Member has 2 tasks: task 1 REJECTED (revision), task 2 unsubmitted
	client := &fakeMembersClient{
		membersJSON: `[{"uid":"usr_selvi","family_id":"fam_1"}]`,
		tasksJSON: `[
			{"id":1,"family_id":"fam_1","target_scope":"USER","target_user_uid":"usr_selvi"},
			{"id":2,"family_id":"fam_1","target_scope":"USER","target_user_uid":"usr_selvi"}
		]`,
		subsJSON: `[{"id":10,"task_id":1,"status":"REJECTED"}]`,
	}
	notifier := &fakeTaskNotifier{}
	api := NewAPI(client)
	api.SetPushNotifier(notifier)

	res, err := api.runDailyReminders(context.Background(), evening)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.SentCount != 1 || !client.insertedLog {
		t.Fatalf("expected 1 sent and log inserted, got %+v inserted=%v", res, client.insertedLog)
	}
	if notifier.sent[0].notif.Title != "Pengingat Tugas & Revisi ⏰" {
		t.Fatalf("unexpected title: %q", notifier.sent[0].notif.Title)
	}

	// Second run with dedupe log present should skip
	client.logsJSON = `[{"id":1}]`
	res2, err := api.runDailyReminders(context.Background(), evening)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res2.SentCount != 0 || res2.SkippedCount != 1 {
		t.Fatalf("expected deduped skip, got %+v", res2)
	}
}

func TestRunDailyReminders_QuietHoursSkipped(t *testing.T) {
	wib := time.FixedZone("WIB", 7*3600)
	lateNight := time.Date(2027, 1, 1, 22, 30, 0, 0, wib)
	api := NewAPI(&fakeMembersClient{})
	api.SetPushNotifier(&fakeTaskNotifier{})

	res, err := api.runDailyReminders(context.Background(), lateNight)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Skipped || res.Reason != "quiet_hours" {
		t.Fatalf("expected quiet_hours skip, got %+v", res)
	}
}
