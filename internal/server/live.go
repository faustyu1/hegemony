package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"github.com/robfig/cron/v3"
	"golang.org/x/sync/singleflight"
	"hegemony/internal/render"
	"hegemony/internal/world"
)

type roomChannel struct {
	listeners map[chan int64]struct{}
	revision  int64
}

type Hub struct {
	mu        sync.Mutex
	listeners map[chan int64]struct{}
	rooms     map[int64]*roomChannel
	revision  int64
	images    singleflight.Group
}

func newHub() *Hub {
	return &Hub{
		listeners: map[chan int64]struct{}{},
		rooms:     map[int64]*roomChannel{},
	}
}

func (h *Hub) connections() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	total := len(h.listeners)
	for _, rc := range h.rooms {
		total += len(rc.listeners)
	}
	return total
}

func (h *Hub) broadcastRoom(roomID, revision int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	rc := h.rooms[roomID]
	if rc == nil {
		rc = &roomChannel{listeners: map[chan int64]struct{}{}, revision: revision}
		h.rooms[roomID] = rc
		return true
	}
	if rc.revision == revision {
		return false
	}
	rc.revision = revision
	for ch := range rc.listeners {
		select {
		case ch <- revision:
		default:
		}
	}
	return true
}

func (s *Server) liveRoom(w http.ResponseWriter, r *http.Request) {
	if s.Hub == nil {
		http.Error(w, "offline", 503)
		return
	}
	rm, err := s.loadRoom(r.Context(), r.PathValue("code"))
	if err != nil {
		http.Error(w, "not found", 404)
		return
	}
	var currentRev int64
	_ = s.Pool.QueryRow(r.Context(), "SELECT revision FROM public.rooms WHERE id=$1", rm.ID).Scan(&currentRev)
	socket, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer socket.CloseNow()
	ctx := socket.CloseRead(r.Context())
	h := s.Hub
	updates := make(chan int64, 1)
	h.mu.Lock()
	rc := h.rooms[rm.ID]
	if rc == nil {
		rc = &roomChannel{listeners: map[chan int64]struct{}{}, revision: currentRev}
		h.rooms[rm.ID] = rc
	} else if currentRev > rc.revision {
		rc.revision = currentRev
	}
	rc.listeners[updates] = struct{}{}
	updates <- rc.revision
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		if rc := h.rooms[rm.ID]; rc != nil {
			delete(rc.listeners, updates)
			if len(rc.listeners) == 0 {
				delete(h.rooms, rm.ID)
			}
		}
		h.mu.Unlock()
	}()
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
	_, err := sched.AddFunc("*/2 * * * *", func() {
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
	now := s.now()
	rows, err := s.Pool.Query(ctx, `SELECT id, schema_name FROM public.rooms WHERE status='running' AND NOT paused AND tick_interval_minutes >= 30 AND schema_name IS NOT NULL AND next_tick_at > $1 AND next_tick_at <= $1::timestamptz + interval '10 minutes'`, now)
	if err == nil {
		type rmItem struct {
			id     int64
			schema string
		}
		var list []rmItem
		for rows.Next() {
			var it rmItem
			if scanErr := rows.Scan(&it.id, &it.schema); scanErr == nil {
				list = append(list, it)
			}
		}
		rows.Close()
		for _, it := range list {
			rctx := withRoom(ctx, &roomInfo{ID: it.id, SchemaName: it.schema})
			_ = pgx.BeginFunc(rctx, s.Pool, func(tx pgx.Tx) error {
				if err := s.setRoomPath(rctx, tx); err != nil {
					return err
				}
				_, err := tx.Exec(rctx, `WITH once AS (INSERT INTO reminders SELECT next_tick_at FROM world WHERE NOT paused AND next_tick_at>$1 AND next_tick_at<=$1::timestamptz+interval '10 minutes' ON CONFLICT DO NOTHING RETURNING slot),
 notice AS (INSERT INTO notices(country_id,tick,body) SELECT NULL,tick,'До расчёта 10 минут. Проверьте налоги, запасы и очереди.' FROM world,once RETURNING id)
 INSERT INTO dispatches(notice,chat) SELECT notice.id,l.telegram_id FROM notice,public.player_links l JOIN members m ON l.actor=m.tg_id`, now)
				return err
			})
		}
	}
	_, err = s.Pool.Exec(ctx, `WITH once AS (INSERT INTO reminders SELECT next_tick_at FROM world WHERE NOT paused AND next_tick_at>$1 AND next_tick_at<=$1::timestamptz+interval '10 minutes' ON CONFLICT DO NOTHING RETURNING slot),
 notice AS (INSERT INTO notices(country_id,tick,body) SELECT NULL,tick,'До расчёта 10 минут. Проверьте налоги, запасы и очереди.' FROM world,once RETURNING id)
 INSERT INTO dispatches(notice,chat) SELECT notice.id,l.telegram_id FROM notice,player_links l JOIN members m ON l.actor=m.tg_id`, now)
	return err
}
func (s *Server) publicMap(ctx context.Context, image bool) ([]byte, error) {
	var rev int64
	var paused bool
	var next time.Time
	rm := roomFrom(ctx)
	nightPause := true
	if rm != nil {
		nightPause = rm.NightPause
	}
	err := s.queryRoom(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT revision,paused,next_tick_at FROM world").Scan(&rev, &paused, &next)
	})
	if err != nil {
		return nil, err
	}
	version := fmt.Sprintf("v3-%d-%s", rev, statusWithNight(s.now(), next, paused, nightPause).Phase)
	key := s.roomCacheKey(ctx, "map:state:json")
	if image {
		key = s.roomCacheKey(ctx, "map:image:latest")
	}
	if s.Cache != nil {
		values, err := s.Cache.MGet(ctx, key+":version", key).Result()
		if err == nil && values[0] == version && values[1] != nil {
			return []byte(values[1].(string)), nil
		}
	}
	rmMap := s.roomMap(ctx)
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
			s.Cache.MSet(ctx, s.roomCacheKey(ctx, "map:state:json"), stateJSON, s.roomCacheKey(ctx, "map:state:json:version"), v)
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
		data, err := render.PNG(world.Map{Provinces: rmMap.Provinces, Borders: snap.Borders}, marks)
		if err != nil {
			return nil, err
		}
		if s.Cache != nil {
			s.Cache.MSet(ctx, s.roomCacheKey(ctx, "map:image:latest"), data, s.roomCacheKey(ctx, "map:image:latest:version"), v)
		}
		return data, nil
	}
	var v any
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
	image := strings.HasSuffix(r.URL.Path, "/map.png")
	ctx := r.Context()
	if code := r.PathValue("code"); code != "" {
		rm, err := s.loadRoom(ctx, code)
		if err != nil {
			http.Error(w, "not found", 404)
			return
		}
		if rm.Status == "lobby" {
			if image {
				data, err := render.PNG(rm.Map, map[int]render.Mark{})
				if err != nil {
					http.Error(w, "map unavailable", 503)
					return
				}
				w.Header().Set("Content-Type", "image/png")
				w.Header().Set("Cache-Control", "no-cache")
				w.Write(data)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(rm.Map)
			return
		}
		ctx = withRoom(ctx, rm)
	}
	data, err := s.publicMap(ctx, image)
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
