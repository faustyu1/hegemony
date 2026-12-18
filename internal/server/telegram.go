package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mymmrac/telego"
)

type tgUserMeta struct {
	ID           int64  `json:"id"`
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	Username     string `json:"username"`
	PhotoURL     string `json:"photo_url"`
	IsPremium    bool   `json:"is_premium"`
	LanguageCode string `json:"language_code"`
}

func verifiedUserMeta(raw, token string, now time.Time) tgUserMeta {
	if token == "" || len(raw) > 16384 {
		return tgUserMeta{}
	}
	fields, err := url.ParseQuery(raw)
	if err != nil {
		return tgUserMeta{}
	}
	hash, err := hex.DecodeString(fields.Get("hash"))
	if err != nil || len(hash) != sha256.Size {
		return tgUserMeta{}
	}
	lines := []string{}
	for name, values := range fields {
		if len(values) != 1 || strings.ContainsAny(name, "\r\n=") || strings.ContainsAny(values[0], "\r\n") {
			return tgUserMeta{}
		}
		if name != "hash" {
			lines = append(lines, name+"="+values[0])
		}
	}
	sort.Strings(lines)
	key := hmac.New(sha256.New, []byte("WebAppData"))
	key.Write([]byte(token))
	mac := hmac.New(sha256.New, key.Sum(nil))
	mac.Write([]byte(strings.Join(lines, "\n")))
	if !hmac.Equal(mac.Sum(nil), hash) {
		return tgUserMeta{}
	}
	date, err := strconv.ParseInt(fields.Get("auth_date"), 10, 64)
	if err != nil || date > now.Unix()+30 || date < now.Unix()-86400 {
		return tgUserMeta{}
	}
	var user tgUserMeta
	if json.Unmarshal([]byte(fields.Get("user")), &user) != nil || user.ID <= 0 {
		return tgUserMeta{}
	}
	return user
}

// https://core.telegram.org/bots/webapps#validating-data-received-via-the-mini-app
func verifiedUser(raw, token string, now time.Time) int64 {
	return verifiedUserMeta(raw, token, now).ID
}

func (s *Server) syncTelegramProfile(ctx context.Context, actor int64, u tgUserMeta) {
	if actor <= 0 {
		return
	}
	username := strings.TrimPrefix(strings.TrimSpace(u.Username), "@")
	if len([]rune(username)) > 48 {
		username = string([]rune(username)[:48])
	}
	display := strings.TrimSpace(u.FirstName + " " + u.LastName)
	if len([]rune(display)) > 48 {
		display = string([]rune(display)[:48])
	}
	if display == "" {
		display = username
	}
	lang := strings.ToLower(strings.TrimSpace(u.LanguageCode))
	if len(lang) > 8 {
		lang = lang[:8]
	}
	photoURL := strings.TrimSpace(u.PhotoURL)
	if photoURL != "" {
		parsed, err := url.Parse(photoURL)
		if err != nil || len(photoURL) > 512 || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
			photoURL = ""
		}
	}
	hasAvatar := photoURL != ""
	_, _ = s.Pool.Exec(ctx, `UPDATE profiles
		SET telegram_username = CASE WHEN $2<>'' THEN $2 ELSE telegram_username END,
		    display_name = CASE WHEN $3<>'' THEN $3 ELSE display_name END,
		    has_avatar = has_avatar OR $4,
		    avatar_url = CASE WHEN $7<>'' THEN $7 ELSE avatar_url END,
		    is_premium = is_premium OR $5,
		    language_code = CASE WHEN $6<>'' THEN $6 ELSE language_code END
		WHERE id=$1`, actor, username, display, hasAvatar, u.IsPremium, lang, photoURL)
}

func (s *Server) telegramProfile(ctx context.Context, raw string) (int64, error) {
	u := verifiedUserMeta(raw, s.BotToken, s.now())
	if u.ID == 0 {
		return 0, problem{"profile", "Откройте игру заново из Telegram.", 401}
	}
	id, err := s.linkedProfile(ctx, u.ID)
	if err == nil {
		s.syncTelegramProfile(ctx, id, u)
	}
	return id, err
}
func (s *Server) linkedProfile(ctx context.Context, tg int64) (int64, error) {
	var id int64
	err := s.Pool.QueryRow(ctx, "SELECT actor FROM player_links WHERE telegram_id=$1", tg).Scan(&id)
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", -tg); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, "SELECT actor FROM player_links WHERE telegram_id=$1", tg).Scan(&id)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var digest [32]byte
		rand.Read(digest[:])
		if err := tx.QueryRow(ctx, "INSERT INTO profiles(digest) VALUES($1) RETURNING id", digest[:]).Scan(&id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO player_links VALUES($1,$2)", id, tg)
		return err
	})
	return id, err
}

type messenger interface {
	SendMessage(context.Context, *telego.SendMessageParams) (*telego.Message, error)
	SendPhoto(context.Context, *telego.SendPhotoParams) (*telego.Message, error)
}

func (s *Server) topText(ctx context.Context, short bool) (string, error) {
	raw, err := s.campaignRead(ctx, 0, "ranking")
	if err != nil {
		return "", err
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return "", err
	}
	type ranked struct {
		Name   string
		Points int64
	}
	var board struct {
		Countries, Alliances []ranked
		Final                bool
	}
	if err = json.Unmarshal(encoded, &board); err != nil {
		return "", err
	}
	title := "Страны"
	if board.Final {
		title = "Итоги сезона"
	}
	var b strings.Builder
	write := func(title string, items []ranked) {
		b.WriteString(title)
		for i, c := range items[:min(5, len(items))] {
			fmt.Fprintf(&b, "\n%d. %s · %d", i+1, c.Name, c.Points)
		}
	}
	write(title, board.Countries)
	if !short && len(board.Alliances) > 0 {
		write("\n\nАльянсы", board.Alliances)
	}
	return b.String(), nil
}
func (s *Server) botCommand(ctx context.Context, bot messenger, base string, chat int64, text string) error {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	action, _, _ := strings.Cut(words[0], "@")
	if action != "/start" {
		return nil
	}
	dest := telego.ChatID{ID: chat}
	entry, err := url.Parse(base)
	if err != nil {
		return err
	}
	if len(words) == 2 && chat > 0 {
		query := entry.Query()
		switch {
		case strings.HasPrefix(words[1], "room_") && validRoomCode.MatchString(strings.ToLower(words[1][5:])):
			query.Set("room", strings.ToLower(words[1][5:]))
		case strings.HasPrefix(words[1], "join_") && len(words[1]) == 37:
			query.Set("join", words[1][5:])
		}
		entry.RawQuery = query.Encode()
	}
	var rows [][]telego.InlineKeyboardButton
	if chat > 0 {
		rows = [][]telego.InlineKeyboardButton{
			{{Text: "Открыть Гегемонию", WebApp: &telego.WebAppInfo{URL: entry.String()}}},
			{{Text: "Открыть в браузере", URL: entry.String()}},
		}
	} else {
		rows = [][]telego.InlineKeyboardButton{
			{{Text: "Открыть в Telegram", URL: "https://t.me/" + s.BotName + "?startapp"}},
			{{Text: "Открыть в браузере", URL: entry.String()}},
		}
	}
	_, err = bot.SendMessage(ctx, &telego.SendMessageParams{
		ChatID:      dest,
		Text:        "Гегемония — создавайте комнаты, настраивайте карту мира и ведите державу к победе.",
		ReplyMarkup: &telego.InlineKeyboardMarkup{InlineKeyboard: rows},
	})
	return err
}

func (s *Server) deliverInRoom(ctx context.Context, bot messenger, publicChat int64, prefix string) (bool, error) {
	var id, chat int64
	var body string
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := s.setRoomPath(ctx, tx); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `WITH job AS (SELECT d.id,n.body,n.tick FROM dispatches d JOIN notices n ON n.id=d.notice
 WHERE d.delivered_at IS NULL AND d.retry_at<=now() AND d.attempts<8 AND n.created_at>now()-interval '6 hours' AND ((d.chat<>0 AND EXISTS (SELECT FROM player_links l JOIN profiles pr ON pr.id=l.actor WHERE l.telegram_id=d.chat AND pr.notify_dm AND (n.country_id IS NULL OR EXISTS (SELECT FROM members m WHERE m.tg_id=l.actor AND m.country_id=n.country_id)))) OR (d.chat=0 AND $1::bigint<>0 AND n.country_id IS NULL))
 ORDER BY d.id FOR UPDATE OF d SKIP LOCKED LIMIT 1)
 UPDATE dispatches d SET attempts=attempts+1,retry_at=now()+interval '30 seconds'*power(2,d.attempts) FROM job WHERE job.id=d.id RETURNING d.id,coalesce(nullif(d.chat,0),$1),job.body`, publicChat).Scan(&id, &chat, &body)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if prefix != "" {
		body = prefix + body
	}
	if _, err = bot.SendMessage(ctx, &telego.SendMessageParams{ChatID: telego.ChatID{ID: chat}, Text: body}); err != nil {
		return false, err
	}
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := s.setRoomPath(ctx, tx); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE dispatches SET delivered_at=now() WHERE id=$1", id)
		return err
	})
	return true, err
}

// Claiming with SKIP LOCKED permits several dispatchers. A crashed worker's
// claim expires. The public channel only receives notices without a country.
func (s *Server) deliver(ctx context.Context, bot messenger, publicChat int64) (bool, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id, code, name, visibility, schema_name FROM public.rooms WHERE status IN ('running', 'finished') AND schema_name IS NOT NULL`)
	if err == nil {
		type roomDisp struct {
			id                             int64
			code, name, visibility, schema string
		}
		var list []roomDisp
		for rows.Next() {
			var rd roomDisp
			if scanErr := rows.Scan(&rd.id, &rd.code, &rd.name, &rd.visibility, &rd.schema); scanErr == nil {
				list = append(list, rd)
			}
		}
		rows.Close()
		for _, rd := range list {
			rctx := withRoom(ctx, &roomInfo{ID: rd.id, Code: rd.code, Name: rd.name, SchemaName: rd.schema, Visibility: rd.visibility})
			sent, derr := s.deliverInRoom(rctx, bot, 0, "["+rd.name+"] ")
			if derr != nil {
				log.Printf("telegram deliver room=%s: %v", rd.code, derr)
				continue
			}
			if sent {
				return true, nil
			}
		}
	}
	return s.deliverInRoom(ctx, bot, publicChat, "")
}

func (s *Server) StartBot(ctx context.Context, base, publicChat string) error {
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return errors.New("invalid mini app url")
	}
	var chat int64
	if publicChat != "" {
		chat, err = strconv.ParseInt(publicChat, 10, 64)
		if err != nil || chat >= 0 {
			return errors.New("expected a group id")
		}
	}
	bot, err := telego.NewBot(s.BotToken, telego.WithDiscardLogger())
	if err != nil {
		return errors.New("invalid bot configuration")
	}
	me, err := bot.GetMe(ctx)
	if err != nil || me.Username == "" || (s.Admin.BotID != 0 && me.ID != s.Admin.BotID) {
		return errors.New("bot identity unavailable")
	}
	s.BotName = me.Username
	_ = bot.SetMyCommands(ctx, &telego.SetMyCommandsParams{
		Commands: []telego.BotCommand{{Command: "start", Description: "Открыть Гегемонию"}},
	})
	go func() {
		params := &telego.GetUpdatesParams{Timeout: 20, AllowedUpdates: []string{"message"}}
		for ctx.Err() == nil {
			updates, err := bot.GetUpdates(ctx, params)
			if err != nil {
				time.Sleep(3 * time.Second)
				continue
			}
			for _, u := range updates {
				params.Offset = u.UpdateID + 1
				if u.Message != nil && (u.Message.Chat.ID > 0 || u.Message.Chat.ID == chat) {
					_ = s.botCommand(ctx, bot, base, u.Message.Chat.ID, u.Message.Text)
				}
			}
		}
	}()
	go func() {
		for ctx.Err() == nil {
			sent, _ := s.deliver(ctx, bot, chat)
			if !sent {
				time.Sleep(2 * time.Second)
			} else {
				time.Sleep(100 * time.Millisecond)
			}
		}
	}()
	return nil
}
