package db

import (
	"context"
	"path/filepath"
	"testing"
)

func TestRefreshCountersOrigins(t *testing.T) {
	ctx := context.Background()
	database, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = database.Close() }()

	batch, _, err := database.CreateBatchIfAbsent(ctx, Batch{
		TgID:            1,
		ChatID:          1,
		TargetTimestamp: 1700000000,
		Timezone:        "UTC",
		DateSource:      "message",
		Status:          BatchCollecting,
		LastActivityAt:  1700000000,
	})
	if err != nil {
		t.Fatalf("create batch: %v", err)
	}

	assets := []BatchAsset{
		{FileUniqueID: "a", Kind: AssetPhoto, Status: AssetOK, GeoOrigin: OriginExif, DateOrigin: OriginExif},
		{FileUniqueID: "b", Kind: AssetPhoto, Status: AssetOK, GeoOrigin: OriginExif, DateOrigin: OriginOther},
		{FileUniqueID: "c", Kind: AssetPhoto, Status: AssetOK, GeoOrigin: OriginOther, DateOrigin: OriginOther},
		{FileUniqueID: "d", Kind: AssetPhoto, Status: AssetOK},
		{FileUniqueID: "e", Kind: AssetPhoto, Status: AssetFailed},
	}
	for _, a := range assets {
		a.BatchID = batch.BatchID
		if err := database.SaveAsset(ctx, a); err != nil {
			t.Fatalf("save asset %s: %v", a.FileUniqueID, err)
		}
	}

	if err := database.RefreshCounters(ctx, batch.BatchID); err != nil {
		t.Fatalf("refresh counters: %v", err)
	}

	got, ok, err := database.BatchByID(ctx, batch.BatchID)
	if err != nil || !ok {
		t.Fatalf("reload batch: ok=%v err=%v", ok, err)
	}

	if got.GeoExifCount != 2 || got.GeoOtherCount != 1 {
		t.Errorf("geo counters = exif %d, other %d; want 2, 1", got.GeoExifCount, got.GeoOtherCount)
	}
	if got.DateExifCount != 1 || got.DateOtherCount != 2 {
		t.Errorf("date counters = exif %d, other %d; want 1, 2", got.DateExifCount, got.DateOtherCount)
	}
	if got.PhotosCount != 5 || got.FailedCount != 1 {
		t.Errorf("photos %d, failed %d; want 5, 1", got.PhotosCount, got.FailedCount)
	}
}
