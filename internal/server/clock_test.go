package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"
)

func advanceDay(t *testing.T, app *Server, i int) {
	t.Helper()
	app.Admin.Mode = "local"
	admin := player{h: app.Operator()}
	admin.must(t, "POST", "admin/actions", fmt.Sprintf(`{"action":"advance","expectedTick":%d}`, i), fmt.Sprintf("tick%06d", i), 200)
}

func TestMoscowSchedule(t *testing.T) {
	for _, test := range []struct {
		hour, next int
		phase      string
	}{{0, 12, "night"}, {3, 12, "night"}, {8, 12, "night"}, {9, 12, "day"}, {11, 12, "day"}, {12, 15, "day"}, {15, 18, "day"}, {18, 21, "day"}, {21, 24, "day"}, {23, 24, "day"}} {
		now := time.Date(2026, 12, 31, test.hour, 0, 0, 0, moscow).UTC()
		next := nextSlot(now)
		if !next.Equal(time.Date(2026, 12, 31, test.next, 0, 0, 0, moscow)) || status(now, next, false).Phase != test.phase {
			t.Fatal(test, next)
		}
	}
}

func TestMidnightAndReopening(t *testing.T) {
	app, p, q := setup(t)
	ctx := t.Context()
	app.Admin.Mode = "local"
	admin := player{h: app.Operator()}
	now := time.Date(2026, 12, 15, 23, 59, 59, 0, moscow)
	app.clock = func() time.Time { return now }
	_, err := app.Pool.Exec(ctx, "UPDATE world SET next_tick_at=$1", nextSlot(now))
	if err != nil {
		t.Fatal(err)
	}
	p.must(t, "POST", "countries", aFound, "found000", 200)
	now = now.Add(time.Second)
	p.must(t, "POST", "provinces/1/build", `{"building":"bank"}`, "build000", 409)
	dump := app.Dump
	app.Dump = func(context.Context, string, string) error { return errors.New("backup failed") }
	if _, err := app.due(ctx); err == nil || p.read(t).Tick != 0 {
		t.Fatal("failed backup advanced the day")
	}
	app.Dump = dump
	ch := make(chan error, 2)
	for range 2 {
		go func() { _, err := app.due(ctx); ch <- err }()
	}
	for range 2 {
		if err := <-ch; err != nil {
			t.Fatal(err)
		}
	}
	night := p.read(t)
	if night.Tick != 1 || night.Clock.Phase != "night" || night.Clock.OpensAt == nil || night.Clock.OpensAt.In(moscow).Hour() != 9 || night.Clock.NextTickAt.In(moscow).Hour() != 12 {
		t.Fatal(night.Clock, night.Tick)
	}
	if night.Country.Quarantine != 3 {
		t.Fatal(night.Country)
	}
	for _, test := range []struct{ path, body string }{{"countries", bFound}, {"provinces/1/build", `{"building":"bank"}`}, {"market/orders", "{}"}, {"market/orders/1/decision", "{}"}} {
		var failure problem
		if err := json.Unmarshal(q.must(t, "POST", test.path, test.body, "night000", 409), &failure); err != nil || failure.Code != "night" {
			t.Fatal(test, err, failure)
		}
	}
	p.must(t, "PUT", "country/policy", `{"taxRate":2500,"bordersOpen":true}`, "policy00", 409)
	admin.must(t, "POST", "admin/actions", `{"action":"advance","expectedTick":1}`, "admin999", 409)
	tag := p.call("GET", "state", "", "").Header().Get("ETag")
	now = now.Add(9*time.Hour - time.Second)
	p.must(t, "POST", "provinces/1/build", `{"building":"bank"}`, "build000", 409)
	now = now.Add(time.Second)
	req := httptest.NewRequest("GET", "/api/v1/state?passive=true", nil)
	req.AddCookie(p.c)
	req.Header.Set("If-None-Match", tag)
	w := httptest.NewRecorder()
	p.h.ServeHTTP(w, req)
	if w.Code != 200 || w.Header().Get("ETag") == tag {
		t.Fatal("stale night cache")
	}
	if _, err := app.due(ctx); err != nil {
		t.Fatal(err)
	}
	day := p.read(t)
	if day.Tick != 1 || day.Clock.Phase != "day" || day.Country.Gold != night.Country.Gold {
		t.Fatal("unexpected morning tick")
	}
	p.must(t, "POST", "provinces/1/build", `{"building":"bank"}`, "build000", 200)
	now = now.Add(3 * time.Hour)
	if err := app.InitClock(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := app.due(ctx); err != nil {
		t.Fatal(err)
	}
	if noon := p.read(t); noon.Tick != 2 || noon.Clock.NextTickAt.In(moscow).Hour() != 15 {
		t.Fatal("noon tick")
	}
	var n int
	if err := app.Pool.QueryRow(ctx, "SELECT count(*) FROM admin_actions WHERE actor='scheduler' AND backup IS NOT NULL").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}

func TestClockRestartAndPause(t *testing.T) {
	app, p, _ := setup(t)
	now := app.now()
	app.clock = func() time.Time { return now }
	app.Admin.Mode = "local"
	admin := player{h: app.Operator()}
	now = now.Add(24 * time.Hour)
	for range 6 {
		if _, err := app.due(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if p.read(t).Tick != 5 {
		t.Fatal("catch-up must process five slots")
	}
	admin.must(t, "POST", "admin/actions", `{"action":"pause","expectedTick":5}`, "pause000", 200)
	now = now.Add(24 * time.Hour)
	if _, err := app.due(t.Context()); err != nil {
		t.Fatal(err)
	}
	admin.must(t, "POST", "admin/actions", `{"action":"resume","expectedTick":5}`, "resume00", 200)
	if day := p.read(t); day.Tick != 5 || !day.Clock.NextTickAt.Equal(nextSlot(now)) {
		t.Fatal(day.Clock)
	}
	advanceDay(t, app, 5)
	if day := p.read(t); day.Tick != 6 || !day.Clock.NextTickAt.Equal(nextSlot(now)) {
		t.Fatal(day.Clock)
	}
}
