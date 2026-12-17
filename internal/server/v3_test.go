package server

import (
	"encoding/json"
	"testing"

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
