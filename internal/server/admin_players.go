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
	like := "%" + q + "%"
	rows, err := s.Pool.Query(r.Context(), `
		SELECT p.id, coalesce(p.telegram_username,''), coalesce(p.display_name,''),
			coalesce(l.telegram_id, 0), p.has_avatar, p.is_premium, coalesce(p.language_code,''),
			p.banned, coalesce(p.ban_reason,''), p.banned_at, p.created_at
		FROM profiles p
		LEFT JOIN player_links l ON l.actor = p.id
		WHERE $1 = ''
			OR p.id::text = $1
			OR l.telegram_id::text = $1
			OR p.telegram_username ILIKE $2
			OR p.display_name ILIKE $2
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
	return map[string]any{"ok": true, "actor": target, "banned": in.Banned}, nil
}
