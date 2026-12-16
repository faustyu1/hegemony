package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/redis/go-redis/v9"
	"github.com/robfig/cron/v3"
	"golang.org/x/sync/singleflight"
	"hegemony/internal/render"
	"hegemony/internal/world"
)

type Hub struct {
	mu        sync.Mutex
	listeners map[chan int64]struct{}
	revision  int64
	images    singleflight.Group
}

func newHub() *Hub { return &Hub{listeners: map[chan int64]struct{}{}} }
func (h *Hub) broadcast(revision int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.revision == revision {
		return false
	}
	h.revision = revision
	for ch := range h.listeners {
		select {
		case ch <- revision:
		default:
		}
	}
	return true
}
func (s *Server) live(w http.ResponseWriter, r *http.Request) {
	if s.Hub == nil {
		http.Error(w, "offline", 503)
		return
	}
	socket, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer socket.CloseNow()
	ctx := socket.CloseRead(r.Context())
	h := s.Hub
	updates := make(chan int64, 1)
	h.mu.Lock()
	h.listeners[updates] = struct{}{}
	updates <- h.revision
	h.mu.Unlock()
	defer func() { h.mu.Lock(); delete(h.listeners, updates); h.mu.Unlock() }()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ping.C:
			timeout, cancel := context.WithTimeout(ctx, 5*time.Second)
			err = socket.Ping(timeout)
			cancel()
		case rev := <-updates:
			timeout, cancel := context.WithTimeout(ctx, 5*time.Second)
			err = socket.Write(timeout, websocket.MessageText, []byte(fmt.Sprintf(`{"revision":%d}`, rev)))
			cancel()
		}
		if err != nil {
			return
		}
	}
}

func (s *Server) StartServices(ctx context.Context) {
	s.Hub = newHub()
	sched := cron.New(cron.WithLocation(moscow), cron.WithChain(cron.SkipIfStillRunning(cron.DefaultLogger)))
	_, err := sched.AddFunc("50 11,14,17,20,23 * * *", func() {
		if err := s.remind(ctx); err != nil {
			log.Printf("reminder: %v", err)
		}
	})
	if err != nil {
		panic(err)
	}
	sched.Start()
	go func() { <-ctx.Done(); sched.Stop() }()
	go s.RunClock(ctx)
	go func() {
		timer := time.NewTicker(time.Second)
		defer timer.Stop()
		for ctx.Err() == nil {
			var rev int64
			if err := s.Pool.QueryRow(ctx, "SELECT revision FROM world").Scan(&rev); err == nil && s.Hub.broadcast(rev) && s.Cache != nil {
				go func() {
					if _, err := s.publicMap(ctx, true); err != nil {
						log.Print("public map unavailable")
					}
				}()
			}
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
		}
	}()
}
func (s *Server) remind(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `WITH once AS (INSERT INTO reminders SELECT next_tick_at FROM world WHERE NOT paused AND next_tick_at>$1 AND next_tick_at<=$1::timestamptz+interval '10 minutes' ON CONFLICT DO NOTHING RETURNING slot),
 notice AS (INSERT INTO notices(country_id,tick,body) SELECT NULL,tick,'До расчёта 10 минут. Проверьте налоги, запасы и очереди.' FROM world,once RETURNING id)
 INSERT INTO dispatches(notice,chat) SELECT notice.id,l.telegram_id FROM notice,player_links l JOIN members m ON l.actor=m.tg_id`, s.now())
	return err
}
func (s *Server) publicMap(ctx context.Context, image bool) ([]byte, error) {
	var rev int64
	var paused bool
	var next time.Time
	if err := s.Pool.QueryRow(ctx, "SELECT revision,paused,next_tick_at FROM world").Scan(&rev, &paused, &next); err != nil {
		return nil, err
	}
	version := fmt.Sprintf("v3-%d-%s", rev, status(s.now(), next, paused).Phase)
	key := "map:state:json"
	if image {
		key = "map:image:latest"
	}
	if s.Cache != nil {
		values, err := s.Cache.MGet(ctx, key+":version", key).Result()
		if err == nil && values[0] == version && values[1] != nil {
			return []byte(values[1].(string)), nil
		}
	}
	makeMap := func() (any, error) {
		snap, err := s.snapshot(ctx, 0, false)
		if err != nil {
			return nil, err
		}
		stateJSON, err := json.Marshal(snap)
		if err != nil {
			return nil, err
		}
		v := fmt.Sprintf("v3-%d-%s", snap.Revision, snap.Clock.Phase)
		if s.Cache != nil {
			s.Cache.MSet(ctx, "map:state:json", stateJSON, "map:state:json:version", v)
		}
		if !image {
			return stateJSON, nil
		}
		colors := map[int64]string{}
		marks := map[int]render.Mark{}
		for _, p := range snap.Provinces {
			if p.OwnerID != 0 {
				colors[p.OwnerID] = p.OwnerColor
			}
		}
		for _, p := range snap.Provinces {
			var flag string
			if p.Ruin != nil {
				flag = p.Ruin.Color
			}
			marks[p.ID] = render.Mark{RuinColor: flag, Color: p.OwnerColor, Colony: colors[p.Colony], Capital: p.Capital, Port: p.Port, Radiation: p.Radiation > 0}
		}
		data, err := render.PNG(world.Map{Provinces: s.Map.Provinces, Borders: snap.Borders}, marks)
		if err != nil {
			return nil, err
		}
		if s.Cache != nil {
			s.Cache.MSet(ctx, "map:image:latest", data, "map:image:latest:version", v)
		}
		return data, nil
	}
	var v any
	var err error
	if s.Hub != nil {
		v, err, _ = s.Hub.images.Do(key+version, makeMap)
	} else {
		v, err = makeMap()
	}
	if err != nil {
		return nil, err
	}
	return v.([]byte), nil
}
func (s *Server) mapHandler(w http.ResponseWriter, r *http.Request) {
	image := r.URL.Path == "/api/v1/map.png"
	data, err := s.publicMap(r.Context(), image)
	if err != nil {
		http.Error(w, "map unavailable", 503)
		return
	}
	kind := "application/json"
	if image {
		kind = "image/png"
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(data)
}

var increment = redis.NewScript(`local n=redis.call('incr',KEYS[1]); if n==1 then redis.call('expire',KEYS[1],10) end; return n`)

func (s *Server) rateLimit(ctx context.Context, id int64) bool {
	if s.Cache == nil {
		return false
	}
	n, err := increment.Run(ctx, s.Cache, []string{"rate:commands:" + strconv.FormatInt(id, 10)}).Int64()
	return err == nil && n > 30
}
