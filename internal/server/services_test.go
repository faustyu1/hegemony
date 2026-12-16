package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/mymmrac/telego"
)

type fakeBot struct {
	messages []*telego.SendMessageParams
	photos   []*telego.SendPhotoParams
}

func (b *fakeBot) SendMessage(_ context.Context, m *telego.SendMessageParams) (*telego.Message, error) {
	b.messages = append(b.messages, m)
	return nil, nil
}
func (b *fakeBot) SendPhoto(_ context.Context, m *telego.SendPhotoParams) (*telego.Message, error) {
	b.photos = append(b.photos, m)
	return nil, nil
}

func TestBotAndNotifications(t *testing.T) {
	s, a, _ := setup(t)
	ctx := t.Context()
	a.do(t, "countries", aFound, 200)
	bot := &fakeBot{}
	for _, cmd := range []string{"/top", "/map", "/start join_0123456789abcdef0123456789abcdef"} {
		if err := s.botCommand(ctx, bot, "https://example.test/", 55, cmd); err != nil {
			t.Fatal(err)
		}
	}
	if len(bot.messages) != 2 || len(bot.photos) != 1 || !strings.Contains(bot.photos[0].Caption, "Север") || bot.messages[1].ReplyMarkup == nil {
		t.Fatal("bot response")
	}
	public := a.must(t, "GET", "map", "", "", 200)
	if bytes.Contains(public, []byte(`"soldiers"`)) || bytes.Contains(public, []byte(`"gold"`)) {
		t.Fatal("private data in map")
	}
	img := a.must(t, "GET", "map.png", "", "", 200)
	config, err := png.DecodeConfig(bytes.NewReader(img))
	if err != nil || config.Width != 1920 {
		t.Fatal(err, config)
	}
	if _, err = s.Pool.Exec(ctx, "INSERT INTO player_links VALUES(1,55)"); err != nil {
		t.Fatal(err)
	}
	advanceDay(t, s, 0)
	if ok, err := s.deliver(ctx, bot, -200); err != nil || !ok || bot.messages[2].ChatID.ID != 55 {
		t.Fatal("private delivery", err)
	}
	if ok, err := s.deliver(ctx, bot, -200); err != nil || !ok || bot.messages[3].ChatID.ID != -200 || strings.Contains(bot.messages[3].Text, "Золото") {
		t.Fatal("public summary", err)
	}
	if ok, err := s.deliver(ctx, bot, -200); err != nil || ok {
		t.Fatal("double delivery", err)
	}
	s.clock = func() time.Time { return time.Date(2026, 12, 15, 14, 50, 0, 0, moscow) }
	for range 2 {
		if err = s.remind(ctx); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[int64]bool{}
	for range 2 {
		if ok, err := s.deliver(ctx, bot, -200); err != nil || !ok {
			t.Fatal("reminder", err)
		}
		seen[bot.messages[len(bot.messages)-1].ChatID.ID] = true
	}
	if !seen[55] || !seen[-200] {
		t.Fatal("missing reminder", seen)
	}
	if ok, err := s.deliver(ctx, bot, -200); err != nil || ok {
		t.Fatal("repeat reminder", err)
	}
}
func sampleMiniApp(now time.Time, token string) string {
	values := url.Values{"auth_date": {fmt.Sprint(now.Unix())}, "user": {`{"id":123}`}}
	key := hmac.New(sha256.New, []byte("WebAppData"))
	key.Write([]byte(token))
	m := hmac.New(sha256.New, key.Sum(nil))
	fmt.Fprintf(m, "auth_date=%s\nuser=%s", values.Get("auth_date"), values.Get("user"))
	values.Set("hash", hex.EncodeToString(m.Sum(nil)))
	return values.Encode()
}
func TestMiniAppIdentity(t *testing.T) {
	s, _, _ := setup(t)
	now := s.now()
	token := "unit-test"
	raw := sampleMiniApp(now, token)
	if verifiedUser(raw, token, now) != 123 || verifiedUser(raw, token, now.Add(25*time.Hour)) != 0 || verifiedUser(raw, token+"!", now) != 0 {
		t.Fatal("mini app validation")
	}
	s.BotToken = token
	s.TelegramPlayers = true
	var prev int64
	for range 2 {
		actor, err := s.telegramProfile(t.Context(), raw)
		if err != nil || actor <= 2 || prev != 0 && actor != prev {
			t.Fatal(actor, err)
		}
		prev = actor
	}
}
func TestLive(t *testing.T) {
	s, _, _ := setup(t)
	s.Hub = newHub()
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	socket, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/v1/live", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.CloseNow()
	for _, rev := range []int64{0, 55} {
		s.Hub.broadcast(rev)
		_, buf, err := socket.Read(ctx)
		if err != nil || !json.Valid(buf) || string(buf) != fmt.Sprintf(`{"revision":%d}`, rev) {
			t.Fatal(err, string(buf))
		}
	}
}
func TestLoadTick(t *testing.T) {
	if os.Getenv("HEGEMONY_LOAD") != "1" {
		t.Skip("set HEGEMONY_LOAD=1")
	}
	s, _, _ := setup(t)
	ctx := t.Context()
	_, err := s.Pool.Exec(ctx, `BEGIN;
 INSERT INTO countries(name,color,capital_id) SELECT 'Город '||n,'#'||lpad(to_hex(n*11773),6,'0'),n FROM generate_series(1,560) n;
 UPDATE provinces SET country_id=id,soldiers=2,population=12,buildings='{bank,farm,house,factory}';
 INSERT INTO members(tg_id,country_id,role,active_at) SELECT id,id,'owner','2026-12-15 12:00:00+03' FROM countries;COMMIT;`)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	advanceDay(t, s, 0)
	elapsed := time.Since(start)
	var count int
	if err = s.Pool.QueryRow(ctx, "SELECT count(*) FROM tick_reports WHERE tick=1").Scan(&count); err != nil || count != 560 {
		t.Fatal(count, err)
	}
	t.Logf("560 countries, 2240 buildings, one tick excluding dump: %s", elapsed)
	books(t, s)
}

type unavailableBot struct{ fakeBot }

func (*unavailableBot) SendMessage(context.Context, *telego.SendMessageParams) (*telego.Message, error) {
	return nil, fmt.Errorf("offline")
}

func TestDeliveryRetry(t *testing.T) {
	s, a, _ := setup(t)
	a.do(t, "countries", aFound, 200)
	ctx := t.Context()
	if _, err := s.Pool.Exec(ctx, "INSERT INTO player_links VALUES(1,55); INSERT INTO notices(country_id,tick,body) VALUES(1,0,'Один'),(1,0,'Два')"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.deliver(ctx, &unavailableBot{}, 0); ok || err == nil {
		t.Fatal("failed delivery marked as sent")
	}
	b := &fakeBot{}
	if ok, err := s.deliver(ctx, b, 0); !ok || err != nil || b.messages[0].Text != "Два" {
		t.Fatal("blocked queue", err)
	}
	if _, err := s.Pool.Exec(ctx, "UPDATE dispatches SET retry_at=now() WHERE delivered_at IS NULL"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.deliver(ctx, b, 0); !ok || err != nil || b.messages[1].Text != "Один" {
		t.Fatal("retry", err)
	}
	if _, err := s.Pool.Exec(ctx, "INSERT INTO notices(country_id,tick,body) VALUES(1,0,'Три')"); err != nil {
		t.Fatal(err)
	}
	a.do(t, "country/membership", `{"action":"dissolve"}`, 200)
	if ok, err := s.deliver(ctx, b, -123); ok || err != nil {
		t.Fatal("obsolete private alert", err)
	}
}
