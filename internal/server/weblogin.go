package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"
)

const (
	issuer        = "https://oauth.telegram.org"
	loginCookie   = "__Host-hgm-login"
	sessionCookie = "__Host-hegemony"
	sessionLife   = 30 * 24 * time.Hour
	loginLife     = 10 * time.Minute
)

var validInvite = regexp.MustCompile("^(join_)?[a-f0-9]{32}$")
var validRoomCode = regexp.MustCompile("^[a-z0-9]{6,16}$")

type Website struct {
	config   oauth2.Config
	verifier *oidc.IDTokenVerifier
	client   *http.Client
}

func (s *Server) ConfigureWebsite(base, secret string) error {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" || s.Admin.BotID <= 0 || secret == "" || !s.TelegramPlayers {
		return errors.New("website requires Telegram mode, HTTPS origin, bot ID and client secret")
	}
	id := strconv.FormatInt(s.Admin.BotID, 10)
	client := &http.Client{Timeout: 8 * time.Second}
	keys := oidc.NewRemoteKeySet(oidc.ClientContext(context.Background(), client), issuer+"/.well-known/jwks.json")
	s.Web = &Website{config: oauth2.Config{
		ClientID: id, ClientSecret: secret, RedirectURL: "https://" + u.Host + "/api/v1/auth/callback",
		Scopes:   []string{"openid", "profile"},
		Endpoint: oauth2.Endpoint{AuthURL: issuer + "/auth", TokenURL: issuer + "/token", AuthStyle: oauth2.AuthStyleInHeader},
	}, client: client, verifier: oidc.NewVerifier(issuer, keys, &oidc.Config{ClientID: id, Now: s.now, SupportedSigningAlgs: []string{"RS256", "ES256", "EdDSA"}})}
	return nil
}

func browserCookie(w http.ResponseWriter, name, value string, life time.Duration) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: int(life / time.Second)})
}
func digest(value string) []byte { sum := sha256.Sum256([]byte(value)); return sum[:] }
func (s *Server) websiteProfile(r *http.Request) (int64, error) {
	if s.Web == nil {
		return 0, problem{"mini_only", "Откройте игру из Telegram.", 401}
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		var id int64
		err = s.Pool.QueryRow(r.Context(), "SELECT actor FROM web_sessions WHERE digest=$1 AND expires_at>$2", digest(c.Value), s.now()).Scan(&id)
		if !errors.Is(err, pgx.ErrNoRows) {
			return id, err
		}
	}
	return 0, problem{"login", "Войдите через Telegram.", 401}
}

func (s *Server) auth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !s.TelegramPlayers || s.Web == nil {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	q := r.URL.Query()
	now := s.now()
	switch r.URL.Path {
	case "/api/v1/auth/logout":
		if c, err := r.Cookie(sessionCookie); err == nil {
			if _, err := s.Pool.Exec(ctx, "DELETE FROM web_sessions WHERE digest=$1", digest(c.Value)); err != nil {
				w.WriteHeader(503)
				return
			}
		}
		browserCookie(w, sessionCookie, "", -time.Second)
		w.WriteHeader(http.StatusNoContent)
	case "/api/v1/auth/telegram":
		state, browser, verifier := rand.Text(), rand.Text(), oauth2.GenerateVerifier()
		invite := q.Get("join")
		if !validInvite.MatchString(invite) {
			invite = ""
		}
		roomCode := strings.ToLower(strings.TrimSpace(q.Get("room")))
		if !validRoomCode.MatchString(roomCode) {
			roomCode = ""
		}
		_, err := s.Pool.Exec(ctx, `WITH expired AS (DELETE FROM web_logins WHERE expires_at<=$5),
   stale AS (DELETE FROM web_sessions WHERE expires_at<=$5)
   INSERT INTO web_logins(digest,browser,verifier,invite,room_code,expires_at) VALUES($1,$2,$3,$4,$7,$6)`, digest(state), digest(browser), verifier, invite, now, now.Add(loginLife), roomCode)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		browserCookie(w, loginCookie, browser, loginLife)
		http.Redirect(w, r, s.Web.config.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier)), http.StatusSeeOther)
	case "/api/v1/auth/callback":
		if oauthErr := q.Get("error"); oauthErr != "" {
			log.Printf("weblogin callback oauth error: %s (%s)", oauthErr, q.Get("error_description"))
		}
		browser, err := r.Cookie(loginCookie)
		var verifier, invite, roomCode string
		if err != nil || q.Get("state") == "" {
			log.Printf("weblogin callback missing cookie or state: cookie_err=%v has_state=%v", err, q.Get("state") != "")
			http.Redirect(w, r, "/?login=failed", http.StatusSeeOther)
			return
		}
		if err := s.Pool.QueryRow(ctx, `DELETE FROM web_logins WHERE digest=$1 AND browser=$2 AND expires_at>$3 RETURNING verifier,invite,room_code`, digest(q.Get("state")), digest(browser.Value), now).Scan(&verifier, &invite, &roomCode); err != nil {
			log.Printf("weblogin callback state lookup failed: %v", err)
			http.Redirect(w, r, "/?login=failed", http.StatusSeeOther)
			return
		}
		browserCookie(w, loginCookie, "", -time.Second)
		dest := url.Values{}
		if roomCode != "" {
			dest.Set("room", roomCode)
		}
		if invite != "" {
			dest.Set("join", invite)
		}
		value := s.openSession(ctx, q.Get("code"), verifier)
		if value == "" {
			dest.Set("login", "failed")
		} else {
			browserCookie(w, sessionCookie, value, sessionLife)
		}
		http.Redirect(w, r, (&url.URL{Path: "/", RawQuery: dest.Encode()}).String(), http.StatusSeeOther)
	}
}

func (s *Server) openSession(ctx context.Context, code, verifier string) string {
	if code == "" {
		log.Printf("weblogin openSession: empty code")
		return ""
	}
	web := s.Web
	token, err := web.config.Exchange(oidc.ClientContext(ctx, web.client), code, oauth2.VerifierOption(verifier), oauth2.SetAuthURLParam("client_id", web.config.ClientID))
	if err != nil {
		log.Printf("weblogin token exchange failed: %v", err)
		return ""
	}
	raw, _ := token.Extra("id_token").(string)
	idToken, err := web.verifier.Verify(ctx, raw)
	now := s.now()
	if err != nil {
		log.Printf("weblogin id_token verify failed: %v", err)
		return ""
	}
	if idToken.Subject == "" || idToken.IssuedAt.Before(now.Add(-loginLife)) || idToken.IssuedAt.After(now.Add(30*time.Second)) {
		log.Printf("weblogin id_token claims window failed: sub=%q iat=%s now=%s", idToken.Subject, idToken.IssuedAt, now)
		return ""
	}
	var claims struct {
		ID       json.RawMessage `json:"id"`
		Name     string          `json:"name"`
		Username string          `json:"preferred_username"`
	}
	if err := idToken.Claims(&claims); err != nil {
		log.Printf("weblogin id_token decode failed: %v", err)
		return ""
	}
	var userID int64
	if len(claims.ID) > 0 {
		rawID := strings.Trim(strings.TrimSpace(string(claims.ID)), `"`)
		if parsed, err := strconv.ParseInt(rawID, 10, 64); err == nil && parsed > 0 {
			userID = parsed
		}
	}
	if userID <= 0 {
		if parsed, err := strconv.ParseInt(idToken.Subject, 10, 64); err == nil && parsed > 0 {
			userID = parsed
		}
	}
	if userID <= 0 {
		log.Printf("weblogin missing numeric user id (sub=%q)", idToken.Subject)
		return ""
	}
	actor, err := s.linkedProfile(ctx, userID)
	if err != nil {
		log.Printf("weblogin linkedProfile failed: %v", err)
		return ""
	}
	displayName := strings.TrimSpace(claims.Name)
	if displayName == "" && claims.Username != "" {
		displayName = "@" + strings.TrimPrefix(strings.TrimSpace(claims.Username), "@")
	}
	if displayName != "" {
		if len([]rune(displayName)) > 48 {
			displayName = string([]rune(displayName)[:48])
		}
		_, _ = s.Pool.Exec(ctx, "UPDATE profiles SET display_name=$2 WHERE id=$1", actor, displayName)
	}
	value := rand.Text() + rand.Text()
	if _, err = s.Pool.Exec(ctx, "INSERT INTO web_sessions(digest,actor,expires_at) VALUES($1,$2,$3)", digest(value), actor, now.Add(sessionLife)); err != nil {
		log.Printf("weblogin insert session failed: %v", err)
		return ""
	}
	return value
}
