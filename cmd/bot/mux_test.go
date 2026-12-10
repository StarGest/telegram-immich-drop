package main

import (
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/StarGest/telegram-immich-drop/internal/media"
	"github.com/StarGest/telegram-immich-drop/internal/tracker"
)

// mux panics on conflicting patterns, catch it before start
func TestRoutesDoNotConflict(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	mux := http.NewServeMux()
	media.New(nil, nil, nil, nil, nil, logger).Register(mux)
	tracker.New(nil, nil, 0, logger).Register(mux)
}
