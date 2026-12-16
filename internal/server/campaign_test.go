package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
)

var lenKey atomic.Int64

func (p player) do(t *testing.T, path, body string, status int) []byte {
	t.Helper()
	return p.must(t, "POST", path, body, fmt.Sprintf("test_%08x", lenKey.Add(1)), status)
}
func rich(t *testing.T, s *Server, id int) {
	t.Helper()
	s.Admin.Mode = "local"
	player{h: s.Operator()}.do(t, "admin/actions", fmt.Sprintf(`{"action":"adjust","countryId":%d,"reason":"Проверка","expectedTick":0,"gold":500000,"food":200000,"industry":200000}`, id), 200)
}
func books(t *testing.T, s *Server) {
	t.Helper()
	audit, err := s.audit(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if audit["discrepancy"] != int64(0) {
		t.Fatalf("unbalanced gold: %v", audit["discrepancy"])
	}
}
func TestCouncil(t *testing.T) {
	s, a, b := setup(t)
	a.do(t, "countries", aFound, 200)
	b.do(t, "applications", `{"countryId":1}`, 409)
	a.do(t, "country/recruiting", `{"open":true}`, 200)
	b.do(t, "applications", `{"countryId":1}`, 200)
	a.must(t, "GET", "country/council", "", "", 200)
	a.do(t, "applications/1/decision", `{"accept":true}`, 200)
	b.do(t, "country/focus", `{"branch":"economy","level":1}`, 403)
	a.do(t, "members/2/role", `{"role":"minister_economy"}`, 200)
	b.do(t, "country/focus", `{"branch":"economy","level":1}`, 200)
	b.do(t, "country/messages", `{"body":"Строим банк?","poll":true}`, 200)
	a.do(t, "country/messages/1/vote", `{"yes":true}`, 200)
	advanceDay(t, s, 0)
	if c := a.read(t); c.Country.Report.Coop != 1500 || c.Tech.Research == nil {
		t.Fatal("missing coop/research")
	}
	a.do(t, "members/2/role", `{"role":"owner"}`, 200)
	if a.read(t).Role != "minister_economy" || b.read(t).Role != "owner" {
		t.Fatal("invalid succession")
	}
	a.do(t, "country/membership", `{"action":"leave"}`, 200)
	var inv invitation
	if err := json.Unmarshal(b.do(t, "country/invites", `{"uses":1}`, 200), &inv); err != nil || len(inv.Code) != 32 {
		t.Fatal(inv, err)
	}
	a.do(t, "country/join", fmt.Sprintf(`{"code":"%s"}`, inv.Code), 200)
	advanceDay(t, s, 1)
	if c := a.read(t); c.Tech.Economy != 1 || c.Tech.Research != nil {
		t.Fatal("research incomplete")
	}
	books(t, s)
}
func TestExpansionCycle(t *testing.T) {
	s, a, b := setup(t)
	river := s.Map.Borders[0]
	for _, r := range s.Map.Borders {
		if r.River {
			river = r
			break
		}
	}
	a.do(t, "countries", strings.Replace(aFound, "Id\":1", fmt.Sprintf("Id\":%d", river.A), 1), 200)
	rich(t, s, 1)
	a.do(t, "country/focus", `{"branch":"state","level":1}`, 200)
	a.do(t, "country/focus", `{"branch":"economy","level":1}`, 409)
	base := fmt.Sprintf("provinces/%d/", river.A)
	a.do(t, base+"build", `{"building":"barracks"}`, 200)
	a.do(t, base+"recruit", `{"unit":"soldier","amount":5}`, 200)
	advanceDay(t, s, 0)
	if *a.read(t).Provinces[river.A-1].Soldiers != 5 {
		t.Fatal("daily capacity")
	}
	advanceDay(t, s, 1)
	link := fmt.Sprintf(`{"fromId":%d,"toId":%d}`, river.A, river.B)
	a.do(t, "colonies", link, 409)
	a.do(t, "bridges", link, 200)
	a.do(t, "colonies", link, 200)
	if b.read(t).Provinces[river.B-1].CanFound {
		t.Fatal("reservation")
	}
	b.do(t, "countries", strings.Replace(bFound, "Id\":2", fmt.Sprintf("Id\":%d", river.B), 1), 409)
	advanceDay(t, s, 2)
	if a.read(t).Provinces[river.B-1].OwnerID != 1 {
		t.Fatal("settlement failed")
	}
	a.do(t, "country/capital", fmt.Sprintf(`{"provinceId":%d}`, river.B), 200)
	a.do(t, fmt.Sprintf("buildings/%d/demolish", river.A*10+1), `{"confirm":true,"building":"barracks"}`, 200)
	a.do(t, "orders", fmt.Sprintf(`{"action":"move","fromId":%d,"toId":%d,"units":{"soldiers":2,"tanks":0,"cruisers":0}}`, river.A, river.B), 200)
	a.do(t, "orders", fmt.Sprintf(`{"action":"move","fromId":%d,"toId":%d,"units":{"soldiers":2,"tanks":0,"cruisers":0}}`, river.B, river.A), 409)
	books(t, s)
}
func pair(t *testing.T) (*Server, player, player, int, int) {
	t.Helper()
	s, a, b := setup(t)
	for _, edge := range s.Map.Borders {
		if !edge.River {
			a.do(t, "countries", strings.Replace(aFound, "Id\":1", fmt.Sprintf("Id\":%d", edge.A), 1), 200)
			b.do(t, "countries", strings.Replace(bFound, "Id\":2", fmt.Sprintf("Id\":%d", edge.B), 1), 200)
			rich(t, s, 1)
			rich(t, s, 2)
			for i := range 4 {
				advanceDay(t, s, i)
			}
			return s, a, b, edge.A, edge.B
		}
	}
	t.Fatal("no neighbors")
	return nil, a, b, 0, 0
}
func TestTreatiesAndContracts(t *testing.T) {
	s, a, b, x, _ := pair(t)
	a.do(t, "pacts", `{"kind":"nap","ticks":8,"countryId":2}`, 200)
	b.do(t, "pacts/1/decision", `{"action":"accept"}`, 200)
	a.do(t, "pacts", `{"kind":"war","countryId":2}`, 409)
	a.do(t, "pacts", `{"kind":"trade_route","countryId":2}`, 200)
	b.do(t, "pacts/2/decision", `{"action":"accept"}`, 200)
	advanceDay(t, s, 4)
	if a.read(t).Country.Report.Trade != 3000 {
		t.Fatal("trade route")
	}
	a.do(t, "alliances", `{"name":"Союз","tag":"СЗ"}`, 200)
	a.do(t, "alliance/invitations", `{"countryId":2}`, 200)
	b.do(t, "alliance/invitations/1/decision", `{"accept":true}`, 200)
	b.do(t, "alliance/deposits", `{"gold":1000}`, 200)
	a.must(t, "GET", "diplomacy", "", "", 200)
	if b.read(t).Provinces[x-1].Soldiers == nil {
		t.Fatal("ally visibility")
	}
	a.do(t, "market/contracts", `{"countryId":2,"give":{"resource":"gold","amount":1000},"receive":{"resource":"food","amount":10}}`, 409)
	a.do(t, "market/contracts", `{"countryId":2,"give":{"resource":"gold","amount":1000},"receive":{"resource":"food","amount":1000}}`, 200)
	books(t, s)
	b.do(t, "market/contracts/1/decision", `{"action":"accept"}`, 200)
	b.do(t, "market/contracts/1/decision", `{"action":"accept"}`, 409)
	a.do(t, "market/contracts", fmt.Sprintf(`{"countryId":2,"provinceId":%d,"units":{"soldiers":1,"tanks":0,"cruisers":0},"ticks":1,"gold":400}`, x), 200)
	b.do(t, "market/contracts/2/decision", `{"action":"accept"}`, 200)
	if len(b.read(t).Groups) != 1 {
		t.Fatal("no lease")
	}
	advanceDay(t, s, 5)
	if len(b.read(t).Groups) != 0 {
		t.Fatal("lease never returned")
	}
	b.do(t, "alliance/members", `{"countryId":2}`, 200)
	a.do(t, "alliance/members", `{"countryId":1}`, 200)
	books(t, s)
}
func TestBattleAndSeason(t *testing.T) {
	s, a, b, x, y := pair(t)
	if a.read(t).Provinces[y-1].Soldiers != nil {
		t.Fatal("private count")
	}
	a.do(t, "pacts", `{"kind":"war","countryId":2}`, 200)
	if _, err := s.Pool.Exec(t.Context(), "UPDATE provinces SET soldiers=12 WHERE id=$1", x); err != nil {
		t.Fatal(err)
	}
	a.do(t, "orders", fmt.Sprintf(`{"action":"assault","fromId":%d,"toId":%d,"units":{"soldiers":10,"tanks":0,"cruisers":0}}`, x, y), 200)
	if b.read(t).Country != nil || a.read(t).Provinces[y-1].OwnerID != 1 {
		t.Fatal("capital capture")
	}
	admin := player{h: s.Operator()}
	admin.do(t, "admin/actions", `{"action":"finish","confirm":"ЗАВЕРШИТЬ","reason":"Проверка","expectedTick":4}`, 200)
	if !a.read(t).Final || !strings.Contains(string(b.must(t, "GET", "ranking", "", "", 200)), `"final":true`) {
		t.Fatal("final")
	}
	admin.do(t, "admin/actions", `{"action":"resume","expectedTick":4}`, 409)
	a.do(t, "provinces/1/build", `{"building":"farm"}`, 409)
	books(t, s)
}

func TestLiberation(t *testing.T) {
	s, a, b, x, y := pair(t)
	ctx := t.Context()
	if _, err := s.Pool.Exec(ctx, "UPDATE countries SET state_level=4 WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, "UPDATE provinces SET soldiers=12 WHERE id=$1", x); err != nil {
		t.Fatal(err)
	}
	a.do(t, "pacts", `{"kind":"war","countryId":2}`, 200)
	a.do(t, "orders", fmt.Sprintf(`{"action":"assault","fromId":%d,"toId":%d,"units":{"soldiers":10,"tanks":0,"cruisers":0}}`, x, y), 200)
	if st := b.read(t); st.Country == nil || !st.Tech.Underground || st.Country.CapitalID != 0 {
		t.Fatal("not underground")
	}
	b.do(t, "market/orders", `{"side":"buy","quantity":1,"resource":"food"}`, 403)
	for i := 4; i < 12; i++ {
		advanceDay(t, s, i)
	}
	if st := b.read(t); st.Tech.Resistance != 8 {
		t.Fatal(st.Tech)
	}
	order := fmt.Sprintf(`{"provinceId":%d}`, y)
	b.do(t, "resistance", order, 409)
	if _, err := s.Pool.Exec(ctx, "UPDATE provinces SET soldiers=1 WHERE id=$1", y); err != nil {
		t.Fatal(err)
	}
	b.do(t, "resistance", order, 200)
	if st := b.read(t); st.Country.CapitalID != y || st.Tech.Underground || *st.Provinces[y-1].Soldiers != 3 {
		t.Fatal("revolt incomplete")
	}
	books(t, s)
}

func TestTechnologyAndStrike(t *testing.T) {
	s, a, b, x, y := pair(t)
	ctx := t.Context()
	if _, err := s.Pool.Exec(ctx, "UPDATE countries SET economy=3,military=1 WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("provinces/%d/", x)
	a.do(t, base+"build", `{"building":"factory"}`, 200)
	a.do(t, base+"recruit", `{"unit":"tank","amount":2}`, 409)
	if _, err := s.Pool.Exec(ctx, "UPDATE countries SET military=4 WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	a.do(t, base+"recruit", `{"unit":"tank","amount":2}`, 200)
	advanceDay(t, s, 4)
	if *a.read(t).Provinces[x-1].Tanks != 1 {
		t.Fatal("no tank")
	}
	a.do(t, "pacts", `{"kind":"war","countryId":2}`, 200)
	for _, k := range []string{"drone", "bomb", "strategic"} {
		a.do(t, "strikes", fmt.Sprintf(`{"kind":"%s","fromId":%d,"toId":%d}`, k, x, y), 200)
	}
	if p := b.read(t).Provinces[y-1]; p.Radiation != 11 || *p.Population != 0 || *p.Soldiers != 0 {
		t.Fatal("invalid strike outcome")
	}
	for i := 5; i < 11; i++ {
		advanceDay(t, s, i)
	}
	if p := b.read(t).Provinces[y-1]; p.Radiation != 0 || *p.Population != 1 {
		t.Fatal("recovery")
	}
	books(t, s)
}
func TestCrisisAndMigration(t *testing.T) {
	s, a, b, x, y := pair(t)
	ctx := t.Context()
	if _, err := s.Pool.Exec(ctx, "UPDATE countries SET happiness=3000 WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	pop := *a.read(t).Provinces[x-1].Population
	advanceDay(t, s, 4)
	if *a.read(t).Provinces[x-1].Population != pop-1 || *b.read(t).Provinces[y-1].Population != pop+2 {
		t.Fatal("migration mismatch")
	}
	if _, err := s.Pool.Exec(ctx, "UPDATE countries SET happiness=600,borders_open=false WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, "UPDATE provinces SET country_id=1,population=8 WHERE id=559"); err != nil {
		t.Fatal(err)
	}
	advanceDay(t, s, 5)
	if a.read(t).Provinces[558].OwnerID != 0 || a.read(t).Country.CapitalID != x {
		t.Fatal("secession")
	}
}
func TestWartimeFund(t *testing.T) {
	s, a, b, x, _ := pair(t)
	a.do(t, "alliances", `{"name":"Альянс","tag":"СЗ"}`, 200)
	a.do(t, "alliance/deposits", `{"gold":1000}`, 200)
	a.do(t, fmt.Sprintf("provinces/%d/build", x), `{"building":"barracks"}`, 200)
	b.do(t, "pacts", `{"countryId":1,"kind":"war"}`, 200)
	advanceDay(t, s, 4)
	if a.read(t).Country.Report.Maintenance != 0 {
		t.Fatal("fund did not pay")
	}
	books(t, s)
}

func TestPortOrders(t *testing.T) {
	s, a, b := setup(t)
	var x, y int
	for _, p := range s.Map.Provinces {
		if p.Terrain != "coast" {
			continue
		}
		if x == 0 {
			x = p.ID
		}
		if p.ID > 100 {
			y = p.ID
			break
		}
	}
	if x == 0 || x > 100 || y == 0 {
		t.Fatal("missing port sites")
	}
	a.do(t, "countries", strings.Replace(aFound, "Id\":1", fmt.Sprintf("Id\":%d", x), 1), 200)
	b.do(t, "countries", strings.Replace(bFound, "Id\":2", fmt.Sprintf("Id\":%d", y), 1), 200)
	for i, p := range []player{a, b} {
		rich(t, s, i+1)
		id := []int{x, y}[i]
		p.do(t, fmt.Sprintf("provinces/%d/build", id), `{"building":"port"}`, 200)
		p.do(t, fmt.Sprintf("provinces/%d/recruit", id), fmt.Sprintf(`{"unit":"cruiser","amount":%d}`, 2-i), 200)
	}
	advanceDay(t, s, 0)
	advanceDay(t, s, 1)
	fight := fmt.Sprintf(`{"action":"naval","fromId":%d,"toId":%d,"units":{"soldiers":0,"tanks":0,"cruisers":2}}`, x, y)
	a.do(t, "orders", fight, 409)
	a.do(t, "pacts", `{"kind":"war","countryId":2}`, 200)
	a.do(t, "orders", fight, 200)
	after := b.read(t).Provinces[y-1]
	if after.OwnerID != 2 || *after.Soldiers != 2 || *after.Cruisers != 0 || a.read(t).Provinces[x-1].Ready.Cruisers != 0 {
		t.Fatal("sea order affected land or allowed a second move")
	}
	books(t, s)
}

func TestDissolution(t *testing.T) {
	s, a, _, x, _ := pair(t)
	a.do(t, "alliances", `{"name":"Лига","tag":"ЛГ"}`, 200)
	a.do(t, "alliance/deposits", `{"gold":1000}`, 200)
	a.do(t, fmt.Sprintf("provinces/%d/build", x), `{"building":"barracks"}`, 200)
	a.do(t, fmt.Sprintf("provinces/%d/recruit", x), `{"unit":"soldier","amount":1}`, 200)
	a.do(t, fmt.Sprintf("buildings/%d/demolish", x*10+1), `{"confirm":true,"building":"barracks"}`, 200)
	if len(a.read(t).Queue) != 0 {
		t.Fatal("queue survived demolition")
	}
	a.do(t, "country/membership", `{"action":"dissolve"}`, 200)
	after := a.read(t)
	if !after.Founded || after.Provinces[x-1].CanFound {
		t.Fatal("founding available again")
	}
	a.do(t, "countries", aFound, 409)
	books(t, s)
}

func TestConcurrentAllianceInvites(t *testing.T) {
	s, a, b, _, _ := pair(t)
	c := player{h: s.Handler()}
	c.c = c.call("GET", "state", "", "").Result().Cookies()[0]
	c.do(t, "countries", `{"name":"Остров","color":"#202020","flag":"stripe","provinceId":560}`, 200)
	a.do(t, "alliances", `{"name":"Север","tag":"СВ"}`, 200)
	b.do(t, "alliances", `{"name":"Юг","tag":"ЮГ"}`, 200)
	for _, p := range []player{a, b} {
		p.do(t, "alliance/invitations", `{"countryId":3}`, 200)
	}
	c.do(t, "alliance/invitations/2/decision", `{"accept":true}`, 200)
	c.do(t, "alliance/invitations/1/decision", `{"accept":true}`, 409)
	var n int
	if err := s.Pool.QueryRow(t.Context(), "SELECT count(*) FROM ally_invites WHERE target=3").Scan(&n); err != nil || n != 0 {
		t.Fatal(err, n)
	}
	books(t, s)
}

func TestAuditPages(t *testing.T) {
	s, a, b, _, _ := pair(t)
	a.do(t, "market/orders", `{"side":"buy","quantity":20,"resource":"food"}`, 200)
	b.do(t, "market/orders", `{"side":"sell","quantity":20,"resource":"food"}`, 200)
	if _, err := s.Pool.Exec(t.Context(), "INSERT INTO events(kind) SELECT 'test' FROM generate_series(1,205)"); err != nil {
		t.Fatal(err)
	}
	admin := player{h: s.Operator()}
	type page struct {
		More   bool
		Events []struct {
			ID   int64
			Kind string
		}
		Flows []struct{ Gold, Fee int64 }
	}
	read := func(q string) page {
		var p page
		if err := json.Unmarshal(admin.must(t, "GET", "audit"+q, "", "", 200), &p); err != nil {
			t.Fatal(err)
		}
		if len(p.Flows) != 1 || p.Flows[0].Gold != 2000 || p.Flows[0].Fee != 100 {
			t.Fatal(p.Flows)
		}
		return p
	}
	first := read("")
	if len(first.Events) != 200 || !first.More {
		t.Fatal("missing cursor")
	}
	cursor := first.Events[199].ID
	other := read(fmt.Sprintf("?before=%d", cursor))
	if len(other.Events) == 0 || other.Events[0].ID >= cursor || other.More {
		t.Fatal("unexpected second page")
	}
	filtered := read("?q=trade")
	if len(filtered.Events) != 1 || filtered.Events[0].Kind != "trade" {
		t.Fatal("search")
	}
	admin.must(t, "GET", "audit?before=-5", "", "", 400)
	books(t, s)
}
