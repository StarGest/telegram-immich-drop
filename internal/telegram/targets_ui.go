package telegram

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

var errReplaceAsked = errors.New("telegram: replace question sent")

// an unanswered question is dropped after this, the closure holds the user and the batch
const replaceTTL = time.Hour

type replaceOp struct {
	run func(context.Context)
	at  time.Time
}

func (t *Bot) manualSet(ctx context.Context, client *immich.Client, batchID int64, f field, own bool) targetSet {
	return t.targets(ctx, client, batchID, f, targetOpts{own: own, dups: true})
}

// force adds the re-sent files whose value in immich is kept otherwise
func (t *Bot) writeSet(ctx context.Context, client *immich.Client, batchID int64, set targetSet, force bool, patch immich.AssetPatch) {
	patch.IDs = set.ids
	if force {
		patch.IDs = append(patch.IDs, set.protected...)
	}
	if err := client.UpdateAssets(ctx, patch); err != nil {
		t.logger.Warn("update assets failed", "batch_id", batchID, "err", err)
	}
}

// only re-sent files with their own value are left, a button press would do nothing, so ask
func (t *Bot) askReplace(ctx context.Context, l *i18n.Locale, batch db.Batch, f field, set targetSet, run func(context.Context)) bool {
	if len(set.ids) > 0 || len(set.protected) == 0 {
		return false
	}

	now := time.Now()
	t.replaceMu.Lock()
	for k, op := range t.replaceOps {
		if now.Sub(op.at) > replaceTTL {
			delete(t.replaceOps, k)
		}
	}
	t.replaceOps[replaceKey(batch.BatchID, f)] = replaceOp{run: run, at: now}
	t.replaceMu.Unlock()

	key := "bcb.replace_date"
	if f == fieldGeo {
		key = "bcb.replace_geo"
	}
	t.sendMarkup(ctx, batch.ChatID, l.T(key), kb(
		btn(l.T("bcb.btn_replace"), fmt.Sprintf("b:%d:repl:%d", batch.BatchID, f)),
		btn(l.T("bcb.btn_keep"), fmt.Sprintf("b:%d:repn:%d", batch.BatchID, f)),
	))
	return true
}

func replaceKey(batchID int64, f field) int64 { return batchID*2 + int64(f) }

func (t *Bot) takeReplace(batchID int64, raw string) (replaceOp, bool) {
	n, err := strconv.Atoi(raw)
	if err != nil {
		return replaceOp{}, false
	}
	key := replaceKey(batchID, field(n))
	t.replaceMu.Lock()
	defer t.replaceMu.Unlock()
	op, ok := t.replaceOps[key]
	delete(t.replaceOps, key)
	if ok && time.Since(op.at) > replaceTTL {
		return replaceOp{}, false
	}
	return op, ok
}

func (t *Bot) dropReplaces(batchID int64) {
	t.replaceMu.Lock()
	delete(t.replaceOps, replaceKey(batchID, fieldGeo))
	delete(t.replaceOps, replaceKey(batchID, fieldDate))
	t.replaceMu.Unlock()
}

// yes runs the stored change, no only removes the question
func (t *Bot) answerReplace(ctx context.Context, cq *models.CallbackQuery, l *i18n.Locale, batch db.Batch, raw string, yes bool, answer *string) {
	op, ok := t.takeReplace(batch.BatchID, raw)
	if m := cq.Message.Message; m != nil {
		if _, err := t.api.DeleteMessage(ctx, &bot.DeleteMessageParams{ChatID: m.Chat.ID, MessageID: m.ID}); err != nil {
			t.logger.Debug("delete question failed", "err", err)
		}
	}
	if !yes {
		return
	}
	if !ok {
		*answer = l.T("bcb.replace_stale")
		return
	}
	op.run(ctx)
}

func (t *Bot) redrawCard(ctx context.Context, batchID int64) {
	if fresh, ok, err := t.db.BatchByID(ctx, batchID); err == nil && ok {
		t.editCard(ctx, fresh)
	}
}
