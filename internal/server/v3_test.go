package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"hegemony/internal/world"
)

func TestV3GrandHubs(t *testing.T) {
	for _, tc := range []struct {
		provs int
		want  int
	}{
		{40, 1},
		{100, 2},
		{200, 3},
	} {
		m, st := world.GenerateWithConfig(world.Config{Seed: 42, Provinces: tc.provs, WaterMode: "archipelago", Islandness: 45, Rivers: 35, Hills: 40})
		found := 0
		for _, p := range m.Provinces {
			if p.Modifier == "grand_hub" {
				found++
			}
		}
		if found != tc.want || st.GrandHubs != tc.want {
			t.Fatalf("provs=%d: got %d hubs (stats %d), want %d", tc.provs, found, st.GrandHubs, tc.want)
		}
	}
}

func TestV3PartialMarketAndInstant(t *testing.T) {
	app, a, b := setup(t)
	a.must(t, "POST", "countries", aFound, "found000", 200)
	b.must(t, "POST", "countries", bFound, "found000", 200)
	for i := range 4 {
		advanceDay(t, app, i)
	}
	// A sells 20 food, B buys 8 food -> 8 filled, 12 left open on A's order.
	a.must(t, "POST", "market/orders", `{"quantity":20,"side":"sell","resource":"food"}`, "sell0001", 200)
	b.must(t, "POST", "market/orders", `{"quantity":8,"side":"buy","resource":"food"}`, "buy00001", 200)

	raw := a.must(t, "GET", "market/orders", "", "", 200)
	var list struct {
		Items []struct {
			Terms struct {
				Quantity int `json:"quantity"`
				Side     string `json:"side"`
			} `json:"terms"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].Terms.Side != "sell" || list.Items[0].Terms.Quantity != 12 {
		t.Fatalf("expected 1 open sell order of qty 12, got %+v", list.Items)
	}

	// B buys 5 food instantly on world market.
	before := b.read(t).Country.Food
	b.must(t, "POST", "market/instant", `{"quantity":5,"side":"buy","resource":"food"}`, "inst0001", 200)
	after := b.read(t).Country.Food
	if after != before+500 {
		t.Fatalf("expected food +%d, got +%d", 500, after-before)
	}
}

func TestV3ForecastReadyBotsAndTimelapse(t *testing.T) {
	app, a, _ := setup(t)
	ctx := t.Context()
	// Spawn 2 bots directly into the test schema.
	tx, err := app.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := spawnBots(ctx, tx, app.Map, 2); err != nil {
		t.Fatal(err)
	}
	if err := recordTimelapseTx(ctx, tx, 0); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	// Pick a free province not occupied by bots.
	var freeID int
	if err := app.Pool.QueryRow(ctx, "SELECT id FROM provinces WHERE country_id IS NULL ORDER BY id LIMIT 1").Scan(&freeID); err != nil {
		t.Fatal(err)
	}
	foundBody, _ := json.Marshal(map[string]any{"name": "Игрок", "color": "#118844", "flag": "stripe", "provinceId": freeID})
	a.must(t, "POST", "countries", string(foundBody), "found000", 200)

	st := a.read(t)
	if st.Forecast == nil {
		t.Fatal("expected forecast in state")
	}
	if st.Ready == nil || st.Ready.Total != 1 || st.Ready.Count != 0 || st.Ready.Ready {
		t.Fatalf("unexpected ready state (bots must be excluded): %+v", st.Ready)
	}

	// Clicking ready as the sole human country must advance the tick automatically.
	a.must(t, "POST", "country/ready", `{}`, "ready001", 200)
	st2 := a.read(t)
	if st2.Tick != 1 {
		t.Fatalf("expected tick 1 after all humans ready, got %d", st2.Tick)
	}

	// Timelapse must have at least 2 frames (tick 0 and tick 1).
	tlRaw := a.must(t, "GET", "timelapse", "", "", 200)
	var tl struct {
		Frames []struct {
			Tick int64 `json:"tick"`
		} `json:"frames"`
	}
	if err := json.Unmarshal(tlRaw, &tl); err != nil {
		t.Fatal(err)
	}
	if len(tl.Frames) < 2 {
		t.Fatalf("expected >= 2 timelapse frames, got %d", len(tl.Frames))
	}

	// Toggle DM notifications via /api/v1/me/notifications.
	a.must(t, "PUT", "me/notifications", `{"notifyDm":false}`, "", 200)
	var notify bool
	if err := app.Pool.QueryRow(ctx, "SELECT notify_dm FROM profiles WHERE id=1").Scan(&notify); err != nil || notify {
		t.Fatalf("expected notify_dm=false, got %v err=%v", notify, err)
	}
}

func TestV3AdvancedBots(t *testing.T) {
	app, a, _ := setup(t)
	ctx := t.Context()
	tx, err := app.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := spawnBots(ctx, tx, app.Map, 4); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	// Simulate 10 game days with 4 archetypes running.
	for i := range 10 {
		advanceDay(t, app, i)
	}

	var totalBuildings, totalTech, negCount int
	if err := app.Pool.QueryRow(ctx, `SELECT
		coalesce((SELECT sum(cardinality(p.buildings))::int FROM provinces p JOIN countries c ON c.id=p.country_id WHERE c.is_bot),0),
		coalesce((SELECT sum(economy+military+state_level)::int FROM countries WHERE is_bot),0),
		coalesce((SELECT count(*)::int FROM countries WHERE is_bot AND (gold<0 OR food<0 OR industry<0)),0)`).
		Scan(&totalBuildings, &totalTech, &negCount); err != nil {
		t.Fatal(err)
	}
	if negCount != 0 {
		t.Fatalf("bots ended with negative resources: %d", negCount)
	}
	if totalBuildings < 8 {
		t.Fatalf("expected bots to build >= 8 buildings across 10 ticks, got %d", totalBuildings)
	}
	if totalTech < 2 {
		t.Fatalf("expected bots to complete >= 2 tech levels across 10 ticks, got %d", totalTech)
	}

	// Verify ranking returns botStyle for bot nations.
	raw := a.must(t, "GET", "ranking", "", "", 200)
	var board struct {
		Countries []struct {
			Name     string `json:"name"`
			IsBot    bool   `json:"isBot"`
			BotStyle string `json:"botStyle"`
		} `json:"countries"`
	}
	if err := json.Unmarshal(raw, &board); err != nil {
		t.Fatal(err)
	}
	seenStyles := map[string]bool{}
	for _, c := range board.Countries {
		if c.IsBot && c.BotStyle != "" {
			seenStyles[c.BotStyle] = true
		}
	}
	if len(seenStyles) < 4 {
		t.Fatalf("expected 4 distinct botStyle labels, got %+v", seenStyles)
	}
}

func TestV3BansAntiBotAndUsernames(t *testing.T) {
	app, a, b := setup(t)
	ctx := t.Context()
	// Ensure both profiles exist.
	a.must(t, "GET", "state", "", "", 200)
	b.must(t, "GET", "state", "", "", 200)

	// Make A a global admin with Telegram username, B a regular user without avatar.
	app.Admin.TelegramID = 777001
	if _, err := app.Pool.Exec(ctx, "INSERT INTO player_links(actor,telegram_id) VALUES(1,777001)"); err != nil {
		t.Fatal(err)
	}
	app.syncTelegramProfile(ctx, 1, tgUserMeta{ID: 777001, FirstName: "Главный", Username: "chief_admin", PhotoURL: "https://t.me/i/userpic/1.jpg", LanguageCode: "ru"})

	// Anti-bot filter check on B (missing avatar, username, telegram, language).
	abRaw, _ := json.Marshal(antiBotConfig{Enabled: true, RequireTelegram: true, RequireAvatar: true, RequireUsername: true, AllowedLanguages: []string{"ru"}})
	tx, err := app.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.checkAntiBot(ctx, tx, 2, abRaw); err == nil {
		t.Fatal("expected antibot to block B")
	}
	if err := app.checkAntiBot(ctx, tx, 1, abRaw); err != nil {
		t.Fatalf("expected admin/verified A to pass antibot, got %v", err)
	}
	_ = tx.Rollback(ctx)

	// A sends a chat message and state reports latestChatId + authorName = @chief_admin.
	a.must(t, "POST", "countries", aFound, "found000", 200)
	a.must(t, "POST", "country/messages", `{"body":"Всем привет!","poll":false}`, "msg00001", 200)
	st := a.read(t)
	if st.LatestChatID == 0 || st.LatestChatActor != 1 {
		t.Fatalf("expected latestChatId/Actor set, got %d / %d", st.LatestChatID, st.LatestChatActor)
	}
	cRaw := a.must(t, "GET", "country/council", "", "", 200)
	var councilResp struct {
		Messages []struct {
			AuthorName string `json:"authorName"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(cRaw, &councilResp); err != nil || len(councilResp.Messages) != 1 || councilResp.Messages[0].AuthorName != "Главный" {
		t.Fatalf("expected 'Главный' authorName, got %s err=%v", string(cRaw), err)
	}

	// Hide username via privacy toggle -> B no longer sees A's username in profile, A still sees it.
	a.must(t, "PUT", "me/privacy", `{"showUsername":false}`, "", 200)
	pRaw := b.must(t, "GET", "players/1/profile", "", "", 200)
	var pubProf struct {
		DisplayName string `json:"displayName"`
		Username    string `json:"username"`
	}
	if err := json.Unmarshal(pRaw, &pubProf); err != nil || pubProf.DisplayName != "Главный" || pubProf.Username != "" {
		t.Fatalf("expected hidden username for viewer B, got %s err=%v", string(pRaw), err)
	}

	// Admin bans B -> B gets 403 on next request.
	a.must(t, "POST", "admin/players/2/ban", `{"banned":true,"reason":"спам"}`, "", 200)
	b.must(t, "GET", "state", "", "", 403)

	// Admin unbans B -> B can access again.
	a.must(t, "POST", "admin/players/2/ban", `{"banned":false}`, "", 200)
	b.must(t, "GET", "state", "", "", 200)
}

func TestV3ProfileAndFinalReveal(t *testing.T) {
	app, a, b := setup(t)
	a.must(t, "POST", "countries", aFound, "found000", 200)
	b.must(t, "POST", "countries", `{"name":"Дальняя","color":"#5533aa","flag":"cross","provinceId":80}`, "found000", 200)

	// Before final, distant B province should have "?" intel from A's perspective.
	st := a.read(t)
	var bProvBefore *visible
	for i := range st.Provinces {
		if st.Provinces[i].ID == 80 {
			bProvBefore = &st.Provinces[i]
			break
		}
	}
	if bProvBefore == nil || bProvBefore.Intel != "?" || bProvBefore.Soldiers != nil {
		t.Fatalf("expected fog-of-war '?' before final, got %+v", bProvBefore)
	}

	// Mark season finished -> intel cleared and exact soldiers/population revealed!
	if _, err := app.Pool.Exec(t.Context(), `UPDATE world SET paused=true, final_ranking='{"countries":[{"id":1,"rank":1,"points":500}],"alliances":[],"final":true}'::jsonb`); err != nil {
		t.Fatal(err)
	}
	stFinal := a.read(t)
	var bProvAfter *visible
	for i := range stFinal.Provinces {
		if stFinal.Provinces[i].ID == 80 {
			bProvAfter = &stFinal.Provinces[i]
			break
		}
	}
	if bProvAfter == nil || bProvAfter.Intel != "" || bProvAfter.Soldiers == nil {
		t.Fatalf("expected full reveal after final, got %+v", bProvAfter)
	}

	// Player profile endpoint works for both self and other viewer, returning stats.
	pRaw := b.must(t, "GET", "players/1/profile", "", "", 200)
	var prof struct {
		Actor int64 `json:"actor"`
		IsMe  bool  `json:"isMe"`
		Stats struct {
			CountriesFounded int `json:"countriesFounded"`
			Wins             int `json:"wins"`
		} `json:"stats"`
	}
	if err := json.Unmarshal(pRaw, &prof); err != nil || prof.Actor != 1 || prof.IsMe || prof.Stats.CountriesFounded != 1 || prof.Stats.Wins != 1 {
		t.Fatalf("unexpected profile response: %s err=%v", string(pRaw), err)
	}
}

func TestV3ProfileEnumerationBlocked(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	app := &Server{Pool: pool, Admin: AdminConfig{Mode: "local", TelegramID: 9990001}}
	if _, err := pool.Exec(ctx, "DELETE FROM public.room_members WHERE room_id IN (SELECT id FROM public.rooms WHERE name LIKE 'EnumTest%')"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM public.rooms WHERE name LIKE 'EnumTest%'"); err != nil {
		t.Fatal(err)
	}
	mkDigest := func(tok string) []byte {
		d := sha256.Sum256([]byte(tok))
		return d[:]
	}
	strangerTok := "enum_tok_stranger_test_0001"
	coplayerTok := "enum_tok_coplayer_test_0002"
	targetTok := "enum_tok_target_test_0003"
	adminTok := "enum_tok_admin_test_0004"

	var targetID, coplayerID, strangerID, adminID int64
	if err := pool.QueryRow(ctx, "INSERT INTO public.profiles(digest, display_name, show_username, telegram_username, banned) VALUES($1, 'Target User', true, 'target_u', true) RETURNING id", mkDigest(targetTok)).Scan(&targetID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO public.profiles(digest, display_name) VALUES($1, 'Coplayer User') RETURNING id", mkDigest(coplayerTok)).Scan(&coplayerID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO public.profiles(digest, display_name) VALUES($1, 'Stranger User') RETURNING id", mkDigest(strangerTok)).Scan(&strangerID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO public.profiles(digest, display_name) VALUES($1, 'Admin User') RETURNING id", mkDigest(adminTok)).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO public.player_links(telegram_id, actor) VALUES(9990001, $1) ON CONFLICT (telegram_id) DO UPDATE SET actor=$1", adminID); err != nil {
		t.Fatal(err)
	}
	var roomID int64
	code := fmt.Sprintf("enum%04d", targetID%10000)
	if err := pool.QueryRow(ctx, `INSERT INTO public.rooms(code, name, visibility, host_actor, max_players, bots_count, season_days, tick_interval_minutes, status, map_config, map_stats, map_data)
		VALUES($1, 'EnumTest Room', 'private', $2, 4, 0, 10, 60, 'lobby', '{}'::jsonb, '{}'::jsonb, '{}'::jsonb) RETURNING id`, code, targetID).Scan(&roomID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO public.room_members(room_id, actor, role) VALUES($1,$2,'host'),($1,$3,'player')", roomID, targetID, coplayerID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM public.room_members WHERE room_id=$1", roomID)
		_, _ = pool.Exec(context.Background(), "DELETE FROM public.rooms WHERE id=$1", roomID)
		_, _ = pool.Exec(context.Background(), "DELETE FROM public.player_links WHERE telegram_id=9990001")
		_, _ = pool.Exec(context.Background(), "DELETE FROM public.profiles WHERE id IN ($1,$2,$3,$4)", targetID, coplayerID, strangerID, adminID)
	})

	srv := httptest.NewServer(app.Handler())
	t.Cleanup(srv.Close)

	reqProfile := func(tok string, id int64) (int, []byte) {
		req, _ := http.NewRequest("GET", fmt.Sprintf("%s/api/v1/players/%d/profile", srv.URL, id), nil)
		req.AddCookie(&http.Cookie{Name: "hegemony", Value: tok})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}

	// 1. Unrelated stranger cannot look up target by sequential ID.
	if st, body := reqProfile(strangerTok, targetID); st != 404 {
		t.Fatalf("expected 404 for stranger lookup, got %d: %s", st, string(body))
	}
	// 2. Co-player in shared room gets 200, but banned status is hidden.
	st, body := reqProfile(coplayerTok, targetID)
	if st != 200 {
		t.Fatalf("expected 200 for co-player lookup, got %d: %s", st, string(body))
	}
	var cp struct {
		Actor  int64 `json:"actor"`
		Banned bool  `json:"banned"`
	}
	if err := json.Unmarshal(body, &cp); err != nil || cp.Actor != targetID || cp.Banned {
		t.Fatalf("co-player should not see banned flag: %s err=%v", string(body), err)
	}
	// 3. Banned target cannot query profiles (blocked with 403).
	if st, body := reqProfile(targetTok, targetID); st != 403 {
		t.Fatalf("expected 403 for banned viewer, got %d: %s", st, string(body))
	}
	// 4. Global admin gets 200 and sees banned flag.
	st, body = reqProfile(adminTok, targetID)
	if st != 200 {
		t.Fatalf("expected 200 for admin lookup, got %d: %s", st, string(body))
	}
	if err := json.Unmarshal(body, &cp); err != nil || cp.Actor != targetID || !cp.Banned {
		t.Fatalf("admin should see banned flag: %s err=%v", string(body), err)
	}
}
