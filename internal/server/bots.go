package server

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"

	"github.com/jackc/pgx/v5"

	"hegemony/internal/domain"
	"hegemony/internal/world"
)

var botRoster = []struct {
	name, color, flag string
}{
	{"Варелия", "#3d7ea6", "cross"},
	{"Корсария", "#c95b49", "diagonal"},
	{"Златоград", "#d69a36", "diamond"},
	{"Северная Лига", "#5e6f9e", "stripe"},
	{"Моравия", "#8f4e70", "cross"},
	{"Аркадия", "#4e8c6f", "diamond"},
	{"Островия", "#2f8a89", "stripe"},
	{"Таврия", "#b86b35", "diagonal"},
	{"Берегград", "#6b5b95", "cross"},
	{"Солярия", "#c78d20", "diamond"},
	{"Альбия", "#4a6fa5", "diagonal"},
	{"Вельск", "#9e4756", "stripe"},
}

var botTechPlan = []struct {
	branch string
	level  int
	cost   int64
}{
	{"state", 1, 40000},
	{"economy", 1, 40000},
	{"military", 1, 40000},
	{"economy", 2, 55000},
	{"state", 2, 55000},
	{"military", 2, 55000},
	{"economy", 3, 70000},
	{"state", 3, 70000},
	{"military", 3, 70000},
	{"economy", 4, 90000},
}

// spawnBots creates count scripted AI nations in the current room schema (search_path must already be set).
func spawnBots(ctx context.Context, tx pgx.Tx, m world.Map, count int) error {
	if count <= 0 || len(m.Provinces) < 4 {
		return nil
	}
	if count > len(botRoster) {
		count = len(botRoster)
	}
	if count > len(m.Provinces)/3 {
		count = len(m.Provinces) / 3
	}
	deg := make([]int, len(m.Provinces)+1)
	for _, b := range m.Borders {
		deg[b.A]++
		deg[b.B]++
	}
	// Prefer well-connected non-grand-hub provinces spread apart via farthest-point sampling.
	cands := make([]world.Province, 0, len(m.Provinces))
	for _, p := range m.Provinces {
		if deg[p.ID] >= 3 && p.Modifier != "grand_hub" {
			cands = append(cands, p)
		}
	}
	if len(cands) < count {
		cands = append(cands[:0], m.Provinces...)
	}
	if len(cands) == 0 {
		return nil
	}
	chosen := []world.Province{cands[0]}
	for len(chosen) < count {
		bestIdx := -1
		bestDist := -1.0
		for i, p := range cands {
			used := false
			minD := math.MaxFloat64
			for _, c := range chosen {
				if c.ID == p.ID {
					used = true
					break
				}
				d := math.Hypot(p.Center.X-c.Center.X, p.Center.Y-c.Center.Y)
				if d < minD {
					minD = d
				}
			}
			if !used && minD > bestDist {
				bestDist = minD
				bestIdx = i
			}
		}
		if bestIdx < 0 {
			break
		}
		chosen = append(chosen, cands[bestIdx])
	}
	if _, err := tx.Exec(ctx, "SET CONSTRAINTS ALL DEFERRED"); err != nil {
		return err
	}
	for i, capProv := range chosen {
		spec := botRoster[i]
		var cid int64
		if err := tx.QueryRow(ctx, `INSERT INTO countries(name,color,flag,capital_id,is_bot) VALUES($1,$2,$3,$4,true) RETURNING id`,
			spec.name, spec.color, spec.flag, capProv.ID).Scan(&cid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE provinces SET country_id=$1,population=12,soldiers=2 WHERE id=$2`, cid, capProv.ID); err != nil {
			return err
		}
	}
	return nil
}

// runBots executes lightweight, rule-abiding scripted decisions for each active bot country.
func (g turn) runBots() error {
	rows, err := g.tx.Query(g.ctx, `SELECT id, gold, food, industry, economy, military, state_level FROM countries WHERE is_bot AND archived_at IS NULL AND NOT underground ORDER BY id FOR UPDATE`)
	if err != nil {
		return err
	}
	type botRow struct {
		id, gold, food, industry int64
		econ, mil, state         int
	}
	bots, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (botRow, error) {
		var b botRow
		err := row.Scan(&b.id, &b.gold, &b.food, &b.industry, &b.econ, &b.mil, &b.state)
		return b, err
	})
	if err != nil || len(bots) == 0 {
		return err
	}
	var isWinter bool
	_ = g.row("SELECT event='winter' FROM world").Scan(&isWinter)
	for _, b := range bots {
		// 1. Start next research if none is active.
		var hasFocus bool
		_ = g.row("SELECT EXISTS(SELECT 1 FROM focuses WHERE country_id=$1)", b.id).Scan(&hasFocus)
		if !hasFocus {
			for _, step := range botTechPlan {
				cur := b.state
				if step.branch == "economy" {
					cur = b.econ
				} else if step.branch == "military" {
					cur = b.mil
				}
				if cur == step.level-1 {
					if b.gold >= step.cost+10000 {
						if err := g.exec("UPDATE countries SET gold=gold-$2 WHERE id=$1", b.id, step.cost); err != nil {
							return err
						}
						if err := g.exec("INSERT INTO focuses(country_id,branch,level,due) VALUES($1,$2,$3,$4)", b.id, step.branch, step.level, g.out.Tick+2); err != nil {
							return err
						}
						b.gold -= step.cost
					}
					break
				}
			}
		}

		// Load bot provinces.
		prows, err := g.tx.Query(g.ctx, `SELECT id, population, soldiers, tanks, cruisers, buildings FROM provinces WHERE country_id=$1 AND radiation=0 ORDER BY id`, b.id)
		if err != nil {
			return err
		}
		lands, err := pgx.CollectRows(prows, func(row pgx.CollectableRow) (domain.Land, error) {
			var p domain.Land
			err := row.Scan(&p.ID, &p.Population, &p.Soldiers, &p.Tanks, &p.Cruisers, &p.Buildings)
			if err == nil {
				base := g.s.land(g.ctx, p.ID)
				p.Terrain = base.Terrain
				p.Modifier = base.Modifier
			}
			return p, err
		})
		if err != nil {
			return err
		}
		var totalPop, totalSoldiers int64
		barracksCount := 0
		for _, p := range lands {
			totalPop += p.Population
			totalSoldiers += p.Soldiers
			if slices.Contains(p.Buildings, "barracks") {
				barracksCount++
			}
		}
		eff := domain.Effects{Economy: b.econ, Military: b.mil, State: b.state, Ruler: true}
		slots := 4
		if b.econ >= 4 {
			slots = 5
		}

		// 2. Construct up to 2 buildings.
		built := 0
		for i := range lands {
			if built >= 2 || b.gold < 20000 {
				break
			}
			p := &lands[i]
			if len(p.Buildings) >= slots {
				continue
			}
			foodNeed := (totalPop*30 + totalSoldiers*300)
			if foodNeed < 1000 {
				foodNeed = 1000
			}
			pick := ""
			if b.food < foodNeed*6 {
				pick = "farm"
			} else if barracksCount == 0 && b.gold >= 35000 {
				pick = "barracks"
			} else if p.Modifier == "chernozem" && !slices.Contains(p.Buildings, "farm") {
				pick = "farm"
			} else if p.Modifier == "ore_ridge" && !slices.Contains(p.Buildings, "factory") {
				pick = "factory"
			} else if countIn(p.Buildings, "bank") < 2 {
				pick = "bank"
			} else if p.Population >= 22+int64(countIn(p.Buildings, "house"))*15 {
				pick = "house"
			} else if countIn(p.Buildings, "factory") < 1 {
				pick = "factory"
			} else {
				pick = "farm"
			}
			offers := p.Offers(b.gold, eff)
			var chosen *domain.Offer
			for j := range offers {
				if offers[j].Building == pick && offers[j].Blocked == "" {
					chosen = &offers[j]
					break
				}
			}
			if chosen == nil {
				continue
			}
			if err := g.exec("UPDATE countries SET gold=gold-$2 WHERE id=$1", b.id, chosen.Cost); err != nil {
				return err
			}
			if err := g.exec("UPDATE provinces SET buildings=array_append(buildings,$2) WHERE id=$1", p.ID, chosen.Building); err != nil {
				return err
			}
			b.gold -= chosen.Cost
			p.Buildings = append(p.Buildings, chosen.Building)
			if chosen.Building == "barracks" {
				barracksCount++
			}
			built++
		}

		// 3. Recruit infantry up to 5 per barracks province.
		for _, p := range lands {
			if b.gold < 12000 || !slices.Contains(p.Buildings, "barracks") || p.Soldiers >= 5 {
				continue
			}
			var queued int64
			_ = g.row("SELECT coalesce(quantity,0) FROM recruits WHERE province=$1 AND unit='soldier'", p.ID).Scan(&queued)
			if p.Soldiers+queued >= 5 {
				continue
			}
			want := min(int64(2), 5-(p.Soldiers+queued))
			cost := want * 4000
			if b.gold < cost {
				continue
			}
			if err := g.exec("UPDATE countries SET gold=gold-$2 WHERE id=$1", b.id, cost); err != nil {
				return err
			}
			if err := g.exec(`INSERT INTO recruits(province,country_id,unit,quantity) VALUES($1,$2,'soldier',$3) ON CONFLICT(province,unit) DO UPDATE SET quantity=recruits.quantity+$3`, p.ID, b.id, want); err != nil {
				return err
			}
			b.gold -= cost
		}

		// 4. Colonize a neighboring free province if State I+ is unlocked and within land limit.
		limit := 7 + []int{0, 2, 4, 7, 9}[b.state]
		if b.state >= 1 && b.gold >= 18000 && b.food >= 3000 && len(lands) < limit {
			var activeCols int
			_ = g.row("SELECT count(*)::int FROM colonies WHERE country_id=$1", b.id).Scan(&activeCols)
			if activeCols < 2 {
				var origin, target int
				q := `SELECT n.src, n.dst FROM neighbors n
					JOIN provinces a ON a.id=n.src
					JOIN provinces b ON b.id=n.dst
					WHERE a.country_id=$1 AND a.soldiers>=2 AND a.radiation=0
					AND b.country_id IS NULL AND b.radiation=0
					AND NOT EXISTS(SELECT 1 FROM ruins WHERE province=b.id)
					AND NOT EXISTS(SELECT 1 FROM colonies WHERE target=b.id)
					AND (NOT n.river OR n.bridge OR $2)
					ORDER BY b.is_hub DESC, b.id LIMIT 1`
				if g.row(q, b.id, isWinter).Scan(&origin, &target) == nil && target > 0 {
					if err := g.exec("UPDATE countries SET gold=gold-15000, food=food-1500 WHERE id=$1", b.id); err != nil {
						return err
					}
					if err := g.exec("INSERT INTO colonies(country_id,origin,target,due) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING", b.id, origin, target, g.out.Tick+1); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func countIn(list []string, target string) int {
	n := 0
	for _, s := range list {
		if s == target {
			n++
		}
	}
	return n
}

// maybeAdvanceOnReady triggers an early tick when all active human countries voted ready.
func (s *Server) maybeAdvanceOnReady(ctx context.Context, tick int64) {
	var allReady bool
	err := s.queryRoom(ctx, func(tx pgx.Tx) error {
		var paused, finished bool
		var curTick int64
		if err := tx.QueryRow(ctx, "SELECT tick, paused, final_ranking IS NOT NULL FROM world").Scan(&curTick, &paused, &finished); err != nil {
			return err
		}
		if paused || finished || curTick != tick {
			return nil
		}
		var total, ready int
		if err := tx.QueryRow(ctx, `SELECT count(*)::int, count(*) FILTER (WHERE ready_tick=$1)::int FROM countries WHERE archived_at IS NULL AND NOT underground AND NOT is_bot`, tick+1).Scan(&total, &ready); err != nil {
			return err
		}
		allReady = total > 0 && ready == total
		return nil
	})
	if err != nil || !allReady {
		return
	}
	payload, _ := json.Marshal(map[string]any{"action": "advance", "expectedTick": tick, "reason": "all_ready"})
	_, _ = s.administer(ctx, "host:ready", fmt.Sprintf("ready-%d", tick+1), payload)
}

// recordTimelapse saves a compact ownership snapshot for the current tick.
func recordTimelapseTx(ctx context.Context, tx pgx.Tx, tick int64) error {
	rows, err := tx.Query(ctx, "SELECT coalesce(country_id,0)::bigint FROM provinces ORDER BY id")
	if err != nil {
		return err
	}
	owners, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	crows, err := tx.Query(ctx, "SELECT id, name, color FROM countries ORDER BY id")
	if err != nil {
		return err
	}
	type cinfo struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	countries := map[string]cinfo{}
	for crows.Next() {
		var id int64
		var ci cinfo
		if err := crows.Scan(&id, &ci.Name, &ci.Color); err != nil {
			crows.Close()
			return err
		}
		countries[fmt.Sprint(id)] = ci
	}
	if err := crows.Err(); err != nil {
		return err
	}
	ob, _ := json.Marshal(owners)
	cb, _ := json.Marshal(countries)
	_, err = tx.Exec(ctx, `INSERT INTO timelapse(tick,owners,countries) VALUES($1,$2::jsonb,$3::jsonb) ON CONFLICT(tick) DO UPDATE SET owners=excluded.owners, countries=excluded.countries`, tick, ob, cb)
	return err
}

func readTimelapse(ctx context.Context, tx pgx.Tx) (map[string]any, error) {
	rows, err := tx.Query(ctx, "SELECT tick, owners, countries FROM timelapse ORDER BY tick")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type frame struct {
		Tick   int64   `json:"tick"`
		Owners []int64 `json:"owners"`
	}
	frames := []frame{}
	countries := map[string]any{}
	for rows.Next() {
		var f frame
		var ob, cb []byte
		if err := rows.Scan(&f.Tick, &ob, &cb); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(ob, &f.Owners)
		var cmap map[string]any
		if json.Unmarshal(cb, &cmap) == nil {
			for k, v := range cmap {
				countries[k] = v
			}
		}
		frames = append(frames, f)
	}
	return map[string]any{"frames": frames, "countries": countries}, rows.Err()
}

type nomination struct {
	Title       string `json:"title"`
	CountryName string `json:"countryName"`
	Color       string `json:"color"`
	Value       string `json:"value"`
}

func computeNominations(ctx context.Context, tx pgx.Tx) []nomination {
	out := []nomination{}
	add := func(title, q string, fmtVal func(int64) string) {
		var name, color string
		var val int64
		if tx.QueryRow(ctx, q).Scan(&name, &color, &val) == nil && name != "" && val > 0 {
			out = append(out, nomination{Title: title, CountryName: name, Color: color, Value: fmtVal(val)})
		}
	}
	add("Завоеватель",
		`SELECT c.name, c.color, count(*)::bigint AS v FROM events e JOIN countries c ON c.id=e.target WHERE e.kind='capture' GROUP BY c.id ORDER BY v DESC, c.id LIMIT 1`,
		func(v int64) string { return fmt.Sprintf("%d захв.", v) },
	)
	add("Главный торговец",
		`SELECT c.name, c.color, sum(e.gold)::bigint AS v FROM events e JOIN countries c ON c.id IN (e.source, e.target) WHERE e.kind IN ('trade','world_trade','barter','lease') GROUP BY c.id ORDER BY v DESC, c.id LIMIT 1`,
		func(v int64) string { return fmt.Sprintf("%.0f зол.", float64(v)/100) },
	)
	add("Великий строитель",
		`SELECT name, color, buildings::bigint AS v FROM scores ORDER BY v DESC, id LIMIT 1`,
		func(v int64) string { return fmt.Sprintf("%d зд.", v) },
	)
	add("Миротворец",
		`SELECT c.name, c.color, c.happiness::bigint AS v FROM countries c JOIN scores s ON s.id=c.id WHERE c.archived_at IS NULL AND NOT c.underground AND s.lands>=2 AND NOT EXISTS(SELECT 1 FROM pacts p WHERE p.kind='war' AND c.id IN (p.a, p.b)) ORDER BY c.happiness DESC, s.points DESC LIMIT 1`,
		func(v int64) string { return fmt.Sprintf("%.0f%% счастья", float64(v)/100) },
	)
	return out
}
