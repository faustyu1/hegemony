package server

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"
)

func TestOperatorIdentity(t *testing.T) {
	// Use a disposable key pair to test validation without depending on Telegram.
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1800000000, 0)
	cfg := AdminConfig{Mode: "telegram", TelegramID: 42, BotID: 100}
	user := `{"id":42}`
	data := url.Values{"user": {user}, "auth_date": {"1800000000"}}
	msg := "100:WebAppData\nauth_date=1800000000\nuser=" + user
	data.Set("signature", base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, []byte(msg))))
	if !cfg.verify(data.Encode(), pub, now) || cfg.verify(data.Encode(), pub, now.Add(16*time.Minute)) {
		t.Fatal("signature time window")
	}
	cfg.TelegramID = 43
	if cfg.verify(data.Encode(), pub, now) {
		t.Fatal("admin allowlist")
	}
	cfg.TelegramID = 42
	cfg.BotID = 101
	if cfg.verify(data.Encode(), pub, now) {
		t.Fatal("bot identity")
	}
	if (AdminConfig{}).actor("") != "" || cfg.actor("") != "" {
		t.Fatal("admin must fail closed")
	}
}

func TestAdminWorldAndDeletion(t *testing.T) {
	app, p, _ := setup(t)
	p.must(t, "POST", "countries", aFound, "found000", 200)
	p.must(t, "GET", "audit", "", "", 404)
	admin := player{h: app.Operator()}
	admin.must(t, "GET", "audit", "", "", 403)
	app.Admin = AdminConfig{Mode: "local", BackupDir: t.TempDir()}
	action := func(key, body string, status int) []byte {
		return admin.must(t, "POST", "admin/actions", body, key, status)
	}
	action("pause000", `{"action":"pause","expectedTick":0}`, 200)
	if !p.read(t).Paused {
		t.Fatal("did not pause")
	}
	p.must(t, "POST", "dev/ticks", `{"expectedTick":0}`, "tick0000", 404)
	p.must(t, "POST", "provinces/1/build", `{"building":"bank"}`, "bank0000", 409)
	action("adjust00", `{"action":"adjust","expectedTick":0,"countryId":1,"reason":"Проверка","gold":-70000}`, 409)
	const payload = `{"action":"adjust","expectedTick":0,"countryId":1,"reason":"Проверка","gold":250,"food":-300,"industry":200}`
	for range 2 {
		action("adjust00", payload, 200)
	}
	c := p.read(t).Country
	if c.Gold != 60250 || c.Food != 11700 || c.Industry != 4200 {
		t.Fatal(c)
	}
	action("resume00", `{"action":"resume","expectedTick":0}`, 200)
	for i := range 4 {
		action(fmt.Sprintf("advance%d", i), fmt.Sprintf(`{"action":"advance","expectedTick":%d}`, i), 200)
	}
	p.must(t, "POST", "market/orders", `{"side":"buy","quantity":10,"resource":"food"}`, "reserve1", 200)
	action("delete00", `{"action":"delete","expectedTick":4,"countryId":1,"reason":"Тест","confirm":"Ошибка"}`, 409)
	const del = `{"action":"delete","expectedTick":4,"countryId":1,"reason":"Тест","confirm":"Север"}`
	app.Dump = func(context.Context, string, string) error { return errors.New("test backup error") }
	action("delete00", del, 503)
	if p.read(t).Country == nil {
		t.Fatal("deletion without backup")
	}
	app.Dump = func(_ context.Context, path, snapshot string) error {
		if snapshot == "" {
			t.Fatal("missing snapshot")
		}
		return os.WriteFile(path, []byte("mock archive"), 0600)
	}
	var receipt adminResult
	if err := json.Unmarshal(action("delete00", del, 200), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Backup == "" || p.read(t).Country != nil || !p.read(t).Provinces[0].CanFound {
		t.Fatal(receipt)
	}
	admin.must(t, "GET", "admin/backups/"+receipt.Backup, "", "", 200)
	result, err := app.audit(t.Context())
	if err != nil || result["discrepancy"] != int64(0) || result["reserved"] != int64(0) {
		t.Fatal(err, result)
	}
	p.must(t, "POST", "countries", aFound, "found001", 200)
	action("delete00", del, 200)
	if p.read(t).Country == nil {
		t.Fatal("replay deleted replacement")
	}
}

func TestCircularTrade(t *testing.T) {
	app, a, b := setup(t)
	a.must(t, "POST", "countries", aFound, "found000", 200)
	b.must(t, "POST", "countries", bFound, "found000", 200)
	third := player{h: app.Handler()}
	third.c = third.call("GET", "state", "", "").Result().Cookies()[0]
	third.must(t, "POST", "countries", `{"name":"Третья","flag":"cross","color":"#994444","provinceId":3}`, "found000", 200)
	for i := range 4 {
		advanceDay(t, app, i)
	}
	players := []player{a, b, third}
	for i, seller := range players {
		seller.must(t, "POST", "market/orders", `{"quantity":1,"side":"sell","resource":"industry"}`, "order001", 200)
		players[(i+1)%3].must(t, "POST", "market/orders", `{"quantity":1,"side":"buy","resource":"industry"}`, "order002", 200)
	}
	result, err := app.audit(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	signals := result["signals"].([]map[string]any)
	if len(signals) != 1 || signals[0]["kind"] != "cycle" || signals[0]["gold"] != int64(900) {
		t.Fatal(signals)
	}
}
