package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type antiBotConfig struct {
	Enabled          bool     `json:"enabled"`
	RequireTelegram  bool     `json:"requireTelegram"`
	RequireAvatar    bool     `json:"requireAvatar"`
	RequireUsername  bool     `json:"requireUsername"`
	RequirePremium   bool     `json:"requirePremium"`
	AllowedLanguages []string `json:"allowedLanguages,omitempty"`
}

func (c antiBotConfig) normalized() antiBotConfig {
	out := c
	if !out.Enabled {
		return antiBotConfig{}
	}
	var langs []string
	for _, raw := range out.AllowedLanguages {
		l := strings.ToLower(strings.TrimSpace(raw))
		if len(l) >= 2 && len(l) <= 8 && !slices.Contains(langs, l) {
			langs = append(langs, l)
		}
	}
	out.AllowedLanguages = langs
	return out
}

func (s *Server) checkAntiBot(ctx context.Context, tx pgx.Tx, actor int64, raw []byte) error {
	if s.isGlobalAdmin(ctx, actor) {
		return nil
	}
	var cfg antiBotConfig
	if len(raw) == 0 || json.Unmarshal(raw, &cfg) != nil || !cfg.Enabled {
		return nil
	}
	var username, lang string
	var hasAvatar, isPremium, hasTelegram bool
	err := tx.QueryRow(ctx, `SELECT coalesce(p.telegram_username,''), coalesce(p.language_code,''),
		p.has_avatar, p.is_premium,
		EXISTS(SELECT 1 FROM player_links l WHERE l.actor=p.id)
		FROM profiles p WHERE p.id=$1`, actor).Scan(&username, &lang, &hasAvatar, &isPremium, &hasTelegram)
	if err != nil {
		return err
	}
	var missing []string
	if cfg.RequireTelegram && !hasTelegram {
		missing = append(missing, "аккаунт Telegram")
	}
	if cfg.RequireAvatar && !hasAvatar {
		missing = append(missing, "аватарка в Telegram")
	}
	if cfg.RequireUsername && strings.TrimSpace(username) == "" {
		missing = append(missing, "@username в Telegram")
	}
	if cfg.RequirePremium && !isPremium {
		missing = append(missing, "Telegram Premium")
	}
	if len(cfg.AllowedLanguages) > 0 {
		l := strings.ToLower(strings.TrimSpace(lang))
		if l == "" || !slices.Contains(cfg.AllowedLanguages, l) {
			missing = append(missing, "подходящий язык Telegram ("+strings.Join(cfg.AllowedLanguages, ", ")+")")
		}
	}
	if len(missing) > 0 {
		return problem{
			"antibot_blocked",
			"Защита от ботов: для входа в комнату требуется " + strings.Join(missing, ", ") + ".",
			403,
		}
	}
	return nil
}

type adminPlayerDTO struct {
	Actor       int64      `json:"actor"`
	Username    string     `json:"username"`
	DisplayName string     `json:"displayName"`
	TelegramID  int64      `json:"telegramId"`
	HasAvatar   bool       `json:"hasAvatar"`
	IsPremium   bool       `json:"isPremium"`
	Language    string     `json:"language"`
	Banned      bool       `json:"banned"`
	BanReason   string     `json:"banReason"`
	BannedAt    *time.Time `json:"bannedAt,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
}

func (s *Server) handleAdminPlayers(w http.ResponseWriter, r *http.Request) (any, error) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	if !s.isGlobalAdmin(r.Context(), actor) {
		return nil, forbidden
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	q = strings.TrimPrefix(q, "@")
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
	like := "%" + escaped + "%"
	rows, err := s.Pool.Query(r.Context(), `
		SELECT p.id, coalesce(p.telegram_username,''), coalesce(p.display_name,''),
			coalesce(l.telegram_id, 0), p.has_avatar, p.is_premium, coalesce(p.language_code,''),
			p.banned, coalesce(p.ban_reason,''), p.banned_at, p.created_at
		FROM profiles p
		LEFT JOIN player_links l ON l.actor = p.id
		WHERE $1 = ''
			OR p.id::text = $1
			OR l.telegram_id::text = $1
			OR p.telegram_username ILIKE $2 ESCAPE '\'
			OR p.display_name ILIKE $2 ESCAPE '\'
		ORDER BY p.banned DESC, p.id DESC
		LIMIT 200`, q, like)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []adminPlayerDTO{}
	for rows.Next() {
		var p adminPlayerDTO
		var rawDisp string
		if err := rows.Scan(&p.Actor, &p.Username, &rawDisp, &p.TelegramID, &p.HasAvatar, &p.IsPremium, &p.Language, &p.Banned, &p.BanReason, &p.BannedAt, &p.CreatedAt); err != nil {
			return nil, err
		}
		if p.Username != "" {
			p.DisplayName = "@" + p.Username
		} else {
			p.DisplayName = actorLabel(p.Actor, rawDisp)
		}
		items = append(items, p)
	}
	return map[string]any{"items": items}, rows.Err()
}

func (s *Server) handleAdminBanPlayer(w http.ResponseWriter, r *http.Request) (any, error) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	if !s.isGlobalAdmin(ctx, actor) {
		return nil, forbidden
	}
	target, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || target <= 0 {
		return nil, invalid
	}
	if target == actor || s.isGlobalAdmin(ctx, target) {
		return nil, problem{"forbidden", "Нельзя заблокировать администратора.", 400}
	}
	var in struct {
		Banned bool   `json:"banned"`
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in); err != nil {
		return nil, invalid
	}
	reason := strings.TrimSpace(in.Reason)
	if utf8.RuneCountInString(reason) > 200 {
		reason = string([]rune(reason)[:200])
	}
	var bannedAt any
	if in.Banned {
		bannedAt = s.now()
	} else {
		reason = ""
	}
	tag, err := s.Pool.Exec(ctx, "UPDATE profiles SET banned=$2, ban_reason=$3, banned_at=$4 WHERE id=$1", target, in.Banned, reason, bannedAt)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, problem{"not_found", "Игрок не найден.", 404}
	}
	if in.Banned {
		_, _ = s.Pool.Exec(ctx, "DELETE FROM public.web_sessions WHERE actor=$1", target)
	}
	return map[string]any{"ok": true, "actor": target, "banned": in.Banned}, nil
}

type playerProfileStats struct {
	RoomsPlayed      int   `json:"roomsPlayed"`
	RoomsActive      int   `json:"roomsActive"`
	RoomsFinished    int   `json:"roomsFinished"`
	Wins             int   `json:"wins"`
	CountriesFounded int   `json:"countriesFounded"`
	BestPoints       int64 `json:"bestPoints"`
	TotalCaptures    int   `json:"totalCaptures"`
	TotalTrades      int   `json:"totalTrades"`
}

type playerProfileDTO struct {
	Actor        int64              `json:"actor"`
	DisplayName  string             `json:"displayName"`
	Username     string             `json:"username,omitempty"`
	ShowUsername bool               `json:"showUsername"`
	AvatarURL    string             `json:"avatarUrl,omitempty"`
	HasAvatar   bool               `json:"hasAvatar"`
	IsPremium   bool               `json:"isPremium"`
	CreatedAt   time.Time          `json:"createdAt"`
	IsMe        bool               `json:"isMe"`
	Banned      bool               `json:"banned,omitempty"`
	Stats       playerProfileStats `json:"stats"`
}

func (s *Server) handlePlayerProfile(w http.ResponseWriter, r *http.Request) (any, error) {
	viewer, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	target, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || target <= 0 {
		return nil, invalid
	}
	ctx := r.Context()
	isAdmin := s.isGlobalAdmin(ctx, viewer)
	isMe := viewer == target
	var curSchema string
	_ = s.Pool.QueryRow(ctx, "SELECT current_schema()").Scan(&curSchema)

	// Block arbitrary user lookup by sequential ID: viewers can only inspect
	// their own profile, profiles of players they share a room with, or any
	// profile if the viewer is a global administrator.
	if !isMe && !isAdmin {
		if curSchema == "public" {
			var sharesRoom bool
			err := s.Pool.QueryRow(ctx, `SELECT EXISTS (
				SELECT 1 FROM public.room_members a
				JOIN public.room_members b ON a.room_id = b.room_id
				WHERE a.actor = $1 AND b.actor = $2
			)`, viewer, target).Scan(&sharesRoom)
			if err != nil || !sharesRoom {
				return nil, problem{"not_found", "Игрок не найден.", 404}
			}
		} else {
			var inSameWorld bool
			err := s.Pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM members WHERE tg_id = $1)", target).Scan(&inSameWorld)
			if err != nil || !inSameWorld {
				return nil, problem{"not_found", "Игрок не найден.", 404}
			}
		}
	}

	var out playerProfileDTO
	var rawDisp, rawUser string
	var banned bool
	err = s.Pool.QueryRow(ctx, `SELECT id, coalesce(telegram_username,''), coalesce(display_name,''),
		show_username, coalesce(avatar_url,''), has_avatar, is_premium, created_at, banned
		FROM profiles WHERE id=$1`, target).
		Scan(&out.Actor, &rawUser, &rawDisp, &out.ShowUsername, &out.AvatarURL, &out.HasAvatar, &out.IsPremium, &out.CreatedAt, &banned)
	if err != nil {
		return nil, problem{"not_found", "Игрок не найден.", 404}
	}
	out.IsMe = isMe
	if isMe || isAdmin {
		out.Banned = banned
	}
	if out.IsMe || out.ShowUsername {
		out.Username = rawUser
	}
	trimmedDisp := strings.TrimSpace(rawDisp)
	if !out.IsMe && !out.ShowUsername && rawUser != "" && (strings.EqualFold(trimmedDisp, rawUser) || strings.EqualFold(trimmedDisp, "@"+rawUser)) {
		trimmedDisp = ""
	}
	if trimmedDisp != "" {
		out.DisplayName = trimmedDisp
	} else if out.Username != "" {
		out.DisplayName = out.Username
	} else {
		out.DisplayName = actorLabel(out.Actor, "")
	}

	// Collect stats across rooms visible to the viewer (public or shared, or all for self/admin).
	var schemas []string
	if curSchema == "public" {
		rows, qerr := s.Pool.Query(ctx, `SELECT r.status, coalesce(r.schema_name,'')
			FROM public.rooms r
			JOIN public.room_members rm ON rm.room_id=r.id
			WHERE rm.actor=$1
				AND ($3 OR $1=$2 OR r.visibility='public' OR EXISTS (
					SELECT 1 FROM public.room_members vm WHERE vm.room_id=r.id AND vm.actor=$2
				))`, target, viewer, isAdmin)
		if qerr == nil {
			for rows.Next() {
				var st, sn string
				if rows.Scan(&st, &sn) == nil {
					out.Stats.RoomsPlayed++
					if st == "running" {
						out.Stats.RoomsActive++
					} else if st == "finished" {
						out.Stats.RoomsFinished++
					}
					if strings.HasPrefix(sn, "room_") && len(sn) <= 24 {
						schemas = append(schemas, sn)
					}
				}
			}
			rows.Close()
		}
	} else {
		schemas = []string{curSchema}
	}

	for _, sn := range schemas {
		_ = pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
			if sn != curSchema {
				if _, err := tx.Exec(ctx, "SET LOCAL search_path TO "+pgx.Identifier{sn}.Sanitize()+", public"); err != nil {
					return err
				}
			}
			var founded int
			_ = tx.QueryRow(ctx, "SELECT count(*)::int FROM audit_logs WHERE tg_id=$1 AND action='found'", target).Scan(&founded)
			out.Stats.CountriesFounded += founded

			var cid int64
			if err := tx.QueryRow(ctx, "SELECT country_id FROM members WHERE tg_id=$1", target).Scan(&cid); err != nil || cid <= 0 {
				return nil
			}
			var pts int64
			if tx.QueryRow(ctx, "SELECT coalesce(points,0) FROM scores WHERE id=$1", cid).Scan(&pts) == nil && pts > out.Stats.BestPoints {
				out.Stats.BestPoints = pts
			}
			var caps, trades int
			_ = tx.QueryRow(ctx, "SELECT count(*)::int FROM events WHERE kind='capture' AND target=$1", cid).Scan(&caps)
			_ = tx.QueryRow(ctx, "SELECT count(*)::int FROM events WHERE kind IN ('trade','world_trade','barter','lease') AND (source=$1 OR target=$1)", cid).Scan(&trades)
			out.Stats.TotalCaptures += caps
			out.Stats.TotalTrades += trades

			var finalRaw []byte
			if tx.QueryRow(ctx, "SELECT final_ranking FROM world").Scan(&finalRaw) == nil && len(finalRaw) > 0 {
				var fr struct {
					Countries []struct {
						ID     int64 `json:"id"`
						Rank   int   `json:"rank"`
						Points int64 `json:"points"`
					} `json:"countries"`
				}
				if json.Unmarshal(finalRaw, &fr) == nil {
					for _, c := range fr.Countries {
						if c.ID == cid {
							if c.Points > out.Stats.BestPoints {
								out.Stats.BestPoints = c.Points
							}
							if c.Rank == 1 {
								out.Stats.Wins++
							}
							break
						}
					}
				}
			}
			return nil
		})
	}
	return out, nil
}
