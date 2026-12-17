package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *Server) checkNotBanned(ctx context.Context, actor int64) error {
	if actor <= 0 || s.isGlobalAdmin(ctx, actor) {
		return nil
	}
	var banned bool
	var reason string
	if err := s.Pool.QueryRow(ctx, "SELECT banned, ban_reason FROM profiles WHERE id=$1", actor).Scan(&banned, &reason); err == nil && banned {
		msg := "Доступ к игре заблокирован администратором."
		if strings.TrimSpace(reason) != "" {
			msg += " Причина: " + strings.TrimSpace(reason)
		}
		return problem{"banned", msg, 403}
	}
	return nil
}

func (s *Server) profile(w http.ResponseWriter, r *http.Request, create bool) (int64, error) {
	ctx := r.Context()
	if s.TelegramPlayers {
		var id int64
		var err error
		if raw := r.Header.Get("X-Telegram-Init-Data"); raw != "" {
			id, err = s.telegramProfile(ctx, raw)
		} else {
			id, err = s.websiteProfile(r)
		}
		if err != nil {
			return 0, err
		}
		return id, s.checkNotBanned(ctx, id)
	}
	var id int64
	if cookie, err := r.Cookie("hegemony"); err == nil {
		digest := sha256.Sum256([]byte(cookie.Value))
		err = s.Pool.QueryRow(ctx, "SELECT id FROM profiles WHERE digest=$1", digest[:]).Scan(&id)
		if err == nil {
			return id, s.checkNotBanned(ctx, id)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
	}
	if !create {
		return 0, problem{"profile", "Обновите страницу для входа в локальный мир.", 401}
	}
	raw := make([]byte, 32)
	rand.Read(raw)
	value := hex.EncodeToString(raw)
	digest := sha256.Sum256([]byte(value))
	if err := s.Pool.QueryRow(ctx, "INSERT INTO profiles(digest) VALUES($1) RETURNING id", digest[:]).Scan(&id); err != nil {
		return 0, err
	}
	http.SetCookie(w, &http.Cookie{Name: "hegemony", Value: value, Path: "/api/v1", MaxAge: 2592000, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	return id, nil
}

var commandKey = regexp.MustCompile("^[a-zA-Z0-9_-]{8,80}$")

func (s *Server) jsonEndpoint(fn func(http.ResponseWriter, *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		v, err := fn(w, r)
		if err != nil {
			p, ok := err.(problem)
			if !ok {
				log.Printf("request %s %s: %v", r.Method, r.URL.Path, err)
				p = problem{"unavailable", "Сервер занят. Повторите запрос.", 503}
			}
			w.WriteHeader(p.Status)
			v = p
		}
		if v != nil {
			json.NewEncoder(w).Encode(v)
		}
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/auth/telegram", s.auth)
	mux.HandleFunc("GET /api/v1/auth/callback", s.auth)
	mux.HandleFunc("POST /api/v1/auth/logout", s.auth)
	mux.HandleFunc("GET /api/v1/map.png", s.mapHandler)
	mux.HandleFunc("GET /api/v1/map", s.mapHandler)
	mux.HandleFunc("GET /api/v1/live", s.live)
	mux.HandleFunc("GET /api/v1/audit", s.operatorRoute)
	mux.HandleFunc("POST /api/v1/admin/actions", s.operatorRoute)
	mux.HandleFunc("GET /api/v1/admin/backups/{name}", s.operatorRoute)

	// Lobby & room management routes.
	mux.HandleFunc("GET /api/v1/me", s.jsonEndpoint(s.handleMe))
	mux.HandleFunc("PUT /api/v1/me/notifications", s.jsonEndpoint(s.handleMeNotifications))
	mux.HandleFunc("PUT /api/v1/me/privacy", s.jsonEndpoint(s.handleMePrivacy))
	mux.HandleFunc("GET /api/v1/players/{id}/profile", s.jsonEndpoint(s.handlePlayerProfile))
	mux.HandleFunc("GET /api/v1/admin/rooms", s.jsonEndpoint(s.handleAdminRooms))
	mux.HandleFunc("GET /api/v1/admin/players", s.jsonEndpoint(s.handleAdminPlayers))
	mux.HandleFunc("POST /api/v1/admin/players/{id}/ban", s.jsonEndpoint(s.handleAdminBanPlayer))
	mux.HandleFunc("GET /api/v1/showcase-maps", s.jsonEndpoint(s.handleShowcaseMaps))
	mux.HandleFunc("GET /api/v1/rooms", s.jsonEndpoint(s.handleRoomsList))
	mux.HandleFunc("POST /api/v1/rooms", s.jsonEndpoint(s.handleRoomCreate))
	mux.HandleFunc("POST /api/v1/rooms/import", s.jsonEndpoint(s.handleRoomImport))
	mux.HandleFunc("GET /api/v1/rooms/{code}/export", s.handleRoomExport)
	mux.HandleFunc("POST /api/v1/maps/preview", s.jsonEndpoint(s.handleMapPreview))
	mux.HandleFunc("GET /api/v1/rooms/by-code/{code}/preview", s.jsonEndpoint(s.handleRoomPreviewByCode))
	mux.HandleFunc("GET /api/v1/rooms/{code}", s.jsonEndpoint(s.handleRoomDetail))
	mux.HandleFunc("PATCH /api/v1/rooms/{code}", s.jsonEndpoint(s.handleRoomUpdate))
	mux.HandleFunc("POST /api/v1/rooms/{code}/join", s.jsonEndpoint(s.handleRoomJoin))
	mux.HandleFunc("POST /api/v1/rooms/{code}/leave", s.jsonEndpoint(s.handleRoomLeave))
	mux.HandleFunc("POST /api/v1/rooms/{code}/kick", s.jsonEndpoint(s.handleRoomKick))
	mux.HandleFunc("POST /api/v1/rooms/{code}/start", s.jsonEndpoint(s.handleRoomStart))
	mux.HandleFunc("POST /api/v1/rooms/{code}/host-action", s.jsonEndpoint(s.handleRoomHostAction))
	mux.HandleFunc("DELETE /api/v1/rooms/{code}", s.jsonEndpoint(s.handleRoomDelete))
	mux.HandleFunc("GET /api/v1/rooms/{code}/live", s.liveRoom)
	mux.HandleFunc("GET /api/v1/rooms/{code}/map.png", s.mapHandler)
	mux.HandleFunc("GET /api/v1/rooms/{code}/map", s.mapHandler)

	routes := map[string]string{
		"GET /health":                          "health",
		"GET /state":                           "state",
		"POST /countries":                      "found",
		"POST /provinces/{id}/build":           "build",
		"PUT /country/policy":                  "policy",
		"GET /market/orders":                   "orders",
		"POST /market/orders":                  "order",
		"POST /market/instant":                 "instant_trade",
		"POST /market/orders/{id}/decision":    "cancel",
		"POST /country/ready":                  "ready",
	}
	for route, name := range campaignRoutes {
		routes[route] = name
	}
	for route, action := range routes {
		method, path, _ := strings.Cut(route, " ")
		action := action
		// Legacy global path (kept for backwards compatibility & existing tests).
		mux.HandleFunc(method+" /api/v1"+path, s.jsonEndpoint(func(w http.ResponseWriter, r *http.Request) (any, error) {
			return s.handle(w, r, action)
		}))
		// Room-scoped path.
		if action != "health" {
			mux.HandleFunc(method+" /api/v1/rooms/{code}"+path, s.jsonEndpoint(func(w http.ResponseWriter, r *http.Request) (any, error) {
				rm, err := s.loadRoom(r.Context(), r.PathValue("code"))
				if err != nil {
					return nil, err
				}
				if rm.Status == "lobby" {
					return nil, problem{"not_started", "Игра в этой комнате ещё не началась.", 409}
				}
				r = r.WithContext(withRoom(r.Context(), rm))
				return s.handle(w, r, action)
			}))
		}
	}
	return mux
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request, action string) (any, error) {
	ctx := r.Context()
	if action == "health" {
		return map[string]bool{"ok": true}, s.Pool.Ping(ctx)
	}
	actor, err := s.profile(w, r, action == "state")
	if err != nil {
		return nil, err
	}
	if rm := roomFrom(ctx); rm != nil {
		var isMember bool
		if err := s.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM public.room_members WHERE room_id=$1 AND actor=$2)", rm.ID, actor).Scan(&isMember); err != nil {
			return nil, err
		}
		if !isMember && !s.isGlobalAdmin(ctx, actor) {
			return nil, problem{"not_member", "Вы не состоите в этой комнате.", 403}
		}
	}
	if r.Method == "GET" && action != "state" && action != "orders" {
		return s.campaignRead(ctx, actor, action)
	}
	if action == "orders" {
		return s.orders(ctx, actor)
	}
	if action == "state" {
		passive := r.URL.Query().Get("passive") == "true"
		now := s.now()
		w.Header().Set("X-Server-Time", strconv.FormatInt(now.UnixMilli(), 10))
		rm := roomFrom(ctx)
		nightPause := true
		roomTag := int64(0)
		if rm != nil {
			nightPause = rm.NightPause
			roomTag = rm.ID
		}
		tag := func(revision int64, phase string) string {
			return fmt.Sprintf(`"world-%d-%d-%d-%s"`, roomTag, actor, revision, phase)
		}
		if prev := r.Header.Get("If-None-Match"); passive && prev != "" {
			var revision int64
			var next time.Time
			var paused bool
			err := s.queryRoom(ctx, func(tx pgx.Tx) error {
				return tx.QueryRow(ctx, "SELECT revision,next_tick_at,paused FROM world").Scan(&revision, &next, &paused)
			})
			if err != nil {
				return nil, err
			}
			if prev == tag(revision, statusWithNight(now, next, paused, nightPause).Phase) {
				w.Header().Set("ETag", prev)
				w.WriteHeader(http.StatusNotModified)
				return nil, nil
			}
		}
		data, err := s.snapshot(ctx, actor, !passive)
		data.WebSession = s.TelegramPlayers && r.Header.Get("X-Telegram-Init-Data") == ""
		if err == nil {
			w.Header().Set("ETag", tag(data.Revision, data.Clock.Phase))
		}
		return data, err
	}
	if s.rateLimit(ctx, actor) {
		return nil, problem{"rate_limit", "Слишком много команд. Подождите несколько секунд.", 429}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 8193))
	key := r.Header.Get("Idempotency-Key")
	if err != nil || len(body) > 8192 || !commandKey.MatchString(key) {
		return nil, invalid
	}
	cmd := command{Actor: actor, Action: action, Key: key, Body: body, Hash: sha256.Sum256([]byte(r.Method + " " + r.URL.Path + "\n" + string(body)))}
	if r.PathValue("id") != "" {
		cmd.Province, err = strconv.Atoi(r.PathValue("id"))
		if err != nil || cmd.Province < 1 {
			return nil, invalid
		}
	}
	result, err := s.execute(ctx, cmd)
	if err == nil && action == "ready" {
		s.maybeAdvanceOnReady(ctx, result.Tick)
	}
	if err == nil && result.Invite != nil {
		return result.Invite, nil
	}
	return result, err
}
