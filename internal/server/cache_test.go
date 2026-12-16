package server

import (
	"bytes"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestValkey(t *testing.T) {
	addr := os.Getenv("HEGEMONY_TEST_VALKEY")
	if addr == "" {
		t.Skip("run make cache-test")
	}
	s, a, _ := setup(t)
	ctx := t.Context()
	s.Cache = redis.NewClient(&redis.Options{Addr: addr, MaxRetries: -1})
	defer s.Cache.Close()
	if n, err := s.Cache.DBSize(ctx).Result(); err != nil || n != 0 {
		t.Fatal("need empty disposable Valkey", err, n)
	}
	before := a.must(t, "GET", "map", "", "", 200)
	a.do(t, "countries", aFound, 200)
	after := a.must(t, "GET", "map", "", "", 200)
	raw, err := s.Cache.Get(ctx, "map:state:json").Bytes()
	if err != nil || bytes.Equal(before, after) || !bytes.Equal(after, raw) || bytes.Contains(raw, []byte("soldiers")) {
		t.Fatal("public map cache", err)
	}
	for range 29 {
		a.do(t, "country/recruiting", `{"open":true}`, 200)
	}
	a.do(t, "country/recruiting", `{"open":false}`, 429)
	now := s.now().Add(31 * time.Minute)
	s.clock = func() time.Time { return now }
	if err := s.Cache.Set(ctx, "tick:lock", "worker", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.due(ctx); err != nil || a.read(t).Tick != 0 {
		t.Fatal("competing worker", err)
	}
	if err := s.Cache.Del(ctx, "tick:lock").Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.due(ctx); err != nil || a.read(t).Tick != 1 {
		t.Fatal("advance", err)
	}
	if n, err := s.Cache.Exists(ctx, "tick:lock").Result(); err != nil || n != 0 {
		t.Fatal("lock not released", err)
	}
	s.Cache.Close()
	now = now.Add(3 * time.Hour)
	if _, err := s.due(ctx); err != nil || a.read(t).Tick != 2 {
		t.Fatal("PostgreSQL fallback", err)
	}
	books(t, s)
}
