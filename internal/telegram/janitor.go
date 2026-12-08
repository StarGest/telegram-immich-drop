package telegram

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const orphanMaxAge = 24 * time.Hour

func (t *Bot) runFileJanitor(ctx context.Context) {
	t.cleanupOrphanFiles(orphanMaxAge)

	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			t.cleanupOrphanFiles(orphanMaxAge)
			t.purgeRuntimes()
		}
	}
}

func (t *Bot) cleanupOrphanFiles(maxAge time.Duration) {
	root := filepath.Join(telegramFilesRoot, t.cfg.BotToken)
	if !withinDir(root, telegramFilesRoot) || root == filepath.Clean(telegramFilesRoot) {
		return
	}
	if _, err := os.Stat(root); err != nil {
		return
	}

	cutoff := time.Now().Add(-maxAge)
	removed := 0

	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.HasSuffix(d.Name(), ".binlog") {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.ModTime().Before(cutoff) {
			return nil
		}
		if err := os.Remove(path); err != nil {
			t.logger.Warn("janitor: remove failed", "path", path, "err", err)
			return nil
		}
		removed++
		return nil
	})

	if removed > 0 {
		t.logger.Info("janitor: removed orphan files", "count", removed)
	}
}
