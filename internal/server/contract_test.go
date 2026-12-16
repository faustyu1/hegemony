package server

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

// Emit only an isolated game's test data for the OpenAPI validator.
func TestContractSamples(t *testing.T) {
	path := os.Getenv("HEGEMONY_CONTRACT")
	if path == "" {
		t.Skip("run make contract")
	}
	s, a, b, x, _ := pair(t)
	a.do(t, "country/invites", `{"uses":3}`, 200)
	a.do(t, "country/messages", `{"body":"Вопрос","poll":true}`, 200)
	a.do(t, "country/focus", `{"branch":"economy","level":1}`, 200)
	a.do(t, fmt.Sprintf("provinces/%d/build", x), `{"building":"barracks"}`, 200)
	a.do(t, fmt.Sprintf("provinces/%d/recruit", x), `{"unit":"soldier","amount":3}`, 200)
	a.do(t, "pacts", `{"kind":"nap","ticks":8,"countryId":2}`, 200)
	a.do(t, "alliances", `{"name":"Лига","tag":"ЛГ"}`, 200)
	a.do(t, "alliance/invitations", `{"countryId":2}`, 200)
	b.do(t, "alliance/invitations/1/decision", `{"accept":true}`, 200)
	a.do(t, "market/orders", `{"side":"buy","quantity":20,"resource":"food"}`, 200)
	a.do(t, "market/contracts", `{"countryId":2,"give":{"resource":"gold","amount":1000},"receive":{"resource":"food","amount":1000}}`, 200)
	a.do(t, "market/contracts", fmt.Sprintf(`{"countryId":2,"provinceId":%d,"units":{"soldiers":1,"tanks":0,"cruisers":0},"ticks":1,"gold":400}`, x), 200)
	samples := make(map[string][]json.RawMessage)
	save := func(p player, endpoint string) {
		samples["/"+endpoint] = append(samples["/"+endpoint], p.must(t, "GET", endpoint, "", "", 200))
	}
	for _, name := range []string{"state", "health", "country/council", "diplomacy", "ranking", "market/orders", "market/contracts", "map"} {
		save(a, name)
	}
	b.do(t, "market/contracts/2/decision", `{"action":"accept"}`, 200)
	save(b, "state")
	save(player{h: s.Operator()}, "audit")
	seedHunger(t, s)
	for i := 4; i < 14; i++ {
		advanceDay(t, s, i)
	}
	save(b, "state")
	save(b, "map")
	buf, err := json.Marshal(samples)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, buf, 0600); err != nil {
		t.Fatal(err)
	}
	books(t, s)
}
