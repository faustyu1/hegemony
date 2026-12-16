package server

import (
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

func (s *Server) profile(w http.ResponseWriter, r *http.Request, create bool) (int64, error) {
	ctx := r.Context()
	if s.TelegramPlayers {
		if raw := r.Header.Get("X-Telegram-Init-Data"); raw != "" {
			return s.telegramProfile(ctx, raw)
		}
		return s.websiteProfile(r)
	}
	var id int64
	if cookie, err := r.Cookie("hegemony"); err == nil {
		digest := sha256.Sum256([]byte(cookie.Value))
		err = s.Pool.QueryRow(ctx, "SELECT id FROM profiles WHERE digest=$1", digest[:]).Scan(&id)
		if err == nil {
			return id, nil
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

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/auth/telegram", s.auth)
	mux.HandleFunc("GET /api/v1/auth/callback", s.auth)
	mux.HandleFunc("POST /api/v1/auth/logout", s.auth)
	mux.HandleFunc("GET /api/v1/map.png", s.mapHandler)
	mux.HandleFunc("GET /api/v1/map", s.mapHandler)
	mux.HandleFunc("GET /api/v1/live", s.live)
	routes := map[string]string{"GET /api/v1/health": "health", "GET /api/v1/state": "state", "POST /api/v1/countries": "found", "POST /api/v1/provinces/{id}/build": "build", "PUT /api/v1/country/policy": "policy"}
	routes["GET /api/v1/market/orders"] = "orders"
	routes["POST /api/v1/market/orders"] = "order"
	routes["POST /api/v1/market/orders/{id}/decision"] = "cancel"
	for route, name := range campaignRoutes {
		method, path, _ := strings.Cut(route, " ")
		routes[method+" /api/v1"+path] = name
	}
	for route, action := range routes {
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			v, err := s.handle(w, r, action)
			if err != nil {
				p, ok := err.(problem)
				if !ok {
					log.Printf("request %s: %v", action, err)
					p = problem{"unavailable", "Сервер занят. Повторите запрос.", 503}
				}
				w.WriteHeader(p.Status)
				v = p
			}
			if v != nil {
				json.NewEncoder(w).Encode(v)
			}
		})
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
		tag := func(revision int64, phase string) string {
			return fmt.Sprintf(`"world-%d-%d-%s"`, actor, revision, phase)
		}
		if prev := r.Header.Get("If-None-Match"); passive && prev != "" {
			var revision int64
			var next time.Time
			var paused bool
			if err := s.Pool.QueryRow(ctx, "SELECT revision,next_tick_at,paused FROM world").Scan(&revision, &next, &paused); err != nil {
				return nil, err
			}
			if prev == tag(revision, status(now, next, paused).Phase) {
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
	if err == nil && result.Invite != nil {
		return result.Invite, nil
	}
	return result, err
}
