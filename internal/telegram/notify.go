package telegram

import (
	"context"
	"sort"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

const (
	notifyInterval = 2 * time.Minute
	// older invites are not forwarded, so sent ids may be pruned after that
	notifyMaxAge   = 30 * 24 * time.Hour
	notifyKeepSent = 60 * 24 * time.Hour
)

func (t *Bot) runAlbumNotifier(ctx context.Context) {
	ticker := time.NewTicker(notifyInterval)
	defer ticker.Stop()
	for {
		t.pollAlbumInvites(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (t *Bot) pollAlbumInvites(ctx context.Context) {
	users, err := t.db.ListUsers(ctx)
	if err != nil {
		t.logger.Warn("notifier list users failed", "err", err)
		return
	}
	now := time.Now()
	for _, u := range users {
		if ctx.Err() != nil {
			return
		}
		if !u.IsAllowed && !t.cfg.IsAdmin(u.TgID) {
			continue
		}
		apiKey, err := t.userAPIKey(u)
		if err != nil {
			continue
		}
		// the first poll only marks the start, old bells in immich are not news
		if u.NotifySince == 0 {
			if err := t.db.SetNotifySince(ctx, u.TgID, now.Unix()); err != nil {
				t.logger.Warn("set notify since failed", "tg_id", u.TgID, "err", err)
			}
			continue
		}
		t.sendAlbumInvites(ctx, u, t.immich.WithKey(apiKey), now)
	}
	if err := t.db.PruneSentNotifications(ctx, now.Add(-notifyKeepSent).Unix()); err != nil {
		t.logger.Warn("prune notifications failed", "err", err)
	}
}

func (t *Bot) sendAlbumInvites(ctx context.Context, u db.User, c *immich.Client, now time.Time) {
	list, err := c.AlbumInvites(ctx)
	if err != nil {
		// a key without notification.read lands here on every poll
		t.logger.Debug("album invites failed", "tg_id", u.TgID, "err", err)
		return
	}
	sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.Before(list[j].CreatedAt) })

	l := t.loc(u)
	for _, n := range list {
		at := n.CreatedAt.Unix()
		if at <= u.NotifySince || n.CreatedAt.Before(now.Add(-notifyMaxAge)) || n.Data.AlbumID == "" {
			continue
		}
		fresh, err := t.db.MarkNotificationSent(ctx, u.TgID, n.ID, at)
		if err != nil {
			t.logger.Warn("mark notification failed", "tg_id", u.TgID, "err", err)
			return
		}
		if !fresh {
			continue
		}
		album, err := c.GetAlbum(ctx, n.Data.AlbumID)
		if err != nil {
			// removed from the album or the album is gone before the poll
			t.logger.Debug("invite album failed", "tg_id", u.TgID, "err", err)
			continue
		}
		by := ""
		if o, ok := album.Owner(); ok {
			by = o.DisplayName()
		}
		t.sendMarkup(ctx, u.TgID, inviteText(l, by, album.AlbumName), inviteKeyboard(l, album.ID, t.cfg.ImmichPublicURL))
		t.logger.Info("album invite sent", "tg_id", u.TgID, "album_id", album.ID)
	}
}

func inviteText(l *i18n.Locale, by, album string) string {
	if by == "" {
		return l.T("am.invite_anon", esc(album))
	}
	return l.T("am.invite", esc(by), esc(album))
}

func inviteKeyboard(l *i18n.Locale, albumID, publicURL string) *models.InlineKeyboardMarkup {
	row := []models.InlineKeyboardButton{{Text: l.T("am.btn_open"), CallbackData: "am:n:" + albumID}}
	if link := immich.AlbumLink(publicURL, albumID); link != "" {
		row = append(row, models.InlineKeyboardButton{Text: l.T("am.btn_open_immich"), URL: link})
	}
	return kb(row)
}
