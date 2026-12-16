package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log"
	"time"
)

// Moscow uses UTC+3 throughout the season, including in the minimal container.
var moscow = time.FixedZone("MSK", 3*60*60)

type clockState struct {
	Phase      string     `json:"phase"`
	NextTickAt time.Time  `json:"nextTickAt"`
	OpensAt    *time.Time `json:"opensAt,omitempty"`
}

func (s *Server) now() time.Time {
	if s.clock != nil {
		return s.clock().In(moscow)
	}
	return time.Now().In(moscow)
}

// Midnight closes the last day. 09:00 only opens commands.
func nextSlot(t time.Time) time.Time {
	t = t.In(moscow)
	hour := max(12, (t.Hour()/3+1)*3)
	return time.Date(t.Year(), t.Month(), t.Day(), hour, 0, 0, 0, moscow)
}

func status(now, next time.Time, paused bool) clockState {
	now = now.In(moscow)
	c := clockState{Phase: "day", NextTickAt: next.In(moscow)}
	switch {
	case paused:
		c.Phase = "paused"
	case !next.After(now):
		c.Phase = "processing"
	case now.Hour() < 9:
		c.Phase = "night"
		at := time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, moscow)
		c.OpensAt = &at
	}
	return c
}

func (c clockState) blocked() error {
	switch c.Phase {
	case "night":
		return problem{"night", "До 09:00 МСК доступны только карта и отчёты.", 409}
	case "processing":
		return problem{"processing", "Идёт расчёт дня. Обновите карту через несколько секунд.", 409}
	case "paused":
		return problem{"paused", "Игра на паузе. Изменения временно недоступны.", 409}
	}
	return nil
}

func (s *Server) InitClock(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, "UPDATE world SET next_tick_at=$1 WHERE next_tick_at IS NULL", nextSlot(s.now()))
	return err
}

// The DB cursor is authoritative across restarts. Two processes may observe
// the same slot. administer checks it again under the world row lock.
func (s *Server) due(ctx context.Context) (time.Duration, error) {
	var tick int64
	var next time.Time
	var paused bool
	if err := s.Pool.QueryRow(ctx, "SELECT tick,next_tick_at,paused FROM world").Scan(&tick, &next, &paused); err != nil {
		return 0, err
	}
	if paused {
		return time.Second, nil
	}
	if wait := next.Sub(s.now()); wait > 0 {
		return min(wait, 30*time.Second), nil
	}
	if s.Cache != nil {
		value := rand.Text()
		ok, err := s.Cache.SetNX(ctx, "tick:lock", value, 2*time.Minute).Result()
		if err == nil && !ok {
			return time.Second, nil
		}
		if err == nil {
			defer s.Cache.Eval(ctx, `if redis.call("get",KEYS[1])==ARGV[1] then return redis.call("del",KEYS[1]) end`, []string{"tick:lock"}, value)
		}
	}
	raw, err := json.Marshal(adminCommand{Action: "advance", ExpectedTick: tick})
	if err != nil {
		return 0, err
	}
	_, err = s.administer(ctx, "scheduler", slotKey(next), raw)
	return 0, err
}

func slotKey(next time.Time) string { return fmt.Sprintf("slot_%d", next.Unix()) }

func (s *Server) RunClock(ctx context.Context) {
	for ctx.Err() == nil {
		wait, err := s.due(ctx)
		if err != nil {
			log.Printf("game clock: %v", err)
			wait = 10 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
