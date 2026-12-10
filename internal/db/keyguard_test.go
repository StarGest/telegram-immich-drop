package db

import (
	"context"
	"path/filepath"
	"testing"
)

func TestKeyTriesCountsAndLocks(t *testing.T) {
	ctx := context.Background()
	database, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = database.Close() }()

	if k, err := database.KeyTries(ctx, 7); err != nil || k != (KeyTries{}) {
		t.Fatalf("unknown user: %+v %v", k, err)
	}

	for want := 1; want <= 3; want++ {
		if got, err := database.BumpKeyFail(ctx, 7); err != nil || got != want {
			t.Fatalf("bump %d: got %d %v", want, got, err)
		}
	}
	if k, err := database.KeyTries(ctx, 7); err != nil || k.Fails != 3 || k.LockedUntil != 0 {
		t.Fatalf("after bumps: %+v %v", k, err)
	}

	if err := database.LockKey(ctx, 7, 1700000000); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if k, err := database.KeyTries(ctx, 7); err != nil || k.LockedUntil != 1700000000 || k.Fails != 3 {
		t.Fatalf("locked: %+v %v", k, err)
	}

	if err := database.ClearKeyTries(ctx, 7); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if k, err := database.KeyTries(ctx, 7); err != nil || k != (KeyTries{}) {
		t.Fatalf("cleared: %+v %v", k, err)
	}
	// a fresh streak starts at one again
	if got, err := database.BumpKeyFail(ctx, 7); err != nil || got != 1 {
		t.Fatalf("bump after clear: %d %v", got, err)
	}
}
