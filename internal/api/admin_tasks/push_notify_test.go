package admin_tasks

import (
	"context"
	"testing"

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
}

func (c *fakeMembersClient) Get(_ context.Context, table, _ string) ([]byte, error) {
	if table == "odyssey_user_profiles" {
		return []byte(c.membersJSON), nil
	}
	return []byte("[]"), nil
}

func TestNotifyTaskCreated_UserScope(t *testing.T) {
	notifier := &fakeTaskNotifier{}
	api := NewAPI(&fakeMembersClient{})
	api.SetPushNotifier(notifier)

	api.notifyTaskCreated(
		context.Background(),
		"fam_1",
		"USER",
		"usr_selvi",
		"Endorsement Daster: Promo Tahun Baru",
		"",
		75,
		true,
	)

	if len(notifier.sent) != 1 {
		t.Fatalf("expected 1 push notification, got %d", len(notifier.sent))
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

	api.notifyTaskCreated(
		context.Background(),
		"fam_1",
		"ALL",
		"",
		"Misi Harian Baru",
		"2099-01-01",
		50,
		true,
	)

	if len(notifier.sent) != 2 {
		t.Fatalf("expected 2 push notifications, got %d", len(notifier.sent))
	}
	if notifier.sent[0].notif.Title != "Tugas Baru Dijadwalkan 📅" {
		t.Fatalf("expected scheduled title, got %q", notifier.sent[0].notif.Title)
	}
}

func TestNotifyTaskCreated_InactiveSkipped(t *testing.T) {
	notifier := &fakeTaskNotifier{}
	api := NewAPI(&fakeMembersClient{})
	api.SetPushNotifier(notifier)

	api.notifyTaskCreated(
		context.Background(),
		"fam_1",
		"USER",
		"usr_selvi",
		"Draft Task",
		"",
		50,
		false,
	)

	if len(notifier.sent) != 0 {
		t.Fatalf("expected 0 notifications for inactive task, got %d", len(notifier.sent))
	}
}
