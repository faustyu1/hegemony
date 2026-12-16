package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
)

// The browser uses its own clock and PostgreSQL schema. No public game commands
// are enabled by running these tests against the local PostgreSQL service.
func TestBrowserCampaign(t *testing.T) {
	if os.Getenv("HEGEMONY_BROWSER") != "1" {
		t.Skip("set HEGEMONY_BROWSER=1 after building web/dist")
	}
	app, _, _ := setup(t)
	app.Admin.Mode = "local"
	app.StartServices(t.Context())
	mux := http.NewServeMux()
	mux.Handle("/api/", app.Handler())
	mux.Handle("/", http.FileServer(http.Dir("../../web/dist")))
	server := httptest.NewServer(mux)
	defer server.Close()
	index, err := os.ReadFile("../../web/dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	admin := http.NewServeMux()
	admin.Handle("/api/", app.Operator())
	admin.Handle("/", http.FileServer(http.Dir("../../web/dist")))
	admin.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(bytes.Replace(index, []byte("<html "), []byte("<html data-operator data-test-season "), 1))
	})
	operator := httptest.NewServer(admin)
	defer operator.Close()
	// Exercise a real collapse without altering the campaign under test.
	demo, p, _ := setup(t)
	p.do(t, "countries", aFound, 200)
	seedHunger(t, demo)
	for i := range 10 {
		advanceDay(t, demo, i)
	}
	demo.StartServices(t.Context())
	serve := func(handler http.Handler) *httptest.Server {
		m := http.NewServeMux()
		m.Handle("/api/", handler)
		m.Handle("/", http.FileServer(http.Dir("../../web/dist")))
		return httptest.NewServer(m)
	}
	ruins := serve(demo.Handler())
	defer ruins.Close()
	loginApp, _, _ := setup(t)
	loginApp.TelegramPlayers = true
	loginApp.Admin.BotID = 777
	if err := loginApp.ConfigureWebsite("https://game.example", "placeholder"); err != nil {
		t.Fatal(err)
	}
	login := serve(loginApp.Handler())
	defer login.Close()
	cmd := exec.CommandContext(t.Context(), "node", "../../web/tests/campaign.mjs", server.URL, operator.URL, ruins.URL, login.URL)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
