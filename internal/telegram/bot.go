package telegram

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/config"
	"github.com/StarGest/telegram-immich-drop/internal/crypto"
	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/geo"
	"github.com/StarGest/telegram-immich-drop/internal/geocoder"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
	"github.com/StarGest/telegram-immich-drop/internal/medialink"
)

type Bot struct {
	api      *bot.Bot
	cfg      *config.Config
	db       *db.DB
	cipher   *crypto.Cipher
	immich   *immich.Client
	geocoder geocoder.Geocoder
	tz       *geo.Resolver
	logger   *slog.Logger
	username string

	workCtx    context.Context
	workCancel context.CancelFunc
	work       sync.WaitGroup

	downloadClient *http.Client

	spawnMu  sync.Mutex
	draining bool

	runtimesMu sync.Mutex
	runtimes   map[int64]*batchRuntime

	replaceMu  sync.Mutex
	replaceOps map[int64]replaceOp
	timers     map[int64]*time.Timer

	placesMu sync.Mutex
	places   map[string]placeEntry

	liveMu   sync.Mutex
	liveSeen map[string]liveEntry

	signer      *medialink.Signer
	inlineSlots slotSet
	inlineCache inlineCache

	searchMu sync.Mutex
	searches map[int64]*searchSession

	uploadSem chan struct{}

	faceMu       sync.Mutex
	faceSessions map[int64]*faceSession
}

func New(ctx context.Context, cfg *config.Config, database *db.DB, cipher *crypto.Cipher,
	immichClient *immich.Client, geocoderClient geocoder.Geocoder, resolver *geo.Resolver,
	logger *slog.Logger) (*Bot, error) {
	// uploads outlive the signal ctx, see drainWork
	workCtx, workCancel := context.WithCancel(context.WithoutCancel(ctx))

	t := &Bot{
		workCtx:        workCtx,
		workCancel:     workCancel,
		cfg:            cfg,
		db:             database,
		cipher:         cipher,
		immich:         immichClient,
		geocoder:       geocoderClient,
		tz:             resolver,
		logger:         logger,
		downloadClient: &http.Client{Timeout: 15 * time.Minute},
		runtimes:       make(map[int64]*batchRuntime),
		replaceOps:     make(map[int64]replaceOp),
		timers:         make(map[int64]*time.Timer),
		places:         make(map[string]placeEntry),
		searches:       make(map[int64]*searchSession),
		liveSeen:       make(map[string]liveEntry),
		signer:         medialink.NewSigner(cfg.MediaSigningSecret, cfg.MediaSigningSecretOld, medialink.DefaultBucket),
		inlineSlots:    newSlotSet(),
		uploadSem:      make(chan struct{}, max(1, cfg.MaxConcurrentUploads)),
		faceSessions:   make(map[int64]*faceSession),
	}

	api, err := bot.New(cfg.BotToken,
		bot.WithServerURL(cfg.TelegramAPIURL),
		bot.WithDefaultHandler(t.handleUpdate),
		bot.WithErrorsHandler(func(err error) {
			logger.Warn("telegram api error", "err", err)
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("telegram: init bot: %w", err)
	}
	t.api = api

	me, err := api.GetMe(ctx)
	if err != nil {
		return nil, fmt.Errorf("telegram: getMe: %w", err)
	}
	t.username = me.Username

	if err := t.setCommands(ctx); err != nil {
		logger.Warn("set commands failed", "err", err)
	}

	return t, nil
}

func (t *Bot) Start(ctx context.Context) {
	t.logger.Info("telegram bot started", "username", t.username)
	t.restoreBatches(ctx)
	go t.watchSearchPrompts(ctx)
	go t.runFileJanitor(ctx)
	go t.runAlbumNotifier(ctx)
	go t.runFaceJanitor(ctx)
	t.api.Start(ctx)
	// collecting batches stay open, restoreBatches closes them on the next start
	t.stopTimers()
	t.searchMu.Lock()
	for id := range t.searches {
		t.dropSearchLocked(id)
	}
	t.searchMu.Unlock()
	t.drainWork()
}

const shutdownGrace = 100 * time.Second

func (t *Bot) spawn(fn func(ctx context.Context)) {
	// a timer that fired just before stopTimers must not Add after Wait started
	t.spawnMu.Lock()
	defer t.spawnMu.Unlock()
	if t.draining {
		return
	}
	t.work.Add(1)
	go func() {
		defer t.work.Done()
		fn(t.workCtx)
	}()
}

func (t *Bot) drainWork() {
	t.spawnMu.Lock()
	t.draining = true
	t.spawnMu.Unlock()

	done := make(chan struct{})
	go func() {
		t.work.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(shutdownGrace):
		t.logger.Warn("shutdown grace expired, cancelling running uploads")
	}
	t.workCancel()
	<-done
}

func (t *Bot) commandList(l *i18n.Locale, admin bool) []models.BotCommand {
	cmds := []models.BotCommand{
		{Command: "start", Description: l.T("bot.cmd_start")},
		{Command: "settings", Description: l.T("bot.cmd_settings")},
		{Command: "status", Description: l.T("bot.cmd_status")},
		{Command: "albums", Description: l.T("bot.cmd_albums")},
		{Command: "search", Description: l.T("bot.cmd_search")},
		{Command: "face", Description: l.T("bot.cmd_face")},
		{Command: "help", Description: l.T("bot.cmd_help")},
		{Command: "forget", Description: l.T("bot.cmd_forget")},
	}
	if t.cfg.Debug {
		cmds = append(cmds, models.BotCommand{Command: "gpx", Description: l.T("bot.cmd_gpx")})
	}
	if admin {
		cmds = append(cmds,
			models.BotCommand{Command: "invite", Description: l.T("bot.cmd_invite")},
			models.BotCommand{Command: "users", Description: l.T("bot.cmd_users")},
			models.BotCommand{Command: "allow", Description: l.T("bot.cmd_allow")},
			models.BotCommand{Command: "deny", Description: l.T("bot.cmd_deny")},
		)
	}
	return cmds
}

// without a key the menu shows nothing but /start, every other command would only ask for the key
func (t *Bot) userCommands(user db.User) []models.BotCommand {
	if user.ImmichAPIKeyEnc == "" {
		return []models.BotCommand{{Command: "start", Description: t.loc(user).T("bot.cmd_start")}}
	}
	return t.commandList(t.loc(user), t.cfg.IsAdmin(user.TgID))
}

// chat scope wins over the default list, so a user with their own language gets their own menu
func (t *Bot) setUserCommands(ctx context.Context, user db.User) error {
	_, err := t.api.SetMyCommands(ctx, &bot.SetMyCommandsParams{
		Commands: t.userCommands(user),
		Scope:    &models.BotCommandScopeChat{ChatID: user.TgID},
	})
	return err
}

func (t *Bot) setCommands(ctx context.Context) error {
	if _, err := t.api.SetMyCommands(ctx, &bot.SetMyCommandsParams{
		Commands: t.commandList(i18n.Default(), false),
	}); err != nil {
		return err
	}

	users, err := t.db.ListUsers(ctx)
	if err != nil {
		return err
	}
	known := make(map[int64]bool, len(users))
	var firstErr error
	for _, u := range users {
		known[u.TgID] = true
		if u.Lang == "" && !t.cfg.IsAdmin(u.TgID) && u.ImmichAPIKeyEnc != "" {
			continue
		}
		if err := t.setUserCommands(ctx, u); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	for id := range t.cfg.AdminIDs {
		if known[id] {
			continue
		}
		if err := t.setUserCommands(ctx, db.User{TgID: id}); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (t *Bot) handleUpdate(ctx context.Context, b *bot.Bot, update *models.Update) {
	if iq := update.InlineQuery; iq != nil {
		t.handleInlineQuery(ctx, iq)
		return
	}
	if cq := update.CallbackQuery; cq != nil {
		if privateCallback(cq) && !t.muted(ctx, cq.From.ID) {
			t.handleCallback(ctx, cq)
		}
		return
	}
	edited := false
	msg := update.Message
	if msg == nil {
		msg = update.EditedMessage
		edited = msg != nil
	}
	// groups would leak the tracker token and settings to every member
	if msg == nil || msg.From == nil || msg.Chat.Type != models.ChatTypePrivate {
		return
	}
	// tg resends live location as edits; any other edit would run the message again
	if edited && msg.Location == nil {
		return
	}
	if t.muted(ctx, msg.From.ID) {
		// a key that lands during the mute must not stay in the chat
		if msg.Text != "" {
			t.deleteInputMessage(ctx, msg)
		}
		return
	}

	switch {
	case msg.Text != "":
		t.handleText(ctx, msg)
	case msg.Location != nil:
		t.handleLocation(ctx, msg, edited)
	case msg.Contact != nil:
		t.handleContact(ctx, msg)
	case isMediaMessage(msg):
		if p, ok, err := t.db.PendingInput(ctx, msg.From.ID, time.Now()); err == nil && ok && p.Kind == db.PendingSearch {
			t.dismissPrompt(ctx, p)
		}
		t.handleMedia(ctx, msg)
	}
}

func privateCallback(cq *models.CallbackQuery) bool {
	switch {
	case cq.Message.Message != nil:
		return cq.Message.Message.Chat.Type == models.ChatTypePrivate
	case cq.Message.InaccessibleMessage != nil:
		return cq.Message.InaccessibleMessage.Chat.ID == cq.From.ID
	}
	return false
}

func isMediaMessage(msg *models.Message) bool {
	return len(msg.Photo) > 0 || msg.Video != nil || msg.VideoNote != nil ||
		msg.Animation != nil || msg.Document != nil
}

func (t *Bot) authorize(ctx context.Context, msg *models.Message) (*db.User, bool) {
	from := msg.From
	l := i18n.Default()
	user, err := t.db.EnsureUser(ctx, from.ID, from.Username)
	if err != nil {
		t.logger.Error("ensure user failed", "tg_id", from.ID, "err", err)
		t.sendText(ctx, msg.Chat.ID, l.T("bot.internal_error"))
		return nil, false
	}

	if t.cfg.IsAdmin(from.ID) && !user.IsAllowed {
		if err := t.db.SetAllowed(ctx, from.ID, true); err == nil {
			user.IsAllowed = true
		}
	}

	if !user.IsAllowed {
		t.sendText(ctx, msg.Chat.ID, l.T("bot.no_access", from.ID))
		return nil, false
	}
	return &user, true
}

func (t *Bot) handleContact(ctx context.Context, msg *models.Message) {
	user, ok := t.gate(ctx, msg)
	if !ok {
		return
	}
	t.handleFaceContact(ctx, msg, *user)
}

func (t *Bot) sendText(ctx context.Context, chatID any, text string) *models.Message {
	msg, err := t.api.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:    chatID,
		Text:      text,
		ParseMode: models.ParseModeHTML,

		LinkPreviewOptions: noLinkPreview(),
	})
	if err != nil {
		t.logger.Warn("send message failed", "err", err)
		return nil
	}
	return msg
}

const ephemeralTTL = 20 * time.Second

func (t *Bot) sendEphemeral(ctx context.Context, chatID any, text string) {
	// tg has no toasts for command replies, a short lived hint is the closest thing
	t.deleteAfter(t.sendText(ctx, chatID, text))
}

func (t *Bot) deleteAfter(m *models.Message) {
	if m == nil {
		return
	}
	// not in t.work, otherwise every hint delays shutdown by its full ttl
	go func() {
		select {
		case <-t.workCtx.Done():
			return
		case <-time.After(ephemeralTTL):
		}
		t.deleteInputMessage(t.workCtx, m)
	}()
}

func (t *Bot) closeCard(ctx context.Context, msg *models.Message) {
	if msg == nil {
		return
	}
	_, err := t.api.DeleteMessage(ctx, &bot.DeleteMessageParams{
		ChatID:    msg.Chat.ID,
		MessageID: msg.ID,
	})
	if err == nil {
		return
	}
	// old messages survive delete, at least drop the buttons
	if _, err := t.api.EditMessageReplyMarkup(ctx, &bot.EditMessageReplyMarkupParams{
		ChatID:      msg.Chat.ID,
		MessageID:   msg.ID,
		ReplyMarkup: &models.InlineKeyboardMarkup{},
	}); err != nil {
		t.logger.Debug("close card failed", "err", err)
	}
}

func (t *Bot) sendCard(ctx context.Context, msg *models.Message, text string) *models.Message {
	params := &bot.SendMessageParams{
		ChatID:             msg.Chat.ID,
		Text:               text,
		ParseMode:          models.ParseModeHTML,
		LinkPreviewOptions: noLinkPreview(),
	}
	if msg.IsTopicMessage {
		params.MessageThreadID = msg.MessageThreadID
	}
	if msg.ID != 0 {
		params.ReplyParameters = &models.ReplyParameters{
			MessageID:                msg.ID,
			AllowSendingWithoutReply: true,
		}
	}

	m, err := t.api.SendMessage(ctx, params)
	if err != nil {
		t.logger.Warn("send card failed", "err", err)
		return nil
	}
	return m
}

func (t *Bot) sendMarkup(ctx context.Context, chatID any, text string, markup models.ReplyMarkup) *models.Message {
	msg, err := t.api.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:      chatID,
		Text:        text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: markup,

		LinkPreviewOptions: noLinkPreview(),
	})
	if err != nil {
		t.logger.Warn("send message failed", "err", err)
		return nil
	}
	return msg
}

func splitCommand(text string) (command, payload string) {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return "", ""
	}
	command = fields[0]
	if i := strings.Index(command, "@"); i > 0 {
		command = command[:i]
	}
	payload = strings.TrimSpace(strings.TrimPrefix(text, fields[0]))
	return strings.ToLower(command), payload
}

func noLinkPreview() *models.LinkPreviewOptions {
	disabled := true
	return &models.LinkPreviewOptions{IsDisabled: &disabled}
}

func esc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}
