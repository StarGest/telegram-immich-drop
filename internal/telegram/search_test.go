package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/crypto"

	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

func TestSearchPaging(t *testing.T) {
	l := i18n.Default()
	for _, total := range []int{0, 1, 9, 10, 11, 20, 21} {
		s := searchSession{radius: 100, ids: make([]string, total)}
		for {
			n := min(len(s.ids), 10)
			s.ids = s.ids[n:]
			s.shown += n
			_, markup := s.summary(l, n == 0)
			first := markup.InlineKeyboard[0][0]
			if len(s.ids) == 0 {
				if first.CallbackData != "s:250" || s.shown != total {
					t.Fatal(total, first)
				}
				break
			}
			if first.CallbackData != "s:more" || first.Text != l.T("search.more", min(len(s.ids), 10)) {
				t.Fatal(total, first)
			}
		}
	}
	for _, r := range []int{0, 5000} {
		s := searchSession{radius: r}
		_, markup := s.summary(l, true)
		if len(markup.InlineKeyboard) != 1 {
			t.Fatal(markup)
		}
	}
}

func TestSearchTextPages(t *testing.T) {
	b, _ := newTestBot(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Page, Size int }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if req.Page == 1 {
			fmt.Fprint(w, `{"assets":{"items":[`)
			for i := 0; i < req.Size; i++ {
				if i > 0 {
					fmt.Fprint(w, ",")
				}
				fmt.Fprintf(w, `{"id":"%d"}`, i)
			}
			fmt.Fprint(w, `],"nextPage":"2"}}`)
			return
		}
		fmt.Fprint(w, `{"assets":{"items":[{"id":"19"},{"id":"20"}]}}`)
	}))
	defer srv.Close()
	c := immich.New(srv.URL, b.logger).WithKey("test")
	s := searchSession{query: "test", seen: map[string]bool{}}
	for _, want := range []int{20, 11, 1} {
		if err := s.load(context.Background(), c, ""); err != nil || len(s.ids) != want {
			t.Fatalf("ids %v: %v", s.ids, err)
		}
		s.ids = s.ids[min(10, want):]
	}
}

func TestSearchLocationFlow(t *testing.T) {
	b, d := newTestBot(t)
	ctx := context.Background()
	var last, photos atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/timeline/buckets":
			fmt.Fprint(w, `[{"timeBucket":"2025-01-01"}]`)
		case r.URL.Path == "/api/timeline/bucket":
			fmt.Fprint(w, `{"id":["a","b"],"ownerId":["me","me"],"visibility":["timeline","timeline"],"isImage":[true,true],"isTrashed":[false,false],"latitude":[0,0.002],"longitude":[0,0],"fileCreatedAt":["2025-01-01T00:00:00Z","2025-01-01T00:00:00Z"]}`)
		case strings.HasSuffix(r.URL.Path, "/thumbnail"):
			fmt.Fprint(w, "jpeg")
		case strings.HasSuffix(r.URL.Path, "/sendPhoto"):
			photos.Add(1)
			fmt.Fprint(w, `{"ok":true,"result":{"message_id":55}}`)
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			fmt.Fprintf(w, `{"ok":true,"result":{"message_id":%d,"chat":{"id":1}}}`, last.Add(1))
		default:
			fmt.Fprint(w, `{"ok":true,"result":true}`)
		}
	}))
	defer srv.Close()
	var err error
	b.api, err = bot.New("1:test", bot.WithServerURL(srv.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	b.workCtx = ctx
	b.searches = map[int64]*searchSession{}
	b.immich = immich.New(srv.URL, b.logger)
	b.cipher, err = crypto.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	enc, err := b.cipher.Encrypt("test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.EnsureUser(ctx, 1, "test"); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{d.SetAllowed(ctx, 1, true), d.SetImmichKey(ctx, 1, enc, "test"), d.SetImmichUserID(ctx, 1, "me")} {
		if err != nil {
			t.Fatal(err)
		}
	}
	user, _, err := d.User(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	msg := &models.Message{Chat: models.Chat{ID: 1, Type: models.ChatTypePrivate}, From: &models.User{ID: 1}}
	b.handleSearch(ctx, msg, user, "", nil)
	if _, ok, err := d.PendingInput(ctx, 1, time.Now().Add(5*time.Minute)); err != nil || ok {
		t.Fatal("pending did not expire", err)
	}
	b.handleSearch(ctx, msg, user, "", nil)
	msg.Location = &models.Location{}
	b.handleLocation(ctx, msg, false)
	b.work.Wait()
	if _, ok, err := d.LastLocation(ctx, 1); err != nil || ok {
		t.Fatal("point stored", err)
	}
	if _, ok, err := d.PendingInput(ctx, 1, time.Now()); err != nil || ok {
		t.Fatal("pending after search", err)
	}
	click := func(id int, action string) string {
		cq := &models.CallbackQuery{}
		cq.Message.Message = &models.Message{ID: id, Chat: msg.Chat}
		return b.handleSearchCallback(ctx, cq, user, action)
	}
	if photos.Load() != 1 {
		t.Fatal("first page", photos.Load())
	}
	prev := int(last.Load())
	click(prev, "250")
	click(prev, "250")
	b.work.Wait()
	if photos.Load() != 2 || b.searches[1].shown != 2 {
		t.Fatal("expansion", photos.Load())
	}
	if click(prev, "500") == "" {
		t.Fatal("stale button accepted")
	}
	click(int(last.Load()), "cancel")
	if len(b.searches) != 0 {
		t.Fatal("session survived cancel")
	}
}

func TestSearchFinalCard(t *testing.T) {
	l := i18n.Default()
	s := searchSession{radius: 100, shown: 1, place: "Place", seen: map[string]bool{"a": true}}
	text, _ := s.summary(l, false)
	final := s.resultText(l)
	if !strings.Contains(text, l.T("search.expand")) || strings.Contains(final, l.T("search.expand")) || !strings.Contains(final, "Place") || strings.Contains(final, "%!") {
		t.Fatal(text, final)
	}
}
