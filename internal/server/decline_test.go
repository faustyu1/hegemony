package server

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func seedHunger(t *testing.T, s *Server) {
	t.Helper()
	if _, err := s.Pool.Exec(t.Context(), `UPDATE countries SET food=0 WHERE id=1; UPDATE provinces SET population=7,buildings='{bank,house}' WHERE country_id=1`); err != nil {
		t.Fatal(err)
	}
}
func TestCollapseAndRestore(t *testing.T) {
	s, a, b, x, _ := pair(t)
	seedHunger(t, s)
	for i := 4; i < 14; i++ {
		if i == 12 {
			a.do(t, "market/orders", `{"side":"buy","quantity":20,"resource":"food"}`, 200)
		}
		advanceDay(t, s, i)
		if i == 10 {
			c := a.read(t).Country
			if c == nil || c.HungerDays != 7 || !c.Report.BuildingLost || c.Report.LostPeople != 1 {
				t.Fatal(c)
			}
		}
	}
	st := a.read(t)
	p := st.Provinces[x-1]
	if st.Country != nil || !st.Founded || p.Ruin == nil || p.CanFound || p.Ruin.Cause != "hunger" || p.Ruin.Since != 14 || p.Ruin.Expires != 29 || p.OwnerID != 0 {
		t.Fatal("missing ruins", p.Ruin)
	}
	var g int
	if err := s.Pool.QueryRow(t.Context(), "SELECT gold FROM countries WHERE id=1 AND archived_at IS NOT NULL AND collapse_reason='hunger' AND NOT EXISTS(SELECT FROM scores WHERE id=1)").Scan(&g); err != nil || g != 0 {
		t.Fatal(err, g)
	}
	var warnings int
	if err := s.Pool.QueryRow(t.Context(), "SELECT count(*) FROM notices WHERE country_id=1 AND body LIKE 'Голод, день %'").Scan(&warnings); err != nil || warnings != 4 {
		t.Fatal("missing warnings", err, warnings)
	}
	before := b.read(t).Country.Gold
	path := fmt.Sprintf("ruins/%d/restore", x)
	b.do(t, path, `{"formerId":2}`, 409)
	if b.read(t).Country.Gold != before {
		t.Fatal("charged stale command")
	}
	b.do(t, path, `{"formerId":1}`, 200)
	b.do(t, path, `{"formerId":1}`, 409)
	st = b.read(t)
	p = st.Provinces[x-1]
	if st.Country.Gold != before-20000 || p.Ruin != nil || p.OwnerID != 2 || *p.Population != 12 || *p.Soldiers != 0 || len(*p.Buildings) > 0 {
		t.Fatal("wrong restoration", p)
	}
	books(t, s)
}
func TestAbandonment(t *testing.T) {
	for _, restore := range []bool{false, true} {
		s, a, b := setup(t)
		a.do(t, "countries", aFound, 200)
		rich(t, s, 1)
		idle := func() {
			if _, err := s.Pool.Exec(t.Context(), "UPDATE members SET active_at=$1", s.now().Add(-7*24*time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
		idle()
		a.must(t, "GET", "state?passive=true", "", "", 200)
		advanceDay(t, s, 0)
		if a.read(t).Country.IdleDays != 1 {
			t.Fatal("passive read counted")
		}
		advanceDay(t, s, 1)
		if a.read(t).Country.IdleDays != 0 {
			t.Fatal("active return ignored")
		}
		idle()
		if _, err := s.Pool.Exec(t.Context(), "UPDATE provinces SET population=1 WHERE country_id=1"); err != nil {
			t.Fatal(err)
		}
		for i := 2; i < 12; i++ {
			advanceDay(t, s, i)
		}
		p := b.read(t).Provinces[0]
		if p.Ruin == nil || p.Ruin.Cause != "abandoned" {
			t.Fatal(p.Ruin)
		}
		b.do(t, "countries", aFound, 409)
		body := strings.Replace(bFound, `"provinceId":2`, `"provinceId":1,"ruinId":1`, 1)
		if restore {
			b.do(t, "countries", body, 200)
			if b.read(t).Country.Gold != 40000 {
				t.Fatal("wrong founding balance")
			}
		} else {
			for i := 12; i < 27; i++ {
				advanceDay(t, s, i)
			}
			b.do(t, "countries", body, 409)
			if !b.read(t).Provinces[0].CanFound {
				t.Fatal("expiry")
			}
		}
		books(t, s)
	}
}
func TestLanguage(t *testing.T) {
	s, a, _ := setup(t)
	a.do(t, "countries", strings.Replace(aFound, "Север", "п.и.з.д.а", 1), 422)
	a.do(t, "countries", aFound, 200)
	a.do(t, "alliances", `{"name":"Север","tag":"xУй"}`, 422)
	a.do(t, "country/messages", `{"body":"сУкА","poll":true}`, 422)
	a.do(t, "country/messages", `{"body":"Застрахуй корабли","poll":false}`, 200)
	var n int
	if err := s.Pool.QueryRow(t.Context(), "SELECT count(*) FROM messages").Scan(&n); err != nil || n != 1 {
		t.Fatal(err, n)
	}
	books(t, s)
}
