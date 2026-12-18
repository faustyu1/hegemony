package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"hegemony/internal/world"
	"hegemony/migrations"
)

const maxActiveRoomsPerPlayer = 5

type roomCtxKey struct{}

type roomInfo struct {
	ID                  int64
	Code                string
	Name                string
	SchemaName          string
	Status              string
	Visibility          string
	HostActor           int64
	AllowLateJoin       bool
	SeasonDays          int
	TickIntervalMinutes int
	NightPause          bool
	Map                 world.Map
}

func withRoom(ctx context.Context, rm *roomInfo) context.Context {
	return context.WithValue(ctx, roomCtxKey{}, rm)
}

func roomFrom(ctx context.Context) *roomInfo {
	rm, _ := ctx.Value(roomCtxKey{}).(*roomInfo)
	return rm
}

func (s *Server) roomMap(ctx context.Context) world.Map {
	if rm := roomFrom(ctx); rm != nil && len(rm.Map.Provinces) > 0 {
		return rm.Map
	}
	return s.Map
}

func (s *Server) roomCacheKey(ctx context.Context, key string) string {
	if rm := roomFrom(ctx); rm != nil {
		return fmt.Sprintf("room:%d:%s", rm.ID, key)
	}
	return key
}

func (s *Server) setRoomPath(ctx context.Context, tx pgx.Tx) error {
	rm := roomFrom(ctx)
	if rm == nil || rm.SchemaName == "" {
		return nil
	}
	_, err := tx.Exec(ctx, "SET LOCAL search_path TO "+rm.SchemaName+", public")
	return err
}

func (s *Server) queryRoom(ctx context.Context, fn func(pgx.Tx) error) error {
	rm := roomFrom(ctx)
	if rm == nil || rm.SchemaName == "" {
		return pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, fn)
	}
	return pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := s.setRoomPath(ctx, tx); err != nil {
			return err
		}
		return fn(tx)
	})
}

func (s *Server) loadRoom(ctx context.Context, code string) (*roomInfo, error) {
	code = strings.ToLower(strings.TrimSpace(code))
	if !validRoomCode.MatchString(code) {
		return nil, problem{"not_found", "Комната не найдена.", 404}
	}
	var rm roomInfo
	var schemaName *string
	var mapJSON []byte
	err := s.Pool.QueryRow(ctx, `SELECT id, code, name, schema_name, status, visibility, host_actor,
		allow_late_join, season_days, tick_interval_minutes, night_pause, map_data
		FROM public.rooms WHERE code=$1`, code).Scan(
		&rm.ID, &rm.Code, &rm.Name, &schemaName, &rm.Status, &rm.Visibility, &rm.HostActor,
		&rm.AllowLateJoin, &rm.SeasonDays, &rm.TickIntervalMinutes, &rm.NightPause, &mapJSON,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, problem{"not_found", "Комната не найдена.", 404}
	}
	if err != nil {
		return nil, err
	}
	if schemaName != nil {
		rm.SchemaName = *schemaName
	}
	if rm.Status != "lobby" {
		if cached, ok := s.roomMaps.Load(rm.ID); ok {
			rm.Map = cached.(world.Map)
			return &rm, nil
		}
	}
	if err := json.Unmarshal(mapJSON, &rm.Map); err != nil {
		return nil, err
	}
	if rm.Status != "lobby" {
		s.roomMaps.Store(rm.ID, rm.Map)
	}
	return &rm, nil
}

func generateRoomCode() string {
	const alphabet = "abcdefghjkmnpqrstuvwxyz23456789"
	out := make([]byte, 8)
	for i := range out {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		out[i] = alphabet[n.Int64()]
	}
	return string(out)
}

func randomSeed() uint64 {
	n, _ := rand.Int(rand.Reader, big.NewInt(1<<50))
	v := uint64(n.Int64())
	if v == 0 {
		v = 42
	}
	return v
}

func parseAntiBot(raw []byte) *antiBotConfig {
	if len(raw) == 0 {
		return nil
	}
	var ab antiBotConfig
	if json.Unmarshal(raw, &ab) == nil && ab.Enabled {
		return &ab
	}
	return nil
}

func actorLabel(actor int64, displayName string) string {
	if strings.TrimSpace(displayName) != "" {
		return displayName
	}
	return fmt.Sprintf("Игрок #%d", actor)
}

type roomSummary struct {
	ID                  int64        `json:"id"`
	Code                string       `json:"code"`
	Name                string       `json:"name"`
	Visibility          string       `json:"visibility"`
	Status              string       `json:"status"`
	HostActor           int64        `json:"hostActor"`
	HostName            string       `json:"hostName"`
	PlayersCount        int          `json:"playersCount"`
	MaxPlayers          int          `json:"maxPlayers"`
	BotsCount           int          `json:"botsCount"`
	AllowLateJoin       bool         `json:"allowLateJoin"`
	SeasonDays          int          `json:"seasonDays"`
	TickIntervalMinutes int          `json:"tickIntervalMinutes"`
	NightPause          bool         `json:"nightPause"`
	Tick                int64        `json:"tick"`
	Revision            int64        `json:"revision"`
	MapConfig           world.Config   `json:"mapConfig"`
	MapStats            world.Stats    `json:"mapStats"`
	AntiBot             *antiBotConfig `json:"antiBot,omitempty"`
	IsMember            bool           `json:"isMember"`
	IsHost              bool         `json:"isHost"`
	CreatedAt           time.Time    `json:"createdAt"`
}

type roomMemberDTO struct {
	Actor    int64     `json:"actor"`
	Name     string    `json:"name"`
	Role     string    `json:"role"`
	JoinedAt time.Time `json:"joinedAt"`
}

type roomDetail struct {
	roomSummary
	Map     world.Map       `json:"map"`
	Members []roomMemberDTO `json:"members"`
}

type roomConfigInput struct {
	Name                string        `json:"name"`
	Visibility          string        `json:"visibility"`
	MaxPlayers          int           `json:"maxPlayers"`
	BotsCount           *int          `json:"botsCount"`
	AllowLateJoin       *bool         `json:"allowLateJoin"`
	SeasonDays          int           `json:"seasonDays"`
	TickIntervalMinutes int           `json:"tickIntervalMinutes"`
	NightPause          *bool          `json:"nightPause"`
	MapConfig           *world.Config  `json:"mapConfig"`
	AntiBot             *antiBotConfig `json:"antiBot"`
}

func (s *Server) isGlobalAdmin(ctx context.Context, actor int64) bool {
	if s.Admin.TelegramID <= 0 || actor <= 0 {
		return false
	}
	var ok bool
	_ = s.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM player_links WHERE actor=$1 AND telegram_id=$2)", actor, s.Admin.TelegramID).Scan(&ok)
	return ok
}

func (s *Server) handleRoomHostAction(w http.ResponseWriter, r *http.Request) (any, error) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	rm, err := s.loadRoom(r.Context(), r.PathValue("code"))
	if err != nil {
		return nil, err
	}
	if rm.Status == "lobby" {
		return nil, problem{"not_started", "Игра в этой комнате ещё не началась.", 409}
	}
	isAdmin := s.isGlobalAdmin(r.Context(), actor)
	if rm.HostActor != actor && !isAdmin {
		return nil, forbidden
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4097))
	key := r.Header.Get("Idempotency-Key")
	if err != nil || len(raw) > 4096 || !commandKey.MatchString(key) {
		return nil, invalid
	}
	if !isAdmin {
		var check struct {
			Action string `json:"action"`
		}
		if err := json.Unmarshal(raw, &check); err != nil {
			return nil, invalid
		}
		switch check.Action {
		case "pause", "resume", "advance", "finish":
		default:
			return nil, problem{"forbidden", "Это действие доступно только глобальному администратору.", 403}
		}
	}
	rctx := withRoom(r.Context(), rm)
	return s.administer(rctx, fmt.Sprintf("host:%d", actor), key, raw)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) (any, error) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	var displayName, username, avatarURL string
	notifyDM := true
	showUsername := true
	_ = s.Pool.QueryRow(r.Context(), "SELECT coalesce(display_name,''), coalesce(telegram_username,''), coalesce(avatar_url,''), notify_dm, show_username FROM profiles WHERE id=$1", actor).Scan(&displayName, &username, &avatarURL, &notifyDM, &showUsername)
	if displayName == "" && username != "" {
		displayName = username
	}
	var hasTelegram bool
	_ = s.Pool.QueryRow(r.Context(), "SELECT EXISTS(SELECT 1 FROM player_links WHERE actor=$1)", actor).Scan(&hasTelegram)
	return map[string]any{
		"actor":        actor,
		"displayName":  actorLabel(actor, displayName),
		"username":     username,
		"showUsername": showUsername,
		"avatarUrl":    avatarURL,
		"webSession":  s.TelegramPlayers && r.Header.Get("X-Telegram-Init-Data") == "",
		"botName":     s.BotName,
		"isAdmin":     s.isGlobalAdmin(r.Context(), actor),
		"notifyDm":    notifyDM,
		"hasTelegram": hasTelegram,
	}, nil
}

func (s *Server) handleMeNotifications(w http.ResponseWriter, r *http.Request) (any, error) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	var in struct {
		NotifyDM bool `json:"notifyDm"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256)).Decode(&in); err != nil {
		return nil, invalid
	}
	if _, err := s.Pool.Exec(r.Context(), "UPDATE profiles SET notify_dm=$2 WHERE id=$1", actor, in.NotifyDM); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "notifyDm": in.NotifyDM}, nil
}

func (s *Server) handleMePrivacy(w http.ResponseWriter, r *http.Request) (any, error) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	var in struct {
		ShowUsername bool `json:"showUsername"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256)).Decode(&in); err != nil {
		return nil, invalid
	}
	if _, err := s.Pool.Exec(r.Context(), "UPDATE profiles SET show_username=$2 WHERE id=$1", actor, in.ShowUsername); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "showUsername": in.ShowUsername}, nil
}

func (s *Server) handleMapPreview(w http.ResponseWriter, r *http.Request) (any, error) {
	if actor, err := s.profile(w, r, false); err == nil && s.rateLimit(r.Context(), actor) {
		return nil, problem{"rate_limit", "Слишком частая генерация. Подождите пару секунд.", 429}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4097))
	if err != nil || len(body) > 4096 {
		return nil, invalid
	}
	cfg := world.DefaultConfig()
	if len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &cfg); err != nil {
			return nil, invalid
		}
	}
	if cfg.Seed == 0 {
		cfg.Seed = randomSeed()
	}
	cfg = cfg.Normalized()
	m, stats := world.GenerateWithConfig(cfg)
	return map[string]any{
		"config": cfg,
		"stats":  stats,
		"map":    m,
	}, nil
}

func (s *Server) handleRoomsList(w http.ResponseWriter, r *http.Request) (any, error) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	querySummary := `
		SELECT r.id, r.code, r.name, r.visibility, r.status, r.host_actor,
			coalesce(NULLIF(p.display_name, ''), CASE WHEN p.show_username THEN coalesce(p.telegram_username, '') ELSE '' END),
			(SELECT count(*)::int FROM public.room_members rm WHERE rm.room_id = r.id),
			r.max_players, r.bots_count, r.allow_late_join, r.season_days, r.tick_interval_minutes, r.night_pause,
			r.tick, r.revision, r.map_config, r.map_stats, r.anti_bot,
			EXISTS(SELECT 1 FROM public.room_members rm WHERE rm.room_id = r.id AND rm.actor = $1),
			r.created_at
		FROM public.rooms r
		LEFT JOIN public.profiles p ON p.id = r.host_actor
	`
	scanRows := func(rows pgx.Rows) ([]roomSummary, error) {
		defer rows.Close()
		out := []roomSummary{}
		for rows.Next() {
			var item roomSummary
			var hostName string
			var cfgBytes, statsBytes, antiBotBytes []byte
			if err := rows.Scan(
				&item.ID, &item.Code, &item.Name, &item.Visibility, &item.Status, &item.HostActor,
				&hostName, &item.PlayersCount, &item.MaxPlayers, &item.BotsCount, &item.AllowLateJoin,
				&item.SeasonDays, &item.TickIntervalMinutes, &item.NightPause,
				&item.Tick, &item.Revision, &cfgBytes, &statsBytes, &antiBotBytes, &item.IsMember, &item.CreatedAt,
			); err != nil {
				return nil, err
			}
			item.HostName = actorLabel(item.HostActor, hostName)
			item.IsHost = item.HostActor == actor
			_ = json.Unmarshal(cfgBytes, &item.MapConfig)
			_ = json.Unmarshal(statsBytes, &item.MapStats)
		item.AntiBot = parseAntiBot(antiBotBytes)
	item.AntiBot = parseAntiBot(antiBotBytes)
			if len(antiBotBytes) > 0 {
				var ab antiBotConfig
				if json.Unmarshal(antiBotBytes, &ab) == nil && ab.Enabled {
					item.AntiBot = &ab
				}
			}
			out = append(out, item)
		}
		return out, rows.Err()
	}

	myRows, err := s.Pool.Query(ctx, querySummary+`
		WHERE EXISTS(SELECT 1 FROM public.room_members rm WHERE rm.room_id = r.id AND rm.actor = $1)
		ORDER BY CASE r.status WHEN 'running' THEN 0 WHEN 'lobby' THEN 1 ELSE 2 END, r.created_at DESC
		LIMIT 30`, actor)
	if err != nil {
		return nil, err
	}
	myRooms, err := scanRows(myRows)
	if err != nil {
		return nil, err
	}

	pubRows, err := s.Pool.Query(ctx, querySummary+`
		WHERE r.visibility = 'public'
		  AND (r.status = 'lobby' OR (r.status = 'running' AND r.allow_late_join))
		ORDER BY CASE r.status WHEN 'lobby' THEN 0 ELSE 1 END, r.created_at DESC
		LIMIT 50`, actor)
	if err != nil {
		return nil, err
	}
	publicRooms, err := scanRows(pubRows)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"myRooms":     myRooms,
		"publicRooms": publicRooms,
		"maxActive":   maxActiveRoomsPerPlayer,
	}, nil
}

func (s *Server) handleRoomPreviewByCode(w http.ResponseWriter, r *http.Request) (any, error) {
	code := strings.ToLower(strings.TrimSpace(r.PathValue("code")))
	if !validRoomCode.MatchString(code) {
		return nil, problem{"not_found", "Комната не найдена.", 404}
	}
	actor, _ := s.profile(w, r, false)
	var item roomSummary
	var hostName string
	var cfgBytes, statsBytes, antiBotBytes []byte
	err := s.Pool.QueryRow(r.Context(), `
		SELECT r.id, r.code, r.name, r.visibility, r.status, r.host_actor,
			coalesce(NULLIF(p.display_name, ''), CASE WHEN p.show_username THEN coalesce(p.telegram_username, '') ELSE '' END),
			(SELECT count(*)::int FROM public.room_members rm WHERE rm.room_id = r.id),
			r.max_players, r.bots_count, r.allow_late_join, r.season_days, r.tick_interval_minutes, r.night_pause,
			r.tick, r.revision, r.map_config, r.map_stats, r.anti_bot,
			($2 > 0 AND EXISTS(SELECT 1 FROM public.room_members rm WHERE rm.room_id = r.id AND rm.actor = $2)),
			r.created_at
		FROM public.rooms r
		LEFT JOIN public.profiles p ON p.id = r.host_actor
		WHERE r.code = $1`, code, actor).Scan(
		&item.ID, &item.Code, &item.Name, &item.Visibility, &item.Status, &item.HostActor,
		&hostName, &item.PlayersCount, &item.MaxPlayers, &item.BotsCount, &item.AllowLateJoin,
		&item.SeasonDays, &item.TickIntervalMinutes, &item.NightPause,
		&item.Tick, &item.Revision, &cfgBytes, &statsBytes, &antiBotBytes, &item.IsMember, &item.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, problem{"not_found", "Комната не найдена или удалена.", 404}
	}
	if err != nil {
		return nil, err
	}
	item.HostName = actorLabel(item.HostActor, hostName)
	item.IsHost = actor > 0 && item.HostActor == actor
	_ = json.Unmarshal(cfgBytes, &item.MapConfig)
	_ = json.Unmarshal(statsBytes, &item.MapStats)
	item.AntiBot = parseAntiBot(antiBotBytes)
	return item, nil
}

func (s *Server) handleRoomDetail(w http.ResponseWriter, r *http.Request) (any, error) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	code := strings.ToLower(strings.TrimSpace(r.PathValue("code")))
	if !validRoomCode.MatchString(code) {
		return nil, problem{"not_found", "Комната не найдена.", 404}
	}
	ctx := r.Context()
	var detail roomDetail
	var hostName string
	var cfgBytes, statsBytes, mapBytes, antiBotBytes []byte
	err = s.Pool.QueryRow(ctx, `
		SELECT r.id, r.code, r.name, r.visibility, r.status, r.host_actor,
			coalesce(NULLIF(p.display_name, ''), CASE WHEN p.show_username THEN coalesce(p.telegram_username, '') ELSE '' END),
			(SELECT count(*)::int FROM public.room_members rm WHERE rm.room_id = r.id),
			r.max_players, r.bots_count, r.allow_late_join, r.season_days, r.tick_interval_minutes, r.night_pause,
			r.tick, r.revision, r.map_config, r.map_stats, r.anti_bot, r.map_data,
			EXISTS(SELECT 1 FROM public.room_members rm WHERE rm.room_id = r.id AND rm.actor = $2),
			r.created_at
		FROM public.rooms r
		LEFT JOIN public.profiles p ON p.id = r.host_actor
		WHERE r.code = $1`, code, actor).Scan(
		&detail.ID, &detail.Code, &detail.Name, &detail.Visibility, &detail.Status, &detail.HostActor,
		&hostName, &detail.PlayersCount, &detail.MaxPlayers, &detail.BotsCount, &detail.AllowLateJoin,
		&detail.SeasonDays, &detail.TickIntervalMinutes, &detail.NightPause,
		&detail.Tick, &detail.Revision, &cfgBytes, &statsBytes, &antiBotBytes, &mapBytes, &detail.IsMember, &detail.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, problem{"not_found", "Комната не найдена.", 404}
	}
	if err != nil {
		return nil, err
	}
	detail.HostName = actorLabel(detail.HostActor, hostName)
	detail.IsHost = detail.HostActor == actor
	_ = json.Unmarshal(cfgBytes, &detail.MapConfig)
	_ = json.Unmarshal(statsBytes, &detail.MapStats)
	if len(antiBotBytes) > 0 {
		var ab antiBotConfig
		if json.Unmarshal(antiBotBytes, &ab) == nil && ab.Enabled {
			detail.AntiBot = &ab
		}
	}
	_ = json.Unmarshal(mapBytes, &detail.Map)

	rows, err := s.Pool.Query(ctx, `
		SELECT rm.actor, coalesce(NULLIF(p.display_name, ''), CASE WHEN p.show_username THEN coalesce(p.telegram_username, '') ELSE '' END), rm.role, rm.joined_at
		FROM public.room_members rm
		LEFT JOIN public.profiles p ON p.id = rm.actor
		WHERE rm.room_id = $1
		ORDER BY CASE rm.role WHEN 'host' THEN 0 ELSE 1 END, rm.joined_at`, detail.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	detail.Members = []roomMemberDTO{}
	for rows.Next() {
		var m roomMemberDTO
		var rawName string
		if err := rows.Scan(&m.Actor, &rawName, &m.Role, &m.JoinedAt); err != nil {
			return nil, err
		}
		m.Name = actorLabel(m.Actor, rawName)
		detail.Members = append(detail.Members, m)
	}
	return detail, rows.Err()
}

func (s *Server) countActiveRooms(ctx context.Context, tx pgx.Tx, actor int64) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `
		SELECT count(*)::int
		FROM public.room_members rm
		JOIN public.rooms r ON r.id = rm.room_id
		WHERE rm.actor = $1 AND r.status IN ('lobby', 'running')`, actor).Scan(&n)
	return n, err
}

func (s *Server) handleRoomCreate(w http.ResponseWriter, r *http.Request) (any, error) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	if s.rateLimit(r.Context(), actor) {
		return nil, problem{"rate_limit", "Слишком много запросов.", 429}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 8193))
	if err != nil || len(body) > 8192 {
		return nil, invalid
	}
	var in roomConfigInput
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, invalid
	}
	name := strings.TrimSpace(in.Name)
	if utf8.RuneCountInString(name) < 2 || utf8.RuneCountInString(name) > 64 {
		return nil, problem{"invalid", "Название комнаты: от 2 до 64 символов.", 400}
	}
	vis := in.Visibility
	if vis != "public" && vis != "private" {
		vis = "private"
	}
	maxPlayers := in.MaxPlayers
	if maxPlayers == 0 {
		maxPlayers = 16
	}
	if maxPlayers < 2 || maxPlayers > 64 {
		return nil, problem{"invalid", "Количество игроков: от 2 до 64.", 400}
	}
	botsCount := 0
	if in.BotsCount != nil {
		botsCount = max(0, min(12, *in.BotsCount))
	}
	if botsCount >= maxPlayers {
		botsCount = maxPlayers - 1
	}
	allowLate := vis == "public"
	if in.AllowLateJoin != nil {
		allowLate = *in.AllowLateJoin
	}
	seasonDays := in.SeasonDays
	if seasonDays == 0 {
		seasonDays = 60
	}
	if seasonDays < 5 || seasonDays > 365 {
		return nil, problem{"invalid", "Длина сезона: от 5 до 365 игровых дней.", 400}
	}
	tickMin := in.TickIntervalMinutes
	if tickMin == 0 {
		tickMin = 180
	}
	if tickMin < 1 || tickMin > 1440 {
		return nil, problem{"invalid", "Интервал тика: от 1 до 1440 минут.", 400}
	}
	nightPause := true
	if in.NightPause != nil {
		nightPause = *in.NightPause
	}
	antiBot := antiBotConfig{}
	if in.AntiBot != nil {
		antiBot = in.AntiBot.normalized()
	}
	cfg := world.DefaultConfig()
	if in.MapConfig != nil {
		cfg = *in.MapConfig
	}
	if cfg.Seed == 0 {
		cfg.Seed = randomSeed()
	}
	cfg = cfg.Normalized()
	m, stats := world.GenerateWithConfig(cfg)

	ctx := r.Context()
	var code string
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		active, err := s.countActiveRooms(ctx, tx, actor)
		if err != nil {
			return err
		}
		if active >= maxActiveRoomsPerPlayer {
			return problem{"room_limit", fmt.Sprintf("Можно участвовать максимум в %d активных комнатах одновременно.", maxActiveRoomsPerPlayer), 409}
		}
		code = generateRoomCode()
		var roomID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.rooms(code, name, visibility, host_actor, max_players, bots_count, allow_late_join,
				season_days, tick_interval_minutes, night_pause, map_config, map_stats, map_data, anti_bot)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
			RETURNING id`,
			code, name, vis, actor, maxPlayers, botsCount, allowLate,
			seasonDays, tickMin, nightPause, cfg, stats, m, antiBot,
		).Scan(&roomID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO public.room_members(room_id, actor, role) VALUES($1,$2,'host')", roomID, actor)
		return err
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"code": code}, nil
}

func (s *Server) handleRoomUpdate(w http.ResponseWriter, r *http.Request) (any, error) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	code := strings.ToLower(strings.TrimSpace(r.PathValue("code")))
	body, err := io.ReadAll(io.LimitReader(r.Body, 8193))
	if err != nil || len(body) > 8192 {
		return nil, invalid
	}
	var in roomConfigInput
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, invalid
	}
	ctx := r.Context()
	var roomID, rev int64
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var status, name, vis string
		var host int64
		var maxPlayers, botsCount, seasonDays, tickMin int
		var allowLate, nightPause bool
		var cfgBytes, abBytes []byte
		err := tx.QueryRow(ctx, `
			SELECT id, status, host_actor, name, visibility, max_players, bots_count, allow_late_join,
				season_days, tick_interval_minutes, night_pause, map_config, anti_bot
			FROM public.rooms WHERE code=$1 FOR UPDATE`, code).Scan(
			&roomID, &status, &host, &name, &vis, &maxPlayers, &botsCount, &allowLate,
			&seasonDays, &tickMin, &nightPause, &cfgBytes, &abBytes,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return problem{"not_found", "Комната не найдена.", 404}
		}
		if err != nil {
			return err
		}
		if host != actor {
			return forbidden
		}
		if status != "lobby" {
			return problem{"started", "Настройки нельзя менять после старта игры.", 409}
		}
		if trimmed := strings.TrimSpace(in.Name); trimmed != "" {
			if utf8.RuneCountInString(trimmed) < 2 || utf8.RuneCountInString(trimmed) > 64 {
				return problem{"invalid", "Название комнаты: от 2 до 64 символов.", 400}
			}
			name = trimmed
		}
		if in.Visibility == "public" || in.Visibility == "private" {
			vis = in.Visibility
		}
		if in.MaxPlayers >= 2 && in.MaxPlayers <= 64 {
			maxPlayers = in.MaxPlayers
		}
		if in.BotsCount != nil {
			botsCount = max(0, min(12, *in.BotsCount))
		}
		if botsCount >= maxPlayers {
			botsCount = maxPlayers - 1
		}
		if in.AllowLateJoin != nil {
			allowLate = *in.AllowLateJoin
		}
		if in.SeasonDays >= 5 && in.SeasonDays <= 365 {
			seasonDays = in.SeasonDays
		}
		if in.TickIntervalMinutes >= 1 && in.TickIntervalMinutes <= 1440 {
			tickMin = in.TickIntervalMinutes
		}
		if in.NightPause != nil {
			nightPause = *in.NightPause
		}
		var antiBot antiBotConfig
		_ = json.Unmarshal(abBytes, &antiBot)
		if in.AntiBot != nil {
			antiBot = in.AntiBot.normalized()
		}
		if in.MapConfig != nil {
			cfg := *in.MapConfig
			if cfg.Seed == 0 {
				cfg.Seed = randomSeed()
			}
			cfg = cfg.Normalized()
			m, stats := world.GenerateWithConfig(cfg)
			return tx.QueryRow(ctx, `
				UPDATE public.rooms
				SET name=$2, visibility=$3, max_players=$4, bots_count=$5, allow_late_join=$6,
					season_days=$7, tick_interval_minutes=$8, night_pause=$9,
					map_config=$10, map_stats=$11, map_data=$12, anti_bot=$13, revision=revision+1
				WHERE id=$1 RETURNING revision`,
				roomID, name, vis, maxPlayers, botsCount, allowLate, seasonDays, tickMin, nightPause, cfg, stats, m, antiBot,
			).Scan(&rev)
		}
		return tx.QueryRow(ctx, `
			UPDATE public.rooms
			SET name=$2, visibility=$3, max_players=$4, bots_count=$5, allow_late_join=$6,
				season_days=$7, tick_interval_minutes=$8, night_pause=$9, anti_bot=$10, revision=revision+1
			WHERE id=$1 RETURNING revision`,
			roomID, name, vis, maxPlayers, botsCount, allowLate, seasonDays, tickMin, nightPause, antiBot,
		).Scan(&rev)
	})
	if err != nil {
		return nil, err
	}
	if s.Hub != nil {
		s.Hub.broadcastRoom(roomID, rev)
	}
	return map[string]any{"ok": true, "revision": rev}, nil
}

func (s *Server) handleRoomJoin(w http.ResponseWriter, r *http.Request) (any, error) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	code := strings.ToLower(strings.TrimSpace(r.PathValue("code")))
	ctx := r.Context()
	var roomID, rev int64
	var status string
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var maxPlayers int
		var allowLate bool
		var antiBotRaw []byte
		err := tx.QueryRow(ctx, `
			SELECT id, status, max_players, allow_late_join, revision, anti_bot
			FROM public.rooms WHERE code=$1 FOR UPDATE`, code).Scan(&roomID, &status, &maxPlayers, &allowLate, &rev, &antiBotRaw)
		if errors.Is(err, pgx.ErrNoRows) {
			return problem{"not_found", "Комната не найдена.", 404}
		}
		if err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM public.room_members WHERE room_id=$1 AND actor=$2)", roomID, actor).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
		if status == "finished" {
			return problem{"finished", "Игра в этой комнате уже завершена.", 409}
		}
		if status == "running" && !allowLate {
			return problem{"closed", "Игра уже началась, вход для новых участников закрыт хостом.", 409}
		}
		if err := s.checkAntiBot(ctx, tx, actor, antiBotRaw); err != nil {
			return err
		}
		active, err := s.countActiveRooms(ctx, tx, actor)
		if err != nil {
			return err
		}
		if active >= maxActiveRoomsPerPlayer {
			return problem{"room_limit", fmt.Sprintf("Можно участвовать максимум в %d активных комнатах одновременно.", maxActiveRoomsPerPlayer), 409}
		}
		var count int
		if err := tx.QueryRow(ctx, "SELECT count(*)::int FROM public.room_members WHERE room_id=$1", roomID).Scan(&count); err != nil {
			return err
		}
		if count >= maxPlayers {
			return problem{"full", "В комнате нет свободных мест.", 409}
		}
		if _, err := tx.Exec(ctx, "INSERT INTO public.room_members(room_id, actor, role) VALUES($1,$2,'player')", roomID, actor); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "UPDATE public.rooms SET revision=revision+1 WHERE id=$1 RETURNING revision", roomID).Scan(&rev)
	})
	if err != nil {
		return nil, err
	}
	if s.Hub != nil {
		s.Hub.broadcastRoom(roomID, rev)
	}
	return map[string]any{"code": code, "status": status}, nil
}

func (s *Server) handleRoomLeave(w http.ResponseWriter, r *http.Request) (any, error) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	code := strings.ToLower(strings.TrimSpace(r.PathValue("code")))
	ctx := r.Context()
	var roomID, rev int64
	var deleted bool
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var status string
		var host int64
		err := tx.QueryRow(ctx, "SELECT id, status, host_actor FROM public.rooms WHERE code=$1 FOR UPDATE", code).Scan(&roomID, &status, &host)
		if errors.Is(err, pgx.ErrNoRows) {
			return problem{"not_found", "Комната не найдена.", 404}
		}
		if err != nil {
			return err
		}
		if status == "running" {
			return problem{"running", "Нельзя покинуть уже начатую игру из лобби.", 409}
		}
		if _, err := tx.Exec(ctx, "DELETE FROM public.room_members WHERE room_id=$1 AND actor=$2", roomID, actor); err != nil {
			return err
		}
		var nextHost int64
		err = tx.QueryRow(ctx, "SELECT actor FROM public.room_members WHERE room_id=$1 ORDER BY joined_at LIMIT 1", roomID).Scan(&nextHost)
		if errors.Is(err, pgx.ErrNoRows) {
			deleted = true
			_, err = tx.Exec(ctx, "DELETE FROM public.rooms WHERE id=$1", roomID)
			return err
		}
		if err != nil {
			return err
		}
		if host == actor {
			if _, err := tx.Exec(ctx, "UPDATE public.room_members SET role='host' WHERE room_id=$1 AND actor=$2", roomID, nextHost); err != nil {
				return err
			}
			return tx.QueryRow(ctx, "UPDATE public.rooms SET host_actor=$2, revision=revision+1 WHERE id=$1 RETURNING revision", roomID, nextHost).Scan(&rev)
		}
		return tx.QueryRow(ctx, "UPDATE public.rooms SET revision=revision+1 WHERE id=$1 RETURNING revision", roomID).Scan(&rev)
	})
	if err != nil {
		return nil, err
	}
	if !deleted && s.Hub != nil {
		s.Hub.broadcastRoom(roomID, rev)
	}
	return map[string]any{"ok": true, "deleted": deleted}, nil
}

func (s *Server) handleRoomKick(w http.ResponseWriter, r *http.Request) (any, error) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	code := strings.ToLower(strings.TrimSpace(r.PathValue("code")))
	var in struct {
		Actor int64 `json:"actor"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 512)).Decode(&in); err != nil || in.Actor <= 0 || in.Actor == actor {
		return nil, invalid
	}
	ctx := r.Context()
	var roomID, rev int64
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var status string
		var host int64
		if err := tx.QueryRow(ctx, "SELECT id, status, host_actor FROM public.rooms WHERE code=$1 FOR UPDATE", code).Scan(&roomID, &status, &host); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return problem{"not_found", "Комната не найдена.", 404}
			}
			return err
		}
		if host != actor {
			return forbidden
		}
		if status != "lobby" {
			return problem{"started", "Исключать участников можно только в лобби.", 409}
		}
		tag, err := tx.Exec(ctx, "DELETE FROM public.room_members WHERE room_id=$1 AND actor=$2", roomID, in.Actor)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return problem{"not_found", "Участник не найден в комнате.", 404}
		}
		return tx.QueryRow(ctx, "UPDATE public.rooms SET revision=revision+1 WHERE id=$1 RETURNING revision", roomID).Scan(&rev)
	})
	if err != nil {
		return nil, err
	}
	if s.Hub != nil {
		s.Hub.broadcastRoom(roomID, rev)
	}
	return map[string]any{"ok": true}, nil
}

func (s *Server) handleRoomStart(w http.ResponseWriter, r *http.Request) (any, error) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	code := strings.ToLower(strings.TrimSpace(r.PathValue("code")))
	ctx := r.Context()
	var roomID, rev int64
	var startedMap world.Map
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var status string
		var host int64
		var seasonDays, tickMin, botsCount int
		var nightPause bool
		var mapBytes []byte
		if err := tx.QueryRow(ctx, `
			SELECT id, status, host_actor, season_days, tick_interval_minutes, night_pause, bots_count, map_data
			FROM public.rooms WHERE code=$1 FOR UPDATE`, code).Scan(
			&roomID, &status, &host, &seasonDays, &tickMin, &nightPause, &botsCount, &mapBytes,
		); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return problem{"not_found", "Комната не найдена.", 404}
			}
			return err
		}
		if host != actor {
			return forbidden
		}
		if status != "lobby" {
			return problem{"started", "Игра уже запущена.", 409}
		}
		var m world.Map
		if err := json.Unmarshal(mapBytes, &m); err != nil {
			return err
		}
		schemaName := fmt.Sprintf("room_%d", roomID)
		nextTick := nextSlotWithInterval(s.now(), tickMin, nightPause)
		if err := migrations.CreateRoomSchema(ctx, tx, schemaName, m, seasonDays, tickMin, nightPause, nextTick); err != nil {
			log.Printf("create room schema %s: %v", schemaName, err)
			return err
		}
		if _, err := tx.Exec(ctx, "SET LOCAL search_path TO "+schemaName+", public"); err != nil {
			return err
		}
		if botsCount > 0 {
			if err := spawnBots(ctx, tx, m, botsCount); err != nil {
				return err
			}
		}
		if err := recordTimelapseTx(ctx, tx, 0); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SET LOCAL search_path TO public"); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			UPDATE public.rooms
			SET status='running', schema_name=$2, started_at=now(), next_tick_at=$3, revision=revision+1
			WHERE id=$1 RETURNING revision`, roomID, schemaName, nextTick).Scan(&rev); err != nil {
			return err
		}
		startedMap = m
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.roomMaps.Store(roomID, startedMap)
	if s.Hub != nil {
		s.Hub.broadcastRoom(roomID, rev)
	}
	return map[string]any{"ok": true, "code": code, "status": "running"}, nil
}

func (s *Server) handleAdminRooms(w http.ResponseWriter, r *http.Request) (any, error) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	if !s.isGlobalAdmin(r.Context(), actor) {
		return nil, forbidden
	}
	ctx := r.Context()
	var totalPlayers int
	_ = s.Pool.QueryRow(ctx, "SELECT count(*)::int FROM public.profiles").Scan(&totalPlayers)
	rows, err := s.Pool.Query(ctx, `
		SELECT r.id, r.code, r.name, r.visibility, r.status, r.host_actor,
			coalesce(NULLIF(p.display_name, ''), CASE WHEN p.show_username THEN coalesce(p.telegram_username, '') ELSE '' END),
			(SELECT count(*)::int FROM public.room_members rm WHERE rm.room_id = r.id),
			r.max_players, r.bots_count, r.allow_late_join, r.season_days, r.tick_interval_minutes, r.night_pause,
			r.tick, r.revision, r.map_config, r.map_stats, r.anti_bot,
			EXISTS(SELECT 1 FROM public.room_members rm WHERE rm.room_id = r.id AND rm.actor = $1),
			r.created_at
		FROM public.rooms r
		LEFT JOIN public.profiles p ON p.id = r.host_actor
		ORDER BY CASE r.status WHEN 'running' THEN 0 WHEN 'lobby' THEN 1 ELSE 2 END, r.created_at DESC
		LIMIT 200`, actor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rooms := []roomSummary{}
	for rows.Next() {
		var item roomSummary
		var hostName string
		var cfgBytes, statsBytes, antiBotBytes []byte
		if err := rows.Scan(
			&item.ID, &item.Code, &item.Name, &item.Visibility, &item.Status, &item.HostActor,
			&hostName, &item.PlayersCount, &item.MaxPlayers, &item.BotsCount, &item.AllowLateJoin,
			&item.SeasonDays, &item.TickIntervalMinutes, &item.NightPause,
			&item.Tick, &item.Revision, &cfgBytes, &statsBytes, &antiBotBytes, &item.IsMember, &item.CreatedAt,
		); err != nil {
			return nil, err
		}
		item.HostName = actorLabel(item.HostActor, hostName)
		item.IsHost = item.HostActor == actor
		_ = json.Unmarshal(cfgBytes, &item.MapConfig)
		_ = json.Unmarshal(statsBytes, &item.MapStats)
		item.AntiBot = parseAntiBot(antiBotBytes)
	item.AntiBot = parseAntiBot(antiBotBytes)
		rooms = append(rooms, item)
	}
	stats := s.collectServerStats(ctx, rooms, totalPlayers)
	return map[string]any{
		"totalPlayers": totalPlayers,
		"stats":        stats,
		"rooms":        rooms,
	}, rows.Err()
}

func (s *Server) handleRoomDelete(w http.ResponseWriter, r *http.Request) (any, error) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	code := strings.ToLower(strings.TrimSpace(r.PathValue("code")))
	ctx := r.Context()
	isAdmin := s.isGlobalAdmin(ctx, actor)
	var roomID int64
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var status string
		var host int64
		var schemaName *string
		if err := tx.QueryRow(ctx, "SELECT id, status, host_actor, schema_name FROM public.rooms WHERE code=$1 FOR UPDATE", code).Scan(&roomID, &status, &host, &schemaName); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return problem{"not_found", "Комната не найдена.", 404}
			}
			return err
		}
		if host != actor && !isAdmin {
			return forbidden
		}
		if schemaName != nil && *schemaName != "" {
			if err := migrations.DropRoomSchema(ctx, tx, *schemaName); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, "DELETE FROM public.rooms WHERE id=$1", roomID)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.roomMaps.Delete(roomID)
	return map[string]any{"ok": true}, nil
}
