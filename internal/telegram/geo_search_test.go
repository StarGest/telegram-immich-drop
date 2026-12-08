package telegram

import (
	"context"
	"testing"
)

func newGeoTestBot() *Bot {
	return &Bot{runtimes: make(map[int64]*batchRuntime)}
}

func TestGeoSearchCancelIsPerBatch(t *testing.T) {
	bot := newGeoTestBot()
	parent := context.Background()

	ctxA1, cancelA1, tokenA1 := bot.beginGeoSearch(parent, 1)
	defer cancelA1()
	ctxB, cancelB, _ := bot.beginGeoSearch(parent, 2)
	defer cancelB()

	if ctxA1.Err() != nil || ctxB.Err() != nil {
		t.Fatal("search started in one batch must not cancel another")
	}

	ctxA2, cancelA2, tokenA2 := bot.beginGeoSearch(parent, 1)
	defer cancelA2()
	if ctxA1.Err() == nil {
		t.Error("previous search of the same batch must be canceled")
	}
	if ctxA2.Err() != nil || ctxB.Err() != nil {
		t.Error("new searches must stay alive")
	}

	bot.finishGeoSearch(1, tokenA1)
	bot.cancelGeoSearch(1)
	if ctxA2.Err() == nil {
		t.Error("cancel must still interrupt the active search after stale finish")
	}
	if ctxB.Err() != nil {
		t.Error("other batch must not be interrupted")
	}

	bot.finishGeoSearch(1, tokenA2)
	bot.cancelGeoSearch(1)
}

func TestGeoSearchRateLimitShared(t *testing.T) {
}
