package server

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"golang.org/x/oauth2"
)

func TestWebsite(t *testing.T) {
	s, a, _ := setup(t)
	a.do(t, "countries", aFound, 200)
	a.must(t, "GET", "auth/telegram", "", "", 404)
	s.TelegramPlayers = true
	s.Admin.BotID = 777
	if s.ConfigureWebsite("http://invalid.local", "test") == nil {
		t.Fatal("insecure website")
	}
	if err := s.ConfigureWebsite("https://game.example", "test"); err != nil {
		t.Fatal(err)
	}
	a.must(t, "GET", "state", "", "", 401)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Web.verifier = oidc.NewVerifier(issuer, &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}}, &oidc.Config{ClientID: "777", Now: s.now})
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "777" || pass != "test" || r.FormValue("client_id") != "777" || r.FormValue("redirect_uri") != "https://game.example/api/v1/auth/callback" || r.FormValue("code") != oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) {
			t.Error("wrong client or PKCE")
			w.WriteHeader(400)
			return
		}
		now := s.now()
		signed, err := jwt.Signed(signer).Claims(map[string]any{"iss": issuer, "sub": "opaque-subject", "id": 123, "aud": "777", "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()}).Serialize()
		if err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"access_token":"sample","token_type":"Bearer","id_token":%q}`, signed)
	}))
	defer endpoint.Close()
	s.Web.config.Endpoint.TokenURL = endpoint.URL
	join := strings.Repeat("a", 32)
	start := a.call("GET", "auth/telegram?join="+join, "", "")
	redirect, err := url.Parse(start.Header().Get("Location"))
	if err != nil || start.Code != 303 || redirect.Host != "oauth.telegram.org" || redirect.Query().Get("code_challenge_method") != "S256" {
		t.Fatal("wrong redirect")
	}
	cb := "auth/callback?state=" + redirect.Query().Get("state") + "&code=" + redirect.Query().Get("code_challenge")
	if a.call("GET", cb, "", "").Header().Get("Location") != "/?login=failed" {
		t.Fatal("missing browser binding")
	}
	browser := player{h: s.Handler(), c: start.Result().Cookies()[0]}
	result := browser.call("GET", cb, "", "")
	if result.Header().Get("Location") != "/?join="+join {
		t.Fatal("login failed", result.Code, result.Header().Get("Location"))
	}
	if browser.call("GET", cb, "", "").Header().Get("Location") != "/?login=failed" {
		t.Fatal("replayed callback")
	}
	var session *http.Cookie
	for _, c := range result.Result().Cookies() {
		if c.Name == sessionCookie {
			session = c
		}
	}
	if session == nil || !session.Secure || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode {
		t.Fatal("session cookie")
	}
	browser.c = session
	if state := browser.read(t); !state.WebSession || state.Country != nil {
		t.Fatal("local and Telegram profiles merged")
	}
	browser.do(t, "countries", bFound, 200)
	s.BotToken = "test-bot"
	id, err := s.telegramProfile(t.Context(), sampleMiniApp(s.now(), s.BotToken))
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.snapshot(t.Context(), id, false)
	if err != nil || snapshot.Country == nil || snapshot.Country.Name != "Восток" {
		t.Fatal("wrong account", err)
	}
	// Expired sessions must be rejected even before background cleanup.
	if _, err = s.Pool.Exec(t.Context(), "UPDATE web_sessions SET expires_at=$1", s.now()); err != nil {
		t.Fatal(err)
	}
	browser.must(t, "GET", "state", "", "", 401)
	if _, err = s.Pool.Exec(t.Context(), "UPDATE web_sessions SET expires_at=$1", s.now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	browser.must(t, "POST", "auth/logout", "", "", 204)
	browser.must(t, "GET", "state", "", "", 401)
}
