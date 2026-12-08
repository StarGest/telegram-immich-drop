package db

import (
	"context"
	"path/filepath"
	"testing"
)

func TestForgetAndRenameAlbum(t *testing.T) {
	ctx := context.Background()
	database, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = database.Close() }()

	if _, err := database.EnsureUser(ctx, 1, "u"); err != nil {
		t.Fatal(err)
	}
	if err := database.SetLastAlbum(ctx, 1, "a1", "Trip", 100); err != nil {
		t.Fatal(err)
	}
	if err := database.SetPeriodAlbum(ctx, 1, "a1", "Trip", 200); err != nil {
		t.Fatal(err)
	}
	if err := database.SetAlbumCtx(ctx, 1, "a1"); err != nil {
		t.Fatal(err)
	}
	if err := database.SetLinkCtx(ctx, 1, "l1"); err != nil {
		t.Fatal(err)
	}
	id, name := "a1", "Trip"
	batch, _, err := database.CreateBatchIfAbsent(ctx, Batch{
		TgID: 1, ChatID: 1, TargetTimestamp: 1, Timezone: "UTC", DateSource: "message",
		Status: BatchCompleted, AlbumID: &id, AlbumName: &name,
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := database.RenameAlbum(ctx, "a1", "Sea"); err != nil {
		t.Fatal(err)
	}
	u, _, _ := database.User(ctx, 1)
	b, _, _ := database.BatchByID(ctx, batch.BatchID)
	if u.LastAlbumName != "Sea" || u.PeriodAlbumName != "Sea" || b.AlbumName == nil || *b.AlbumName != "Sea" {
		t.Errorf("rename: user %q %q, batch %v", u.LastAlbumName, u.PeriodAlbumName, b.AlbumName)
	}
	if u.LinkCtx != "l1" {
		t.Errorf("link ctx = %q", u.LinkCtx)
	}

	if err := database.ForgetAlbum(ctx, "a1"); err != nil {
		t.Fatal(err)
	}
	u, _, _ = database.User(ctx, 1)
	b, _, _ = database.BatchByID(ctx, batch.BatchID)
	if u.LastAlbumID != "" || u.PeriodAlbumID != "" || u.PeriodAlbumUntil != 0 || u.AlbumCtx != "" || u.LinkCtx != "" {
		t.Errorf("user still holds the album: %+v", u)
	}
	if b.AlbumID != nil || b.AlbumName != nil {
		t.Errorf("batch still holds the album: %v %v", b.AlbumID, b.AlbumName)
	}
}

func TestMarkNotificationSent(t *testing.T) {
	ctx := context.Background()
	database, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = database.Close() }()

	if fresh, err := database.MarkNotificationSent(ctx, 1, "n1", 100); err != nil || !fresh {
		t.Fatalf("first mark: %v %v", fresh, err)
	}
	if fresh, _ := database.MarkNotificationSent(ctx, 1, "n1", 100); fresh {
		t.Error("second mark must not be fresh")
	}
	if fresh, _ := database.MarkNotificationSent(ctx, 2, "n1", 100); !fresh {
		t.Error("another user gets their own copy")
	}
	if err := database.PruneSentNotifications(ctx, 101); err != nil {
		t.Fatal(err)
	}
	if fresh, _ := database.MarkNotificationSent(ctx, 1, "n1", 100); !fresh {
		t.Error("pruned id must be fresh again")
	}
}
