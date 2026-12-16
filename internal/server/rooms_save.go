package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"hegemony/internal/world"
	"hegemony/migrations"
)

var serverStartedAt = time.Now()

type serverStats struct {
	MemoryAllocMB   float64 `json:"memoryAllocMb"`
	MemorySysMB     float64 `json:"memorySysMb"`
	Goroutines      int     `json:"goroutines"`
	UptimeSeconds   int64   `json:"uptimeSeconds"`
	WSClients       int     `json:"wsClients"`
	DBSizeMB        float64 `json:"dbSizeMb"`
	RoomsLobby      int     `json:"roomsLobby"`
	RoomsRunning    int     `json:"roomsRunning"`
	RoomsFinished   int     `json:"roomsFinished"`
	ActiveCountries int     `json:"activeCountries"`
	TotalPlayers    int     `json:"totalPlayers"`
}

func (s *Server) collectServerStats(ctx context.Context, rooms []roomSummary, totalPlayers int) serverStats {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	st := serverStats{
		MemoryAllocMB: float64(int(float64(mem.Alloc)/1024/1024*10)) / 10,
		MemorySysMB:   float64(int(float64(mem.Sys)/1024/1024*10)) / 10,
		Goroutines:    runtime.NumGoroutine(),
		UptimeSeconds: int64(time.Since(serverStartedAt).Seconds()),
		TotalPlayers:  totalPlayers,
	}
	if s.Hub != nil {
		st.WSClients = s.Hub.connections()
	}
	var dbBytes int64
	if err := s.Pool.QueryRow(ctx, "SELECT pg_database_size(current_database())").Scan(&dbBytes); err == nil {
		st.DBSizeMB = float64(int(float64(dbBytes)/1024/1024*10)) / 10
	}
	for _, r := range rooms {
		switch r.Status {
		case "lobby":
			st.RoomsLobby++
		case "running":
			st.RoomsRunning++
		default:
			st.RoomsFinished++
		}
	}
	// Count active countries across all running room schemas.
	rows, err := s.Pool.Query(ctx, "SELECT schema_name FROM public.rooms WHERE status='running' AND schema_name IS NOT NULL")
	if err == nil {
		var schemas []string
		for rows.Next() {
			var name string
			if rows.Scan(&name) == nil && name != "" {
				schemas = append(schemas, name)
			}
		}
		rows.Close()
		for _, sch := range schemas {
			var n int
			if err := s.Pool.QueryRow(ctx, fmt.Sprintf("SELECT count(*)::int FROM %s.countries WHERE archived_at IS NULL", pgx.Identifier{sch}.Sanitize())).Scan(&n); err == nil {
				st.ActiveCountries += n
			}
		}
	}
	return st
}

// --- Showcase procedural maps for the login hero ---

type showcaseItem struct {
	ID     string       `json:"id"`
	Label  string       `json:"label"`
	Config world.Config `json:"config"`
	Stats  world.Stats  `json:"stats"`
	Map    world.Map    `json:"map"`
}

var (
	showcaseOnce  sync.Once
	showcaseCache []showcaseItem
)

func (s *Server) handleShowcaseMaps(_ http.ResponseWriter, _ *http.Request) (any, error) {
	showcaseOnce.Do(func() {
		presets := []struct {
			id, label string
			cfg       world.Config
		}{
			{"archipelago", "Архипелаг", world.Config{Seed: 2026, Provinces: 110, WaterMode: "archipelago", Islandness: 58, Rivers: 40, Hills: 38}},
			{"continent", "Великий материк", world.Config{Seed: 7741, Provinces: 130, WaterMode: "continent", Islandness: 20, Rivers: 55, Hills: 42}},
			{"islands", "Острова и проливы", world.Config{Seed: 9103, Provinces: 100, WaterMode: "islands", Islandness: 84, Rivers: 25, Hills: 32}},
			{"landlocked", "Сплошная суша", world.Config{Seed: 4099, Provinces: 96, WaterMode: "landlocked", Islandness: 10, Rivers: 65, Hills: 45}},
		}
		showcaseCache = make([]showcaseItem, 0, len(presets))
		for _, p := range presets {
			m, st := world.GenerateWithConfig(p.cfg)
			showcaseCache = append(showcaseCache, showcaseItem{
				ID:     p.id,
				Label:  p.label,
				Config: p.cfg.Normalized(),
				Stats:  st,
				Map:    m,
			})
		}
	})
	return map[string]any{"items": showcaseCache}, nil
}

// --- Portable room save / load format (.hegemony.json) ---

const saveFormatV1 = "hegemony-save/v1"

type roomSaveFile struct {
	Format     string         `json:"format"`
	ExportedAt time.Time      `json:"exportedAt"`
	Signature  string         `json:"signature,omitempty"`
	Room       roomSaveMeta   `json:"room"`
	World      *worldSaveData `json:"world,omitempty"`
}

func (s *Server) saveSigningKey() []byte {
	if custom := os.Getenv("SAVE_SIGNING_SECRET"); custom != "" {
		sum := sha256.Sum256([]byte("hegemony-save-v1:" + custom))
		return sum[:]
	}
	sum := sha256.Sum256([]byte("hegemony-save-v1:" + os.Getenv("POSTGRES_PASSWORD") + ":" + s.BotToken))
	return sum[:]
}

func (s *Server) computeSaveSignature(save roomSaveFile) ([]byte, error) {
	save.Signature = ""
	payload, err := json.Marshal(save)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, s.saveSigningKey())
	_, _ = mac.Write(payload)
	return mac.Sum(nil), nil
}

func (s *Server) verifySaveSignature(save roomSaveFile) bool {
	if save.Signature == "" {
		return false
	}
	got, err := hex.DecodeString(strings.TrimSpace(save.Signature))
	if err != nil {
		return false
	}
	want, err := s.computeSaveSignature(save)
	if err != nil {
		return false
	}
	return hmac.Equal(got, want)
}

type roomSaveMeta struct {
	Name                string       `json:"name"`
	Visibility          string       `json:"visibility"`
	Status              string       `json:"status"`
	MaxPlayers          int          `json:"maxPlayers"`
	AllowLateJoin       bool         `json:"allowLateJoin"`
	SeasonDays          int          `json:"seasonDays"`
	TickIntervalMinutes int          `json:"tickIntervalMinutes"`
	NightPause          bool         `json:"nightPause"`
	MapConfig           world.Config `json:"mapConfig"`
	MapStats            world.Stats  `json:"mapStats"`
	Map                 world.Map    `json:"map"`
}

type worldSaveData struct {
	Tick          int64           `json:"tick"`
	Event         string          `json:"event"`
	EventUntil    int64           `json:"eventUntil"`
	SeasonEndTick int64           `json:"seasonEndTick"`
	FinalRanking  json.RawMessage `json:"finalRanking,omitempty"`
	Countries     []savedCountry  `json:"countries"`
	Provinces     []savedProvince `json:"provinces"`
	Bridges       [][2]int        `json:"bridges,omitempty"`
	Alliances     []savedAlliance `json:"alliances,omitempty"`
	Pacts         []savedPact     `json:"pacts,omitempty"`
	Ruins         []savedRuin     `json:"ruins,omitempty"`
	Notices       []savedNotice   `json:"notices,omitempty"`
}

type savedCountry struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	Color          string  `json:"color"`
	Emblem         string  `json:"emblem"`
	Flag           string  `json:"flag"`
	CapitalID      *int    `json:"capitalId,omitempty"`
	Gold           int64   `json:"gold"`
	Food           int64   `json:"food"`
	Industry       int64   `json:"industry"`
	Happiness      int     `json:"happiness"`
	TaxRate        int     `json:"taxRate"`
	BordersOpen    bool    `json:"bordersOpen"`
	Quarantine     int     `json:"quarantine"`
	Recruiting     bool    `json:"recruiting"`
	Economy        int     `json:"economy"`
	Military       int     `json:"military"`
	StateLevel     int     `json:"stateLevel"`
	Relocations    int     `json:"relocations"`
	SickUntil      int64   `json:"sickUntil"`
	Underground    bool    `json:"underground"`
	Resistance     int     `json:"resistance"`
	HungerDays     int     `json:"hungerDays"`
	IdleDays       int     `json:"idleDays"`
	Archived       bool    `json:"archived,omitempty"`
	CollapseReason *string `json:"collapseReason,omitempty"`
}

type savedProvince struct {
	ID         int      `json:"id"`
	CountryID  *int64   `json:"countryId,omitempty"`
	Population int      `json:"population"`
	Soldiers   int      `json:"soldiers"`
	Tanks      int      `json:"tanks"`
	Cruisers   int      `json:"cruisers"`
	Growth     int      `json:"growth"`
	Radiation  int64    `json:"radiation"`
	Buildings  []string `json:"buildings"`
}

type savedAlliance struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	Tag     string  `json:"tag"`
	Leader  int64   `json:"leader"`
	Members []int64 `json:"members"`
}

type savedPact struct {
	A        int64  `json:"a"`
	B        int64  `json:"b"`
	Kind     string `json:"kind"`
	Active   bool   `json:"active"`
	Working  bool   `json:"working"`
	Expires  *int64 `json:"expires,omitempty"`
	Duration int    `json:"duration"`
}

type savedRuin struct {
	Province int   `json:"province"`
	FormerID int64 `json:"formerId"`
	Since    int64 `json:"since"`
	Expires  int64 `json:"expires"`
}

type savedNotice struct {
	CountryID *int64 `json:"countryId,omitempty"`
	Tick      int64  `json:"tick"`
	Body      string `json:"body"`
}

func (s *Server) handleRoomExport(w http.ResponseWriter, r *http.Request) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(401)
		_ = json.NewEncoder(w).Encode(problem{"unauthorized", "Требуется авторизация.", 401})
		return
	}
	code := strings.ToLower(strings.TrimSpace(r.PathValue("code")))
	ctx := r.Context()
	rm, err := s.loadRoom(ctx, code)
	if err != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(404)
		_ = json.NewEncoder(w).Encode(problem{"not_found", "Комната не найдена.", 404})
		return
	}
	if rm.HostActor != actor && !s.isGlobalAdmin(ctx, actor) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(403)
		_ = json.NewEncoder(w).Encode(problem{"forbidden", "Экспорт доступен только хосту или администратору.", 403})
		return
	}

	var save roomSaveFile
	save.Format = saveFormatV1
	save.ExportedAt = time.Now().UTC()

	var cfgBytes, statsBytes, geoBytes []byte
	err = s.Pool.QueryRow(ctx, `
		SELECT name, visibility, status, max_players, allow_late_join, season_days,
			tick_interval_minutes, night_pause, map_config, map_stats, map_data
		FROM public.rooms WHERE id=$1`, rm.ID).Scan(
		&save.Room.Name, &save.Room.Visibility, &save.Room.Status, &save.Room.MaxPlayers,
		&save.Room.AllowLateJoin, &save.Room.SeasonDays, &save.Room.TickIntervalMinutes,
		&save.Room.NightPause, &cfgBytes, &statsBytes, &geoBytes,
	)
	if err != nil {
		log.Printf("export room %s metadata: %v", code, err)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(500)
		_ = json.NewEncoder(w).Encode(problem{"export_failed", "Не удалось выгрузить метаданные комнаты.", 500})
		return
	}
	_ = json.Unmarshal(cfgBytes, &save.Room.MapConfig)
	_ = json.Unmarshal(statsBytes, &save.Room.MapStats)
	_ = json.Unmarshal(geoBytes, &save.Room.Map)

	var tickForFile int64
	if rm.SchemaName != "" && (rm.Status == "running" || rm.Status == "finished") {
		wd := &worldSaveData{}
		rctx := withRoom(ctx, rm)
		err = s.queryRoom(rctx, func(tx pgx.Tx) error {
			var finalRaw []byte
			if err := tx.QueryRow(rctx, "SELECT tick, event, event_until, season_end_tick, final_ranking FROM world").Scan(
				&wd.Tick, &wd.Event, &wd.EventUntil, &wd.SeasonEndTick, &finalRaw,
			); err != nil {
				return err
			}
			if len(finalRaw) > 0 {
				wd.FinalRanking = json.RawMessage(finalRaw)
			}
			tickForFile = wd.Tick

			// Countries
			cRows, err := tx.Query(rctx, `
				SELECT id, name, color, emblem, flag, capital_id, gold, food, industry,
					happiness, tax_rate, borders_open, quarantine, recruiting,
					economy, military, state_level, relocations, sick_until,
					underground, resistance, hunger_days, idle_days, archived_at IS NOT NULL, collapse_reason
				FROM countries ORDER BY id`)
			if err != nil {
				return err
			}
			defer cRows.Close()
			for cRows.Next() {
				var c savedCountry
				if err := cRows.Scan(
					&c.ID, &c.Name, &c.Color, &c.Emblem, &c.Flag, &c.CapitalID,
					&c.Gold, &c.Food, &c.Industry, &c.Happiness, &c.TaxRate,
					&c.BordersOpen, &c.Quarantine, &c.Recruiting, &c.Economy,
					&c.Military, &c.StateLevel, &c.Relocations, &c.SickUntil,
					&c.Underground, &c.Resistance, &c.HungerDays, &c.IdleDays,
					&c.Archived, &c.CollapseReason,
				); err != nil {
					return err
				}
				wd.Countries = append(wd.Countries, c)
			}
			cRows.Close()

			// Provinces
			pRows, err := tx.Query(rctx, `
				SELECT id, country_id, population, soldiers, tanks, cruisers, growth, radiation, buildings
				FROM provinces ORDER BY id`)
			if err != nil {
				return err
			}
			defer pRows.Close()
			for pRows.Next() {
				var p savedProvince
				if err := pRows.Scan(
					&p.ID, &p.CountryID, &p.Population, &p.Soldiers, &p.Tanks,
					&p.Cruisers, &p.Growth, &p.Radiation, &p.Buildings,
				); err != nil {
					return err
				}
				wd.Provinces = append(wd.Provinces, p)
			}
			pRows.Close()

			// Bridges
			bRows, err := tx.Query(rctx, "SELECT a, b FROM frontiers WHERE bridge ORDER BY a, b")
			if err != nil {
				return err
			}
			for bRows.Next() {
				var a, b int
				if err := bRows.Scan(&a, &b); err != nil {
					bRows.Close()
					return err
				}
				wd.Bridges = append(wd.Bridges, [2]int{a, b})
			}
			bRows.Close()

			// Alliances
			aRows, err := tx.Query(rctx, `
				SELECT a.id, a.name, a.tag, a.leader,
					coalesce(array_agg(m.country_id ORDER BY m.joined) FILTER (WHERE m.country_id IS NOT NULL), '{}')
				FROM alliances a LEFT JOIN allies m ON m.alliance_id = a.id
				GROUP BY a.id ORDER BY a.id`)
			if err != nil {
				return err
			}
			for aRows.Next() {
				var al savedAlliance
				if err := aRows.Scan(&al.ID, &al.Name, &al.Tag, &al.Leader, &al.Members); err != nil {
					aRows.Close()
					return err
				}
				wd.Alliances = append(wd.Alliances, al)
			}
			aRows.Close()

			// Pacts
			pkRows, err := tx.Query(rctx, "SELECT a, b, kind, active, working, expires, duration FROM pacts ORDER BY id")
			if err != nil {
				return err
			}
			for pkRows.Next() {
				var pk savedPact
				if err := pkRows.Scan(&pk.A, &pk.B, &pk.Kind, &pk.Active, &pk.Working, &pk.Expires, &pk.Duration); err != nil {
					pkRows.Close()
					return err
				}
				wd.Pacts = append(wd.Pacts, pk)
			}
			pkRows.Close()

			// Ruins
			rRows, err := tx.Query(rctx, "SELECT province, former_id, since, expires FROM ruins ORDER BY province")
			if err != nil {
				return err
			}
			for rRows.Next() {
				var rn savedRuin
				if err := rRows.Scan(&rn.Province, &rn.FormerID, &rn.Since, &rn.Expires); err != nil {
					rRows.Close()
					return err
				}
				wd.Ruins = append(wd.Ruins, rn)
			}
			rRows.Close()

			// Recent notices
			nRows, err := tx.Query(rctx, "SELECT country_id, tick, body FROM notices ORDER BY id DESC LIMIT 100")
			if err != nil {
				return err
			}
			for nRows.Next() {
				var n savedNotice
				if err := nRows.Scan(&n.CountryID, &n.Tick, &n.Body); err != nil {
					nRows.Close()
					return err
				}
				wd.Notices = append(wd.Notices, n)
			}
			nRows.Close()
			return nil
		})
		if err != nil {
			log.Printf("export room %s world: %v", code, err)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(500)
			_ = json.NewEncoder(w).Encode(problem{"export_failed", "Не удалось выгрузить состояние мира.", 500})
			return
		}
		save.World = wd
	}

	sig, err := s.computeSaveSignature(save)
	if err != nil {
		log.Printf("export room %s sign: %v", code, err)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(500)
		_ = json.NewEncoder(w).Encode(problem{"export_failed", "Не удалось подписать файл сохранения.", 500})
		return
	}
	save.Signature = hex.EncodeToString(sig)

	filename := fmt.Sprintf("hegemony-%s-day-%d.hegemony.json", code, tickForFile)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(save)
}

func (s *Server) handleRoomImport(w http.ResponseWriter, r *http.Request) (any, error) {
	actor, err := s.profile(w, r, true)
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4<<20+1))
	if err != nil || len(raw) > 4<<20 {
		return nil, problem{"too_large", "Файл сохранения слишком большой (максимум 4 МБ).", 400}
	}
	var save roomSaveFile
	if err := json.Unmarshal(raw, &save); err != nil {
		return nil, problem{"invalid_save", "Не удалось прочитать файл сохранения JSON.", 400}
	}
	if save.Format != saveFormatV1 {
		return nil, problem{"invalid_save", "Неподдерживаемый формат файла сохранения.", 400}
	}
	if !s.verifySaveSignature(save) {
		return nil, problem{"invalid_signature", "Подпись файла сохранения недействительна — файл был изменён или повреждён.", 400}
	}
	if len(save.Room.Map.Provinces) < 24 || len(save.Room.Map.Provinces) > 560 {
		return nil, problem{"invalid_save", "В сохранении повреждены данные карты.", 400}
	}
	name := strings.TrimSpace(save.Room.Name)
	if name == "" {
		name = "Загруженная партия"
	}
	if len([]rune(name)) > 64 {
		name = string([]rune(name)[:64])
	}
	vis := save.Room.Visibility
	if vis != "public" && vis != "private" {
		vis = "private"
	}
	maxPlayers := max(2, min(64, save.Room.MaxPlayers))
	if maxPlayers == 0 {
		maxPlayers = 16
	}
	seasonDays := save.Room.SeasonDays
	if seasonDays < 5 || seasonDays > 365 {
		seasonDays = 60
	}
	tickMins := save.Room.TickIntervalMinutes
	if tickMins < 1 || tickMins > 1440 {
		tickMins = 180
	}
	cfg := save.Room.MapConfig.Normalized()
	cfgJSON, _ := json.Marshal(cfg)
	statsJSON, _ := json.Marshal(save.Room.MapStats)
	mapJSON, _ := json.Marshal(save.Room.Map)

	ctx := r.Context()
	isAdmin := s.isGlobalAdmin(ctx, actor)

	var createdCode string
	var createdStatus string
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if !isAdmin {
			var active int
			if err := tx.QueryRow(ctx, `
				SELECT count(*)::int FROM public.room_members rm
				JOIN public.rooms r ON r.id = rm.room_id
				WHERE rm.actor=$1 AND r.status IN ('lobby','running')`, actor).Scan(&active); err != nil {
				return err
			}
			if active >= maxActiveRoomsPerPlayer {
				return conflict("У вас уже 5 активных комнат. Выйдите из одной или завершите её.")
			}
		}

		createdCode = generateRoomCode()
		createdStatus = "lobby"
		if save.World != nil {
			createdStatus = "running"
		}
		var roomID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.rooms(
				code, name, visibility, status, host_actor, max_players, allow_late_join,
				season_days, tick_interval_minutes, night_pause, map_config, map_stats, map_data
			) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING id`,
			createdCode, name, vis, createdStatus, actor, maxPlayers, save.Room.AllowLateJoin,
			seasonDays, tickMins, save.Room.NightPause, cfgJSON, statsJSON, mapJSON,
		).Scan(&roomID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO public.room_members(room_id, actor, role) VALUES($1,$2,'host')", roomID, actor); err != nil {
			return err
		}
		if save.World == nil {
			return nil
		}

		schemaName := fmt.Sprintf("room_%d", roomID)
		nextTick := nextSlotWithInterval(s.now(), tickMins, save.Room.NightPause)
		if err := migrations.CreateRoomSchema(ctx, tx, schemaName, save.Room.Map, seasonDays, tickMins, save.Room.NightPause, nextTick); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SET LOCAL search_path TO "+pgx.Identifier{schemaName}.Sanitize()+", public"); err != nil {
			return err
		}

		wd := save.World
		if _, err := tx.Exec(ctx, "SET CONSTRAINTS ALL DEFERRED"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE world SET tick=$1, paused=true, event=$2, event_until=$3, season_end_tick=$4, final_ranking=$5`,
			wd.Tick, wd.Event, wd.EventUntil, wd.SeasonEndTick, wd.FinalRanking,
		); err != nil {
			return err
		}

		idMap := map[int64]int64{}
		for _, c := range wd.Countries {
			var newID int64
			var archivedAt any
			if c.Archived {
				archivedAt = time.Now().UTC()
			}
			if err := tx.QueryRow(ctx, `
				INSERT INTO countries(
					name, color, emblem, flag, capital_id, gold, food, industry,
					happiness, tax_rate, borders_open, quarantine, recruiting,
					economy, military, state_level, relocations, sick_until,
					underground, resistance, hunger_days, idle_days, archived_at, collapse_reason
				) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24)
				RETURNING id`,
				c.Name, c.Color, c.Emblem, c.Flag, c.CapitalID, c.Gold, c.Food, c.Industry,
				c.Happiness, c.TaxRate, c.BordersOpen, c.Quarantine, c.Recruiting,
				c.Economy, c.Military, c.StateLevel, c.Relocations, c.SickUntil,
				c.Underground, c.Resistance, c.HungerDays, c.IdleDays, archivedAt, c.CollapseReason,
			).Scan(&newID); err != nil {
				return err
			}
			idMap[c.ID] = newID
		}

		for _, p := range wd.Provinces {
			var mappedOwner *int64
			if p.CountryID != nil {
				if nid, ok := idMap[*p.CountryID]; ok {
					mappedOwner = &nid
				}
			}
			blds := p.Buildings
			if blds == nil {
				blds = []string{}
			}
			if _, err := tx.Exec(ctx, `
				UPDATE provinces SET country_id=$2, population=$3, soldiers=$4, tanks=$5, cruisers=$6, growth=$7, radiation=$8, buildings=$9
				WHERE id=$1`,
				p.ID, mappedOwner, p.Population, p.Soldiers, p.Tanks, p.Cruisers, p.Growth, p.Radiation, blds,
			); err != nil {
				return err
			}
		}

		for _, br := range wd.Bridges {
			_, _ = tx.Exec(ctx, "UPDATE frontiers SET bridge=true WHERE a=$1 AND b=$2 AND river", br[0], br[1])
		}

		for _, al := range wd.Alliances {
			leaderID, ok := idMap[al.Leader]
			if !ok {
				continue
			}
			var alID int64
			if err := tx.QueryRow(ctx, "INSERT INTO alliances(name, tag, leader) VALUES($1,$2,$3) RETURNING id", al.Name, al.Tag, leaderID).Scan(&alID); err != nil {
				continue
			}
			for _, m := range al.Members {
				if mid, ok := idMap[m]; ok {
					_, _ = tx.Exec(ctx, "INSERT INTO allies(country_id, alliance_id) VALUES($1,$2) ON CONFLICT DO NOTHING", mid, alID)
				}
			}
		}

		for _, pk := range wd.Pacts {
			aID, okA := idMap[pk.A]
			bID, okB := idMap[pk.B]
			if !okA || !okB {
				continue
			}
			_, _ = tx.Exec(ctx, `
				INSERT INTO pacts(a, b, kind, active, working, expires, duration)
				VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`,
				aID, bID, pk.Kind, pk.Active, pk.Working, pk.Expires, pk.Duration,
			)
		}

		for _, rn := range wd.Ruins {
			fid := idMap[rn.FormerID]
			if fid == 0 {
				continue
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO ruins(province, former_id, since, expires)
				VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`,
				rn.Province, fid, rn.Since, rn.Expires,
			); err != nil {
				return err
			}
		}

		for i := len(wd.Notices) - 1; i >= 0; i-- {
			n := wd.Notices[i]
			var cid *int64
			if n.CountryID != nil {
				if nid, ok := idMap[*n.CountryID]; ok {
					cid = &nid
				}
			}
			_, _ = tx.Exec(ctx, "INSERT INTO notices(country_id, tick, body) VALUES($1,$2,$3)", cid, n.Tick, n.Body)
		}

		if _, err := tx.Exec(ctx, "SET LOCAL search_path TO public"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE public.rooms SET schema_name=$2, tick=$3, paused=true, next_tick_at=$4, started_at=now(), revision=revision+1
			WHERE id=$1`, roomID, schemaName, wd.Tick, nextTick); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "code": createdCode, "status": createdStatus, "name": name}, nil
}
