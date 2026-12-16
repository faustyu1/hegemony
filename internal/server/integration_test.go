package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"hegemony/migrations"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("test_%d", time.Now().UnixNano())
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer pool.Close()
		if _, err := pool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	return pool
}

type player struct {
	h http.Handler
	c *http.Cookie
}

func (p player) call(method, path, body, key string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
	if p.c != nil {
		r.AddCookie(p.c)
	}
	r.Header.Set("Idempotency-Key", key)
	w := httptest.NewRecorder()
	p.h.ServeHTTP(w, r)
	return w
}

func (p player) must(t *testing.T, method, path, body, key string, code int) []byte {
	t.Helper()
	w := p.call(method, path, body, key)
	if w.Code != code {
		t.Fatalf("%s: %d want %d %s", path, w.Code, code, w.Body.String())
	}
	return w.Body.Bytes()
}

func (p player) read(t *testing.T) state {
	t.Helper()
	var s state
	if err := json.Unmarshal(p.must(t, "GET", "state", "", "", 200), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func setup(t *testing.T) (*Server, player, player) {
	pool := testPool(t)
	m, err := migrations.Init(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	app := &Server{Pool: pool, Map: m, clock: func() time.Time { return time.Date(2026, 12, 15, 14, 30, 0, 0, moscow) }, Admin: AdminConfig{BackupDir: t.TempDir()}, Dump: func(_ context.Context, path, snapshot string) error {
		return os.WriteFile(path, []byte(snapshot), 0600)
	}}
	if err = app.InitClock(t.Context()); err != nil {
		t.Fatal(err)
	}
	join := func() player {
		p := player{h: app.Handler()}
		w := p.call("GET", "state", "", "")
		if w.Code != 200 || len(w.Result().Cookies()) != 1 {
			t.Fatal(w.Code, w.Body.String())
		}
		p.c = w.Result().Cookies()[0]
		return p
	}
	return app, join(), join()
}

const aFound = `{"name":"Север","provinceId":1,"color":"#b44B34","flag":"diamond"}`
const bFound = `{"name":"Восток","provinceId":2,"color":"#0000FF","flag":"cross"}`

func TestCompetition(t *testing.T) {
	app, a, b := setup(t)
	ch := make(chan int, 2)
	go func() { ch <- a.call("POST", "countries", aFound, "found000").Code }()
	go func() {
		ch <- b.call("POST", "countries", strings.Replace(bFound, "Id\":2", "Id\":1", 1), "found000").Code
	}()
	x, y := <-ch, <-ch
	if x+y != 609 {
		t.Fatal(x, y)
	}
	if a.read(t).Country == nil {
		a, b = b, a
	}
	if b.read(t).Provinces[0].Soldiers != nil {
		t.Fatal("private garrison leaked")
	}
	b.must(t, "POST", "provinces/1/build", `{"building":"bank"}`, "denied00", 403)
	for range 2 {
		go func() { ch <- a.call("POST", "provinces/1/build", `{"building":"bank"}`, "build000").Code }()
	}
	if x, y := <-ch, <-ch; x != 200 || y != 200 {
		t.Fatal(x, y)
	}
	if a.read(t).Country.Gold != 40000 {
		t.Fatal("double charge")
	}
	a.must(t, "POST", "provinces/1/build", `{"building":"farm"}`, "build000", 409)
	a.must(t, "POST", "dev/ticks", `{"expectedTick":0}`, "blocked0", 404)
	app.Admin.Mode = "local"
	admin := player{h: app.Operator()}
	for i := range 2 {
		go func() {
			ch <- admin.call("POST", "admin/actions", `{"action":"advance","expectedTick":0}`, fmt.Sprintf("tick000%d", i)).Code
		}()
	}
	if x, y := <-ch, <-ch; x+y != 609 {
		t.Fatal(x, y)
	}
	s := a.read(t)
	if s.Tick != 1 || s.Country.Gold != 44840 || s.Country.Food != 11000 || *s.Provinces[0].Population != 13 {
		t.Fatal(s.Country)
	}
	a.must(t, "PUT", "country/policy", `{"taxRate":5001,"bordersOpen":true}`, "policy00", 400)
	a.must(t, "PUT", "country/policy", `{"taxRate":5000,"bordersOpen":false}`, "policy00", 200)
	a.must(t, "POST", "provinces/1/build", `{"building":"bank"}`, "build001", 200)
	a.must(t, "POST", "provinces/1/build", `{"building":"bank"}`, "build002", 409)
}

func TestTradeAndSignals(t *testing.T) {
	app, a, b := setup(t)
	a.must(t, "POST", "countries", aFound, "found000", 200)
	b.must(t, "POST", "countries", strings.Replace(bFound, "#0000FF", "#B44b34", 1), "found000", 409)
	b.must(t, "POST", "countries", bFound, "found000", 200)
	const buy = `{"side":"buy","quantity":10,"resource":"industry"}`
	const sell = `{"side":"sell","quantity":10,"resource":"industry"}`
	const orders = "market/orders"
	a.must(t, "POST", orders, buy, "order000", 409)
	tick := func(i int) {
		advanceDay(t, app, i)
	}
	for i := range 4 {
		tick(i)
	}
	initial := a.read(t).Country.Gold
	for i := range 3 {
		key := fmt.Sprintf("order%03d", i)
		a.must(t, "POST", orders, buy, key, 200)
		b.must(t, "POST", orders, sell, key, 200)
		b.must(t, "POST", orders, sell, key, 200)
		a, b = b, a
	}
	if a.read(t).Country.Gold != initial+2700 || b.read(t).Country.Gold != initial-3150 {
		t.Fatal("fee mismatch")
	}
	ctx := t.Context()
	for _, id := range []int64{a.read(t).Country.ID, b.read(t).Country.ID, a.read(t).Country.ID} {
		if _, err := app.Pool.Exec(ctx, "UPDATE provinces SET country_id=$1 WHERE id=3", id); err != nil {
			t.Fatal(err)
		}
	}
	result, err := app.audit(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if result["discrepancy"] != int64(0) || result["burned"] != int64(450) || len(result["signals"].([]map[string]any)) != 3 {
		t.Fatal(result)
	}
	if _, err = app.Pool.Exec(ctx, "DELETE FROM events"); err == nil {
		t.Fatal("immutable journal")
	}
	a.must(t, "POST", orders, buy, "reserve1", 200)
	b.must(t, "POST", "market/orders/7/decision", `{"action":"cancel"}`, "cancel01", 409)
	a.must(t, "POST", "market/orders/7/decision", `{"action":"cancel"}`, "cancel01", 200)
	a.must(t, "POST", orders, buy, "reserve2", 200)
	result, err = app.audit(ctx)
	if err != nil || result["reserved"] != int64(3000) || result["discrepancy"] != int64(0) {
		t.Fatal(result, err)
	}
	for i := 4; i < 12; i++ {
		tick(i)
	}
	result, err = app.audit(ctx)
	if err != nil || result["reserved"] != int64(0) || result["discrepancy"] != int64(0) || len(result["signals"].([]map[string]any)) != 0 {
		t.Fatal(result, err)
	}
	a.must(t, "GET", "audit", "", "", 404)
	if _, err = app.Pool.Exec(ctx, "UPDATE countries SET gold=gold+300 WHERE id=$1", a.read(t).Country.ID); err != nil {
		t.Fatal(err)
	}
	result, err = app.audit(ctx)
	if err != nil || result["discrepancy"] != int64(300) {
		t.Fatal(result, err)
	}
	if result["events"].([]map[string]any)[0]["tick"] != int64(12) {
		t.Fatal("wrong day on external change")
	}
}

func TestUpgrade(t *testing.T) {
	ctx := t.Context()
	pool := testPool(t)
	sql, err := os.ReadFile("../../migrations/001_world.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, string(sql)+`
 INSERT INTO world(geography,tick) VALUES('{"provinces":[{"id":1}]}',8);
 BEGIN;
 INSERT INTO countries(name,color,emblem,capital_id,gold) VALUES('Город','#123456','',1,35123);
 INSERT INTO provinces(id,country_id) VALUES(1,1);
 COMMIT;`)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		m, err := migrations.Init(ctx, pool)
		if err != nil || len(m.Provinces) != 1 {
			t.Fatal(err, m)
		}
	}
	var n int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM events e JOIN countries c ON c.id=e.target WHERE e.kind='opening' AND e.gold=35123 AND c.gold=35123 AND c.capital_id=1 AND e.tick=8 AND c.hunger_days=0 AND c.idle_days=0 AND c.collapse_reason IS NULL AND (SELECT max(version) FROM schema_versions)=10 AND NOT EXISTS(SELECT FROM ruins)`).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestReservedTurnover(t *testing.T) {
	app, a, b := setup(t)
	b.must(t, "POST", "dev/ticks", `{"expectedTick":0}`, "observer", 404)
	a.must(t, "POST", "countries", aFound, "found000", 200)
	for i := range 4 {
		advanceDay(t, app, i)
	}
	gold := a.read(t).Country.Gold
	const orders = "market/orders"
	const maxBuy = `{"side":"buy","quantity":100,"resource":"industry"}`
	const oneSell = `{"side":"sell","quantity":1,"resource":"food"}`
	a.must(t, "POST", orders, maxBuy, "order000", 200)
	a.must(t, "POST", orders, oneSell, "order001", 409)
	a.must(t, "POST", "market/orders/1/decision", `{"action":"cancel"}`, "cancel01", 200)
	a.must(t, "POST", orders, oneSell, "order001", 200)
	if a.read(t).Country.Gold != gold {
		t.Fatal("reserve was not refunded")
	}
}

func TestMigrationCollisionRollsBack(t *testing.T) {
	pool := testPool(t)
	ctx := t.Context()
	sql, err := os.ReadFile("../../migrations/001_world.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, string(sql)+`
 INSERT INTO world(geography) VALUES('{}');
 BEGIN;
 INSERT INTO countries(name,color,emblem,capital_id) VALUES('Город','#aAbbCC','',1),('Город 2','#aabbcc','',2);
 INSERT INTO provinces(id,country_id) VALUES(1,1),(2,2);
 COMMIT;`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = migrations.Init(ctx, pool); err == nil {
		t.Fatal("duplicate colors accepted")
	}
	var n int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM countries WHERE to_regclass('events') IS NULL`).Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if _, err = pool.Exec(ctx, "UPDATE countries SET color='#FF9900' WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	if _, err = migrations.Init(ctx, pool); err != nil {
		t.Fatal(err)
	}
}

func TestPassiveRefresh(t *testing.T) {
	_, p, other := setup(t)
	first := p.call("GET", "state", "", "")
	tag := first.Header().Get("ETag")
	if tag == "" {
		t.Fatal("missing tag")
	}
	check := func(p player, want int) {
		req := httptest.NewRequest("GET", "/api/v1/state?passive=true", nil)
		req.AddCookie(p.c)
		req.Header.Set("If-None-Match", tag)
		w := httptest.NewRecorder()
		p.h.ServeHTTP(w, req)
		if w.Code != want || (want == 304 && w.Body.Len() != 0) {
			t.Fatalf("status %d size %d", w.Code, w.Body.Len())
		}
	}
	check(p, 304)
	check(other, 200)
	other.must(t, "POST", "countries", aFound, "found000", 200)
	check(p, 200)
}
