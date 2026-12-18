package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"hegemony/internal/domain"
	"hegemony/internal/world"
)

type botStyle string

const (
	styleTrader    botStyle = "trader"
	styleBuilder   botStyle = "builder"
	styleConqueror botStyle = "conqueror"
	styleDiplomat  botStyle = "diplomat"
)

type botArchetype struct {
	code           botStyle
	label          string
	warRatio       float64 // required myPower / targetPower to declare war
	maxWars        int
	peaceAccept    float64 // accept peace if myPower < enemyPower * peaceAccept
	napAccept      float64 // accept NAP if otherPower >= myPower * napAccept
	garrisonPeace  int64
	garrisonWar    int64
	maxBarracks    int
	maxPorts       int
	goldReserve    int64
	hubBonus       int
	wantsAlliance  bool
	aggressiveness int // 0..100 chance modifier for declaring war when eligible
	techPlan       []techStep
}

type techStep struct {
	branch string
	level  int
	cost   int64
}

var archetypes = map[botStyle]botArchetype{
	styleTrader: {
		code:           styleTrader,
		label:          "Торговец",
		warRatio:       1.75,
		maxWars:        1,
		peaceAccept:    1.40,
		napAccept:      0.50,
		garrisonPeace:  5,
		garrisonWar:    11,
		maxBarracks:    2,
		maxPorts:       3,
		goldReserve:    18000,
		hubBonus:       1100,
		aggressiveness: 25,
		techPlan: []techStep{
			{"economy", 1, 40000}, {"state", 1, 40000}, {"economy", 2, 55000},
			{"state", 2, 55000}, {"economy", 3, 70000}, {"military", 1, 40000},
			{"economy", 4, 90000}, {"state", 3, 70000}, {"military", 2, 55000},
		},
	},
	styleBuilder: {
		code:           styleBuilder,
		label:          "Строитель",
		warRatio:       1.60,
		maxWars:        1,
		peaceAccept:    1.30,
		napAccept:      0.60,
		garrisonPeace:  6,
		garrisonWar:    12,
		maxBarracks:    3,
		maxPorts:       2,
		goldReserve:    14000,
		hubBonus:       950,
		aggressiveness: 30,
		techPlan: []techStep{
			{"state", 1, 40000}, {"economy", 1, 40000}, {"state", 2, 55000},
			{"economy", 2, 55000}, {"economy", 3, 70000}, {"economy", 4, 90000},
			{"state", 3, 70000}, {"military", 1, 40000}, {"military", 2, 55000},
			{"state", 4, 90000},
		},
	},
	styleConqueror: {
		code:           styleConqueror,
		label:          "Завоеватель",
		warRatio:       1.25,
		maxWars:        2,
		peaceAccept:    0.95,
		napAccept:      1.25,
		garrisonPeace:  9,
		garrisonWar:    16,
		maxBarracks:    4,
		maxPorts:       3,
		goldReserve:    10000,
		hubBonus:       1300,
		aggressiveness: 65,
		techPlan: []techStep{
			{"state", 1, 40000}, {"military", 1, 40000}, {"economy", 1, 40000},
			{"military", 2, 55000}, {"economy", 2, 55000}, {"economy", 3, 70000},
			{"state", 2, 55000}, {"military", 3, 70000}, {"state", 3, 70000},
			{"military", 4, 90000},
		},
	},
	styleDiplomat: {
		code:           styleDiplomat,
		label:          "Дипломат",
		warRatio:       1.45,
		maxWars:        1,
		peaceAccept:    1.25,
		napAccept:      0.55,
		garrisonPeace:  6,
		garrisonWar:    12,
		maxBarracks:    3,
		maxPorts:       2,
		goldReserve:    15000,
		hubBonus:       1050,
		wantsAlliance:  true,
		aggressiveness: 40,
		techPlan: []techStep{
			{"state", 1, 40000}, {"economy", 1, 40000}, {"military", 1, 40000},
			{"economy", 2, 55000}, {"state", 2, 55000}, {"military", 2, 55000},
			{"economy", 3, 70000}, {"state", 3, 70000}, {"military", 3, 70000},
			{"state", 4, 90000},
		},
	},
}

var botRoster = []struct {
	name, color, flag, tag string
	style                  botStyle
}{
	{"Варелия", "#3d7ea6", "cross", "VAR", styleDiplomat},
	{"Корсария", "#c95b49", "diagonal", "KOR", styleConqueror},
	{"Златоград", "#d69a36", "diamond", "ZLT", styleTrader},
	{"Аркадия", "#4e8c6f", "diamond", "ARK", styleBuilder},
	{"Северная Лига", "#5e6f9e", "stripe", "SLG", styleConqueror},
	{"Моравия", "#8f4e70", "cross", "MRV", styleDiplomat},
	{"Островия", "#2f8a89", "stripe", "OST", styleTrader},
	{"Таврия", "#b86b35", "diagonal", "TAV", styleConqueror},
	{"Берегград", "#6b5b95", "cross", "BRG", styleBuilder},
	{"Солярия", "#c78d20", "diamond", "SOL", styleTrader},
	{"Альбия", "#4a6fa5", "diagonal", "ALB", styleDiplomat},
	{"Вельск", "#9e4756", "stripe", "VSK", styleBuilder},
}

func botArchetypeFor(name string, id int64) (botArchetype, string) {
	for _, r := range botRoster {
		if r.name == name {
			return archetypes[r.style], r.tag
		}
	}
	order := []botStyle{styleDiplomat, styleConqueror, styleTrader, styleBuilder}
	s := order[int(id%int64(len(order)))]
	return archetypes[s], fmt.Sprintf("B%d", id)
}

func botStyleLabel(name string, id int64) string {
	a, _ := botArchetypeFor(name, id)
	return a.label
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

type botState struct {
	id, gold, food, industry int64
	happiness, taxRate       int
	quarantine               int
	capitalID                int
	econ, mil, state         int
	shortage                 bool
	name                     string
	arch                     botArchetype
	tag                      string
	seq                      int64
}

func (b *botState) techLevel(branch string) int {
	switch branch {
	case "economy":
		return b.econ
	case "military":
		return b.mil
	default:
		return b.state
	}
}

func execSafe(ctx context.Context, tx pgx.Tx, fn func() error) bool {
	if _, err := tx.Exec(ctx, "SAVEPOINT bot_step"); err != nil {
		return false
	}
	if err := fn(); err != nil {
		_, _ = tx.Exec(ctx, "ROLLBACK TO SAVEPOINT bot_step")
		_, _ = tx.Exec(ctx, "RELEASE SAVEPOINT bot_step")
		return false
	}
	_, _ = tx.Exec(ctx, "RELEASE SAVEPOINT bot_step")
	return true
}

func (g turn) botTurn(b *botState, action string, objID int, payload any) turn {
	b.seq++
	raw, _ := json.Marshal(payload)
	if payload == nil {
		raw = []byte("{}")
	}
	return turn{
		s:    g.s,
		ctx:  g.ctx,
		tx:   g.tx,
		id:   b.id,
		role: "owner",
		now:  g.now,
		out:  &receipt{Tick: g.out.Tick},
		cmd: command{
			Actor:    -b.id,
			Action:   action,
			Province: objID,
			Body:     raw,
			Revision: g.out.Tick*1000 + b.seq,
		},
	}
}

func (g turn) refreshBot(b *botState) {
	_ = g.row(`SELECT gold, food, industry, happiness, tax_rate, quarantine, coalesce(capital_id,0), economy, military, state_level, coalesce((report->>'shortage')::bool,false) FROM countries WHERE id=$1`, b.id).
		Scan(&b.gold, &b.food, &b.industry, &b.happiness, &b.taxRate, &b.quarantine, &b.capitalID, &b.econ, &b.mil, &b.state, &b.shortage)
}

func (g turn) countryPowerMap() map[int64]float64 {
	powers := map[int64]float64{}
	rows, err := g.tx.Query(g.ctx, `SELECT c.id, c.military, coalesce((c.report->>'shortage')::bool,false),
		coalesce(sum(p.soldiers),0), coalesce(sum(p.tanks),0), coalesce(sum(p.cruisers),0)
		FROM countries c LEFT JOIN provinces p ON p.country_id=c.id AND p.radiation=0
		WHERE c.archived_at IS NULL AND NOT c.underground
		GROUP BY c.id`)
	if err != nil {
		return powers
	}
	defer rows.Close()
	for rows.Next() {
		var id, sol, tnk, cru int64
		var mil int
		var short bool
		if rows.Scan(&id, &mil, &short, &sol, &tnk, &cru) == nil {
			powers[id] = (units{Soldiers: sol, Tanks: tnk, Cruisers: cru}).power(mil, short)
		}
	}
	return powers
}

// runBots executes multi-stage, personality-driven, rule-abiding AI turns for all bot countries.
func (g turn) runBots() error {
	// 0. Underground bots with full resistance try to revolt back onto the map.
	urows, err := g.tx.Query(g.ctx, `SELECT id, name FROM countries WHERE is_bot AND underground AND resistance=8 AND archived_at IS NULL ORDER BY id`)
	if err == nil {
		type ubot struct {
			id   int64
			name string
		}
		ubots, _ := pgx.CollectRows(urows, func(r pgx.CollectableRow) (ubot, error) {
			var u ubot
			return u, r.Scan(&u.id, &u.name)
		})
		for _, u := range ubots {
			var target int
			_ = g.row(`SELECT p.id FROM provinces p JOIN countries c ON c.id=$1
				WHERE p.radiation=0 AND p.country_id IS NOT NULL AND NOT pact(c.id,p.country_id,'nap')
				AND EXISTS(SELECT FROM events WHERE province=p.id AND source=c.id AND kind='capture')
				AND NOT EXISTS(SELECT FROM colonies WHERE target=p.id)
				AND p.soldiers+p.tanks+p.cruisers+coalesce((SELECT sum(units[1]+units[2]+units[3]) FROM groups_abroad WHERE province=p.id),0)<=2
				ORDER BY p.is_hub DESC, p.id LIMIT 1`, u.id).Scan(&target)
			if target > 0 {
				bs := &botState{id: u.id, name: u.name}
				execSafe(g.ctx, g.tx, func() error {
					return g.botTurn(bs, "revolt", 0, map[string]int{"provinceId": target}).military()
				})
			}
		}
	}

	rows, err := g.tx.Query(g.ctx, `SELECT id, name, gold, food, industry, happiness, tax_rate, quarantine, coalesce(capital_id,0), economy, military, state_level, coalesce((report->>'shortage')::bool,false)
		FROM countries WHERE is_bot AND archived_at IS NULL AND NOT underground ORDER BY id FOR UPDATE`)
	if err != nil {
		return err
	}
	bots, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*botState, error) {
		b := &botState{}
		err := row.Scan(&b.id, &b.name, &b.gold, &b.food, &b.industry, &b.happiness, &b.taxRate, &b.quarantine, &b.capitalID, &b.econ, &b.mil, &b.state, &b.shortage)
		if err == nil {
			b.arch, b.tag = botArchetypeFor(b.name, b.id)
		}
		return b, err
	})
	if err != nil || len(bots) == 0 {
		return err
	}

	var event string
	_ = g.row("SELECT event FROM world").Scan(&event)
	isWinter := event == "winter"
	isSummit := event == "summit"
	powers := g.countryPowerMap()

	for _, b := range bots {
		if err := g.exec("SELECT set_config('game.reason','bot',true)"); err != nil {
			return err
		}
		// 1. Tax policy, borders & daily citizen action (strictly 1/day like humans).
		g.botPolicyAndDaily(b)

		// 2. Load bot provinces and resource burn rates.
		lands, err := g.botLands(b.id)
		if err != nil || len(lands) == 0 {
			continue
		}
		foodNeed, indNeed := botBurn(lands, isWinter)

		// 3. Emergency market balancing & surplus selling.
		if b.quarantine == 0 {
			g.botMarket(b, foodNeed, indNeed)
			g.refreshBot(b)
		}

		// 4. Diplomacy: respond to incoming offers & send new proposals.
		g.botDiplomacy(b, powers)
		g.refreshBot(b)

		// 5. Research next milestone in archetype tech tree.
		g.botResearch(b)

		// 6. Construction & bridges (up to 3 buildings/tick).
		lands, err = g.botLands(b.id)
		if err != nil {
			continue
		}
		g.botBuildAndBridges(b, lands, foodNeed, indNeed, isWinter)

		// 7. Colonization (prioritizing Grand Hubs & high-value modifiers).
		lands, _ = g.botLands(b.id)
		g.botColonize(b, lands, isWinter)

		// 8. Recruitment (infantry + tanks + cruisers with upkeep safety checks).
		lands, _ = g.botLands(b.id)
		g.botRecruit(b, lands, isWinter)

		// 9. War decisions, tactical assaults, naval landings, strikes & frontline repositioning.
		powers = g.countryPowerMap()
		g.botMilitary(b, powers, isWinter, isSummit)
	}
	return nil
}

func (g turn) botLands(cid int64) ([]domain.Land, error) {
	rows, err := g.tx.Query(g.ctx, `SELECT id, population, soldiers, tanks, cruisers, buildings FROM provinces WHERE country_id=$1 AND radiation=0 ORDER BY id`, cid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Land, error) {
		var p domain.Land
		err := row.Scan(&p.ID, &p.Population, &p.Soldiers, &p.Tanks, &p.Cruisers, &p.Buildings)
		if err == nil {
			base := g.s.land(g.ctx, p.ID)
			p.Terrain = base.Terrain
			p.Modifier = base.Modifier
		}
		return p, err
	})
}

func botBurn(lands []domain.Land, winter bool) (foodNeed, indNeed int64) {
	for _, p := range lands {
		foodNeed += p.Population*30 + p.Soldiers*300
		indNeed += p.Tanks*800 + p.Cruisers*1200
	}
	if winter {
		indNeed *= 2
	}
	if foodNeed < 600 {
		foodNeed = 600
	}
	return foodNeed, indNeed
}

func (g turn) botPolicyAndDaily(b *botState) {
	targetTax := 1500
	switch {
	case b.happiness < 5200:
		targetTax = 1000
	case b.happiness < 6500:
		targetTax = 1300
	case b.happiness >= 8400 && b.gold < 45000:
		targetTax = 1800
	}
	bordersOpen := b.happiness >= 4200
	if targetTax != b.taxRate {
		_ = g.exec("UPDATE countries SET tax_rate=$2, borders_open=$3 WHERE id=$1", b.id, targetTax, bordersOpen)
		b.taxRate = targetTax
	} else if !bordersOpen {
		_ = g.exec("UPDATE countries SET borders_open=false WHERE id=$1", b.id)
	}

	var activeWars int
	_ = g.row("SELECT count(*)::int FROM pacts WHERE active AND kind='war' AND $1 IN (a,b)", b.id).Scan(&activeWars)
	var hasQueue bool
	_ = g.row("SELECT EXISTS(SELECT 1 FROM recruits WHERE country_id=$1)", b.id).Scan(&hasQueue)

	if b.happiness < 6800 {
		_ = g.exec("UPDATE countries SET happiness=least(10000,happiness+300) WHERE id=$1", b.id)
		b.happiness = min(10000, b.happiness+300)
	} else if activeWars > 0 && hasQueue {
		_ = g.exec(`UPDATE recruits SET progress=progress+100 WHERE ctid=(SELECT ctid FROM recruits WHERE country_id=$1 ORDER BY province,unit LIMIT 1)`, b.id)
	} else {
		_ = change(g.ctx, g.tx, b.id, 2000, 500, 0)
		_ = g.exec("UPDATE countries SET happiness=least(10000,happiness+100) WHERE id=$1", b.id)
		b.gold += 2000
		b.food += 500
		b.happiness = min(10000, b.happiness+100)
	}
}

func (g turn) botMarket(b *botState, foodNeed, indNeed int64) {
	// Emergency food buy.
	if b.food < foodNeed*2 && b.gold >= 3000 {
		deficit := (foodNeed*3 - b.food + 99) / 100
		qty := max(int64(5), min(int64(40), deficit))
		raw, _ := json.Marshal(terms{Side: "buy", Resource: "food", Quantity: qty})
		execSafe(g.ctx, g.tx, func() error {
			return place(g.ctx, g.tx, b.id, raw, &receipt{Tick: g.out.Tick})
		})
		g.refreshBot(b)
		if b.food < foodNeed*12/10 && b.gold >= 2500 {
			iq := max(int64(5), min(int64(25), (foodNeed*2-b.food+99)/100))
			iraw, _ := json.Marshal(terms{Side: "buy", Resource: "food", Quantity: iq})
			execSafe(g.ctx, g.tx, func() error {
				return instantTrade(g.ctx, g.tx, b.id, iraw, &receipt{Tick: g.out.Tick})
			})
			g.refreshBot(b)
		}
	}
	// Emergency industry buy for tanks/cruisers.
	if indNeed > 0 && b.industry < indNeed*15/10 && b.gold >= 6000 {
		qty := max(int64(5), min(int64(25), (indNeed*2-b.industry+99)/100))
		raw, _ := json.Marshal(terms{Side: "buy", Resource: "industry", Quantity: qty})
		execSafe(g.ctx, g.tx, func() error {
			return place(g.ctx, g.tx, b.id, raw, &receipt{Tick: g.out.Tick})
		})
		g.refreshBot(b)
		if b.industry < indNeed && b.gold >= 6000 {
			iq := max(int64(4), min(int64(15), (indNeed-b.industry+99)/100))
			iraw, _ := json.Marshal(terms{Side: "buy", Resource: "industry", Quantity: iq})
			execSafe(g.ctx, g.tx, func() error {
				return instantTrade(g.ctx, g.tx, b.id, iraw, &receipt{Tick: g.out.Tick})
			})
			g.refreshBot(b)
		}
	}
	// Sell surplus to keep the player order book lively.
	var openCount int
	_ = g.row("SELECT count(*)::int FROM market_orders WHERE country_id=$1 AND status='open'", b.id).Scan(&openCount)
	if openCount >= 2 {
		return
	}
	if b.food > foodNeed*14+18000 {
		qty := int64(20)
		if b.arch.code == styleTrader {
			qty = 30
		}
		raw, _ := json.Marshal(terms{Side: "sell", Resource: "food", Quantity: qty})
		execSafe(g.ctx, g.tx, func() error {
			return place(g.ctx, g.tx, b.id, raw, &receipt{Tick: g.out.Tick})
		})
	} else if b.industry > indNeed*12+12000 {
		qty := int64(12)
		if b.arch.code == styleTrader {
			qty = 18
		}
		raw, _ := json.Marshal(terms{Side: "sell", Resource: "industry", Quantity: qty})
		execSafe(g.ctx, g.tx, func() error {
			return place(g.ctx, g.tx, b.id, raw, &receipt{Tick: g.out.Tick})
		})
	}
}

func (g turn) botDiplomacy(b *botState, powers map[int64]float64) {
	myPow := powers[b.id]
	var activeWars int
	_ = g.row("SELECT count(*)::int FROM pacts WHERE active AND kind='war' AND $1 IN (a,b)", b.id).Scan(&activeWars)

	// 1. Evaluate incoming pact proposals.
	rows, err := g.tx.Query(g.ctx, `SELECT id, a, kind FROM pacts WHERE NOT active AND b=$1 ORDER BY id`, b.id)
	if err == nil {
		type offer struct {
			id, from int64
			kind     string
		}
		offers, _ := pgx.CollectRows(rows, func(r pgx.CollectableRow) (offer, error) {
			var o offer
			return o, r.Scan(&o.id, &o.from, &o.kind)
		})
		for _, o := range offers {
			otherPow := powers[o.from]
			accept := false
			switch o.kind {
			case "peace":
				accept = activeWars >= 2 || myPow < otherPow*b.arch.peaceAccept || b.happiness < 4500
			case "trade_route":
				accept = !(b.arch.code == styleConqueror && myPow > otherPow*b.arch.warRatio && g.out.Tick >= 6)
			case "nap":
				accept = otherPow >= myPow*b.arch.napAccept
			}
			act := "reject"
			if accept {
				act = "accept"
			}
			execSafe(g.ctx, g.tx, func() error {
				return g.botTurn(b, "decide", int(o.id), map[string]string{"action": act}).diplomacy()
			})
		}
	}

	// 2. Evaluate incoming alliance invites.
	var inAlliance bool
	_ = g.row("SELECT EXISTS(SELECT 1 FROM allies WHERE country_id=$1)", b.id).Scan(&inAlliance)
	if !inAlliance {
		arows, aerr := g.tx.Query(g.ctx, `SELECT i.id, a.leader FROM ally_invites i JOIN alliances a ON a.id=i.alliance_id WHERE i.target=$1 AND i.expires>$2 ORDER BY i.id`, b.id, g.out.Tick)
		if aerr == nil {
			type inv struct {
				id, leader int64
			}
			invs, _ := pgx.CollectRows(arows, func(r pgx.CollectableRow) (inv, error) {
				var x inv
				return x, r.Scan(&x.id, &x.leader)
			})
			for _, x := range invs {
				leaderPow := powers[x.leader]
				accept := b.arch.wantsAlliance || leaderPow >= myPow*0.75 || b.arch.code == styleTrader || b.arch.code == styleBuilder
				if b.arch.code == styleConqueror && myPow > leaderPow*1.6 {
					accept = false
				}
				execSafe(g.ctx, g.tx, func() error {
					return g.botTurn(b, "reviewAlly", int(x.id), map[string]bool{"accept": accept}).diplomacy()
				})
				if accept {
					inAlliance = true
					break
				}
			}
		}
	}

	// 3. Propose trade routes to peaceful neighbors (after quarantine).
	if b.quarantine == 0 {
		var target int64
		_ = g.row(`SELECT DISTINCT c.id FROM countries c
			WHERE c.id<>$1 AND c.archived_at IS NULL AND NOT c.underground AND c.quarantine=0
			AND NOT pact(c.id,$1,'war')
			AND NOT EXISTS(SELECT 1 FROM pacts p WHERE p.kind='trade_route' AND least(p.a,p.b)=least($1,c.id) AND greatest(p.a,p.b)=greatest($1,c.id))
			AND (
				EXISTS(SELECT 1 FROM neighbors n JOIN provinces a ON a.id=n.src JOIN provinces q ON q.id=n.dst WHERE a.country_id=$1 AND q.country_id=c.id)
				OR (EXISTS(SELECT 1 FROM provinces WHERE country_id=$1 AND 'port'=ANY(buildings)) AND EXISTS(SELECT 1 FROM provinces WHERE country_id=c.id AND 'port'=ANY(buildings)))
			)
			ORDER BY c.id LIMIT 1`, b.id).Scan(&target)
		if target > 0 {
			execSafe(g.ctx, g.tx, func() error {
				return g.botTurn(b, "propose", 0, map[string]any{"countryId": target, "kind": "trade_route"}).diplomacy()
			})
		}
	}

	// 4. Propose NAP to strongest peaceful neighbor (for non-conquerors).
	if b.arch.code != styleConqueror && g.out.Tick >= 4 {
		nrows, nerr := g.tx.Query(g.ctx, `SELECT DISTINCT c.id FROM countries c
			JOIN provinces q ON q.country_id=c.id
			JOIN neighbors n ON n.dst=q.id
			JOIN provinces a ON a.id=n.src AND a.country_id=$1
			WHERE c.id<>$1 AND c.archived_at IS NULL AND NOT c.underground
			AND NOT pact(c.id,$1,'war') AND NOT pact(c.id,$1,'nap') AND NOT allied(c.id,$1)
			AND NOT EXISTS(SELECT 1 FROM pacts p WHERE p.kind='nap' AND least(p.a,p.b)=least($1,c.id) AND greatest(p.a,p.b)=greatest($1,c.id))`, b.id)
		if nerr == nil {
			nids, _ := pgx.CollectRows(nrows, pgx.RowTo[int64])
			var strongest int64
			bestP := 0.0
			for _, nid := range nids {
				if powers[nid] > bestP {
					bestP = powers[nid]
					strongest = nid
				}
			}
			if strongest > 0 && bestP >= myPow*0.9 && draw(fmt.Sprintf("nap/%d/%d", g.out.Tick, b.id), 100) < 35 {
				execSafe(g.ctx, g.tx, func() error {
					return g.botTurn(b, "propose", 0, map[string]any{"countryId": strongest, "kind": "nap", "ticks": 16}).diplomacy()
				})
			}
		}
	}

	// 5. Diplomat creates an alliance when rich and invites a friendly neighbor.
	if b.arch.wantsAlliance && !inAlliance && b.gold >= 135000 && g.out.Tick >= 10 {
		if execSafe(g.ctx, g.tx, func() error {
			return g.botTurn(b, "alliance", 0, map[string]string{"name": "Союз " + b.name, "tag": b.tag}).diplomacy()
		}) {
			b.gold -= 100000
			inAlliance = true
		}
	}
	if inAlliance && b.arch.wantsAlliance {
		var isLeader bool
		_ = g.row("SELECT EXISTS(SELECT 1 FROM alliances WHERE leader=$1)", b.id).Scan(&isLeader)
		if isLeader {
			var friend int64
			_ = g.row(`SELECT c.id FROM countries c WHERE c.id<>$1 AND c.archived_at IS NULL AND NOT c.underground
				AND NOT pact(c.id,$1,'war') AND NOT EXISTS(SELECT 1 FROM allies WHERE country_id=c.id)
				AND (pact(c.id,$1,'nap') OR pact(c.id,$1,'trade_route'))
				ORDER BY c.id LIMIT 1`, b.id).Scan(&friend)
			if friend > 0 {
				execSafe(g.ctx, g.tx, func() error {
					return g.botTurn(b, "ally", 0, map[string]int64{"countryId": friend}).diplomacy()
				})
			}
		}
	}

	// 6. Propose peace if losing a war badly.
	if activeWars > 0 {
		var lands int
		_ = g.row("SELECT count(*)::int FROM provinces WHERE country_id=$1", b.id).Scan(&lands)
		wrows, werr := g.tx.Query(g.ctx, `SELECT CASE WHEN a=$1 THEN b ELSE a END FROM pacts WHERE active AND kind='war' AND $1 IN (a,b)`, b.id)
		if werr == nil {
			enemies, _ := pgx.CollectRows(wrows, pgx.RowTo[int64])
			for _, eid := range enemies {
				if myPow < powers[eid]*0.6 && lands <= 4 {
					execSafe(g.ctx, g.tx, func() error {
						return g.botTurn(b, "propose", 0, map[string]any{"countryId": eid, "kind": "peace"}).diplomacy()
					})
				}
			}
		}
	}
}

func (g turn) botResearch(b *botState) {
	var hasFocus bool
	_ = g.row("SELECT EXISTS(SELECT 1 FROM focuses WHERE country_id=$1)", b.id).Scan(&hasFocus)
	if hasFocus {
		return
	}
	for _, step := range b.arch.techPlan {
		if b.techLevel(step.branch) == step.level-1 {
			if b.gold >= step.cost+b.arch.goldReserve {
				if g.exec("UPDATE countries SET gold=gold-$2 WHERE id=$1", b.id, step.cost) == nil {
					_ = g.exec("INSERT INTO focuses(country_id,branch,level,due) VALUES($1,$2,$3,$4)", b.id, step.branch, step.level, g.out.Tick+2)
					b.gold -= step.cost
				}
			}
			return
		}
	}
}

func (g turn) botBuildAndBridges(b *botState, lands []domain.Land, foodNeed, indNeed int64, isWinter bool) {
	barracksCount, portCount, factoryCount := 0, 0, 0
	for _, p := range lands {
		barracksCount += countIn(p.Buildings, "barracks")
		portCount += countIn(p.Buildings, "port")
		factoryCount += countIn(p.Buildings, "factory")
	}
	eff := domain.Effects{Economy: b.econ, Military: b.mil, State: b.state, Ruler: true}
	slots := 4
	if b.econ >= 4 {
		slots = 5
	}
	desiredBarracks := min(b.arch.maxBarracks, max(1, len(lands)/3))

	// Check which provinces are on the border with rival countries.
	borderSet := map[int]bool{}
	brows, berr := g.tx.Query(g.ctx, `SELECT DISTINCT a.id FROM provinces a JOIN neighbors n ON n.src=a.id JOIN provinces q ON q.id=n.dst WHERE a.country_id=$1 AND q.country_id IS NOT NULL AND q.country_id<>$1`, b.id)
	if berr == nil {
		for brows.Next() {
			var pid int
			if brows.Scan(&pid) == nil {
				borderSet[pid] = true
			}
		}
		brows.Close()
	}

	built := 0
	for built < 3 && b.gold >= 20000 {
		type candidate struct {
			idx   int
			offer domain.Offer
			score int
		}
		var best *candidate
		for i := range lands {
			p := &lands[i]
			if len(p.Buildings) >= slots {
				continue
			}
			offers := p.Offers(b.gold, eff)
			for _, o := range offers {
				if o.Blocked != "" {
					continue
				}
				sc := 0
				switch o.Building {
				case "farm":
					sc = 35
					if b.food < foodNeed*4 {
						sc += 95
					} else if b.food < foodNeed*7 {
						sc += 40
					}
					if p.Modifier == "chernozem" {
						sc += 45
					} else if p.Terrain == "plains" {
						sc += 18
					}
					if b.arch.code == styleBuilder {
						sc += 15
					}
				case "bank":
					sc = 55
					if p.Modifier == "trade_hub" {
						sc += 45
					} else if p.Modifier == "grand_hub" {
						sc += 40
					}
					if b.arch.code == styleTrader {
						sc += 30
					}
				case "barracks":
					if barracksCount >= desiredBarracks || slices.Contains(p.Buildings, "barracks") {
						continue
					}
					sc = 65
					if barracksCount == 0 {
						sc += 55
					}
					if borderSet[p.ID] {
						sc += 30
					}
					if b.arch.code == styleConqueror {
						sc += 25
					}
				case "factory":
					sc = 38
					if p.Modifier == "ore_ridge" {
						sc += 48
					}
					if indNeed > 0 && b.industry < indNeed*5 {
						sc += 65
					}
					if factoryCount == 0 && b.econ >= 2 {
						sc += 30
					}
					if b.arch.code == styleConqueror {
						sc += 18
					}
				case "house":
					capPop := int64(25 + countIn(p.Buildings, "house")*15)
					sc = 22
					if p.Population >= capPop-3 {
						sc += 50
					}
					if b.happiness < 7200 {
						sc += 45
					}
					if b.arch.code == styleBuilder {
						sc += 20
					}
				case "port":
					if portCount >= b.arch.maxPorts {
						continue
					}
					sc = 32
					if portCount == 0 && b.gold >= 50000 && g.out.Tick >= 3 {
						sc += 42
					}
					if b.arch.code == styleTrader || b.arch.code == styleConqueror {
						sc += 18
					}
				case "air_defense":
					if b.mil < 3 || b.industry < indNeed*4+5000 {
						continue
					}
					if p.ID == b.capitalID || p.Modifier == "grand_hub" {
						sc = 42
					}
				}
				if p.Terrain == "hills" && o.Building != "house" {
					sc -= 10
				}
				if sc > 0 && (best == nil || sc > best.score) {
					c := candidate{idx: i, offer: o, score: sc}
					best = &c
				}
			}
		}
		if best == nil {
			break
		}
		p := &lands[best.idx]
		if g.exec("UPDATE countries SET gold=gold-$2 WHERE id=$1", b.id, best.offer.Cost) != nil {
			break
		}
		if g.exec("UPDATE provinces SET buildings=array_append(buildings,$2) WHERE id=$1", p.ID, best.offer.Building) != nil {
			break
		}
		b.gold -= best.offer.Cost
		p.Buildings = append(p.Buildings, best.offer.Building)
		switch best.offer.Building {
		case "barracks":
			barracksCount++
		case "port":
			portCount++
		case "factory":
			factoryCount++
		}
		built++
	}

	// Build up to 1 strategic bridge across a river blocking expansion or attack.
	bridgeCost := int64(15000)
	if b.state >= 2 {
		bridgeCost = 7500
	}
	if !isWinter && b.gold >= bridgeCost+b.arch.goldReserve {
		var aID, bID int
		err := g.row(`SELECT least(n.src,n.dst), greatest(n.src,n.dst)
			FROM neighbors n
			JOIN provinces p ON p.id=n.src AND p.country_id=$1
			JOIN provinces q ON q.id=n.dst
			WHERE n.river AND NOT n.bridge AND p.radiation=0 AND q.radiation=0
			AND (
				(q.country_id IS NULL AND (q.is_hub OR $2 >= 1))
				OR (q.country_id IS NOT NULL AND pact(q.country_id, $1, 'war'))
			)
			ORDER BY (q.country_id IS NOT NULL AND pact(q.country_id,$1,'war')) DESC, q.is_hub DESC, q.id
			LIMIT 1`, b.id, b.state).Scan(&aID, &bID)
		if err == nil && aID > 0 {
			if g.exec("UPDATE frontiers SET bridge=true WHERE a=$1 AND b=$2 AND river AND NOT bridge", aID, bID) == nil {
				_ = g.exec("UPDATE countries SET gold=gold-$2 WHERE id=$1", b.id, bridgeCost)
				b.gold -= bridgeCost
			}
		}
	}
}

func (g turn) botColonize(b *botState, lands []domain.Land, isWinter bool) {
	if b.state < 1 || b.gold < 15000 || b.food < 2500 {
		return
	}
	limit := 7 + []int{0, 2, 4, 7, 9}[b.state]
	maxCols := 3
	if b.state >= 2 {
		maxCols = 5
	}
	var activeCols int
	_ = g.row("SELECT count(*)::int FROM colonies WHERE country_id=$1", b.id).Scan(&activeCols)
	if activeCols >= maxCols {
		return
	}
	rows, err := g.tx.Query(g.ctx, `SELECT n.src, n.dst, q.is_hub,
		EXISTS(SELECT 1 FROM neighbors m JOIN provinces r ON r.id=m.dst WHERE m.src=q.id AND r.country_id IS NOT NULL AND r.country_id<>$1) AS near_rival
		FROM neighbors n
		JOIN provinces a ON a.id=n.src
		JOIN provinces q ON q.id=n.dst
		WHERE a.country_id=$1 AND a.soldiers>=2 AND a.radiation=0
		AND q.country_id IS NULL AND q.radiation=0
		AND NOT EXISTS(SELECT 1 FROM ruins WHERE province=q.id)
		AND NOT EXISTS(SELECT 1 FROM colonies WHERE target=q.id)
		AND (NOT n.river OR n.bridge OR $2)`, b.id, isWinter)
	if err != nil {
		return
	}
	type colCand struct {
		src, dst  int
		isHub     bool
		nearRival bool
		score     int
	}
	cands, _ := pgx.CollectRows(rows, func(r pgx.CollectableRow) (colCand, error) {
		var c colCand
		err := r.Scan(&c.src, &c.dst, &c.isHub, &c.nearRival)
		if err == nil {
			base := g.s.land(g.ctx, c.dst)
			if c.isHub {
				c.score += b.arch.hubBonus
			}
			switch base.Modifier {
			case "trade_hub":
				c.score += 120
				if b.arch.code == styleTrader {
					c.score += 60
				}
			case "ore_ridge":
				c.score += 100
				if b.arch.code == styleConqueror {
					c.score += 50
				}
			case "chernozem":
				c.score += 95
			}
			if base.Terrain == "coast" {
				c.score += 30
			} else if base.Terrain == "hills" {
				c.score += 20
			}
			if c.nearRival {
				if b.arch.code == styleConqueror {
					c.score += 25
				} else {
					c.score -= 15
				}
			}
		}
		return c, err
	})
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].score != cands[j].score {
			return cands[i].score > cands[j].score
		}
		return cands[i].dst < cands[j].dst
	})
	usedTarget := map[int]bool{}
	sent := 0
	for _, c := range cands {
		if activeCols+sent >= maxCols || b.gold < 15000 || b.food < 2500 {
			break
		}
		if usedTarget[c.dst] {
			continue
		}
		if len(lands)+activeCols+sent >= limit && !c.isHub {
			continue
		}
		if g.exec("INSERT INTO colonies(country_id,origin,target,due) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING", b.id, c.src, c.dst, g.out.Tick+1) == nil {
			_ = g.exec("UPDATE countries SET gold=gold-15000, food=food-1500 WHERE id=$1", b.id)
			b.gold -= 15000
			b.food -= 1500
			usedTarget[c.dst] = true
			sent++
		}
	}
}

func (g turn) botRecruit(b *botState, lands []domain.Land, isWinter bool) {
	var activeWars int
	_ = g.row("SELECT count(*)::int FROM pacts WHERE active AND kind='war' AND $1 IN (a,b)", b.id).Scan(&activeWars)
	targetGarrison := b.arch.garrisonPeace
	if activeWars > 0 {
		targetGarrison = b.arch.garrisonWar
	}
	foodNeed, indNeed := botBurn(lands, isWinter)
	// Reserve extra industry buffer when approaching winter.
	indMult := int64(2)
	if isWinter || (g.out.Tick+1)%8 == 0 {
		indMult = 3
	}
	canTank := b.econ >= 3 && b.mil >= 2

	for _, p := range lands {
		// Infantry
		if slices.Contains(p.Buildings, "barracks") && b.gold >= 8000 && b.food > foodNeed*4 {
			var queued int64
			_ = g.row("SELECT coalesce(quantity,0) FROM recruits WHERE province=$1 AND unit='soldier'", p.ID).Scan(&queued)
			if p.Soldiers+queued < targetGarrison {
				want := min(int64(3), targetGarrison-(p.Soldiers+queued))
				cost := want * 4000
				if b.gold >= cost+4000 {
					_ = g.exec("UPDATE countries SET gold=gold-$2 WHERE id=$1", b.id, cost)
					_ = g.exec(`INSERT INTO recruits(province,country_id,unit,quantity) VALUES($1,$2,'soldier',$3) ON CONFLICT(province,unit) DO UPDATE SET quantity=recruits.quantity+$3`, p.ID, b.id, want)
					b.gold -= cost
					foodNeed += want * 300
				}
			}
		}
		// Tanks
		if canTank && slices.Contains(p.Buildings, "factory") && b.gold >= 32000 && b.industry >= 3000+(indNeed+800)*indMult {
			var queued int64
			_ = g.row("SELECT coalesce(quantity,0) FROM recruits WHERE province=$1 AND unit='tank'", p.ID).Scan(&queued)
			if p.Tanks+queued < 3 {
				_ = g.exec("UPDATE countries SET gold=gold-25000, industry=industry-3000 WHERE id=$1", b.id)
				_ = g.exec(`INSERT INTO recruits(province,country_id,unit,quantity) VALUES($1,$2,'tank',1) ON CONFLICT(province,unit) DO UPDATE SET quantity=recruits.quantity+1`, p.ID, b.id)
				b.gold -= 25000
				b.industry -= 3000
				indNeed += 800
			}
		}
		// Cruisers
		if slices.Contains(p.Buildings, "port") && b.gold >= 48000 && b.industry >= 5000+(indNeed+1200)*indMult {
			var queued int64
			_ = g.row("SELECT coalesce(quantity,0) FROM recruits WHERE province=$1 AND unit='cruiser'", p.ID).Scan(&queued)
			if p.Cruisers+queued < 2 {
				_ = g.exec("UPDATE countries SET gold=gold-40000, industry=industry-5000 WHERE id=$1", b.id)
				_ = g.exec(`INSERT INTO recruits(province,country_id,unit,quantity) VALUES($1,$2,'cruiser',1) ON CONFLICT(province,unit) DO UPDATE SET quantity=recruits.quantity+1`, p.ID, b.id)
				b.gold -= 40000
				b.industry -= 5000
				indNeed += 1200
			}
		}
	}
}

func (g turn) botMilitary(b *botState, powers map[int64]float64, isWinter, isSummit bool) {
	myPow := powers[b.id]
	var activeWars int
	_ = g.row("SELECT count(*)::int FROM pacts WHERE active AND kind='war' AND $1 IN (a,b)", b.id).Scan(&activeWars)

	// 1. Consider declaring war on a weaker bordering rival.
	if g.out.Tick >= 6 && !isSummit && activeWars < b.arch.maxWars && b.happiness >= 5000 && myPow >= 8 && b.quarantine == 0 {
		if draw(fmt.Sprintf("war/%d/%d", g.out.Tick, b.id), 100) < b.arch.aggressiveness {
			rows, err := g.tx.Query(g.ctx, `SELECT DISTINCT c.id, c.is_bot,
				EXISTS(SELECT 1 FROM provinces WHERE country_id=c.id AND is_hub) AS has_hub,
				(SELECT count(*)::int FROM pacts p WHERE p.active AND p.kind='war' AND c.id IN (p.a,p.b)) AS their_wars
				FROM countries c
				JOIN provinces q ON q.country_id=c.id
				JOIN neighbors n ON n.dst=q.id AND (NOT n.river OR n.bridge OR $2)
				JOIN provinces a ON a.id=n.src AND a.country_id=$1
				WHERE c.id<>$1 AND c.archived_at IS NULL AND NOT c.underground AND c.quarantine=0
				AND NOT pact(c.id,$1,'war') AND NOT pact(c.id,$1,'nap') AND NOT allied(c.id,$1)`, b.id, isWinter)
			if err == nil {
				type target struct {
					id        int64
					isBot     bool
					hasHub    bool
					theirWars int
					score     float64
				}
				var best *target
				for rows.Next() {
					var t target
					if rows.Scan(&t.id, &t.isBot, &t.hasHub, &t.theirWars) != nil {
						continue
					}
					// Fairness: avoid dogpiling a human already fighting 2+ wars unless conqueror.
					if !t.isBot && t.theirWars >= 2 && b.arch.code != styleConqueror {
						continue
					}
					tp := math.Max(1, powers[t.id])
					reqRatio := b.arch.warRatio
					if t.hasHub {
						reqRatio *= 0.90
					}
					if myPow < tp*reqRatio {
						continue
					}
					t.score = myPow / tp
					if t.hasHub {
						t.score += 0.6
					}
					if best == nil || t.score > best.score {
						cp := t
						best = &cp
					}
				}
				rows.Close()
				if best != nil {
					if execSafe(g.ctx, g.tx, func() error {
						return g.botTurn(b, "propose", 0, map[string]any{"countryId": best.id, "kind": "war"}).diplomacy()
					}) {
						activeWars++
					}
				}
			}
		}
	}

	// 2. When at war: tactical land assaults & drone/bomb softening strikes.
	if activeWars > 0 {
		arows, aerr := g.tx.Query(g.ctx, `SELECT a.id, q.id, q.is_hub
			FROM provinces a
			JOIN neighbors n ON n.src=a.id AND (NOT n.river OR n.bridge OR $2)
			JOIN provinces q ON q.id=n.dst
			WHERE a.country_id=$1 AND a.radiation=0 AND q.country_id IS NOT NULL AND q.radiation=0
			AND pact(q.country_id,$1,'war')
			ORDER BY q.is_hub DESC, (a.soldiers+a.tanks*5) DESC
			LIMIT 8`, b.id, isWinter)
		if aerr == nil {
			type edge struct {
				from, to int
				isHub    bool
			}
			edges, _ := pgx.CollectRows(arows, func(r pgx.CollectableRow) (edge, error) {
				var e edge
				return e, r.Scan(&e.from, &e.to, &e.isHub)
			})
			for _, e := range edges {
				attGroups, err := g.forces(e.from)
				if err != nil || len(attGroups) == 0 {
					continue
				}
				var mine *force
				for i := range attGroups {
					if attGroups[i].ID == 0 && attGroups[i].Controller == b.id {
						mine = &attGroups[i]
						break
					}
				}
				if mine == nil || mine.Ready.Soldiers+mine.Ready.Tanks == 0 {
					continue
				}
				send := units{
					Soldiers: max(0, mine.Ready.Soldiers-1),
					Tanks:    mine.Ready.Tanks,
				}
				if send.Soldiers == 0 && send.Tanks == 0 {
					continue
				}
				defGroups, err := g.forces(e.to)
				if err != nil {
					continue
				}
				defPow := 0.0
				for _, d := range defGroups {
					v := d.Units.power(d.Level, d.Short)
					if d.General {
						v *= 1.15
					}
					defPow += v
				}
				if g.s.land(g.ctx, e.to).Terrain == "hills" {
					defPow *= 1.25
				}
				attPow := send.power(b.mil, b.shortage)

				// Soften slightly tough targets with drone or bomb before assaulting.
				if defPow > 0 && attPow > defPow*0.80 && attPow <= defPow*1.20 {
					if b.mil >= 4 && b.gold >= 35000 && b.industry >= 6000 {
						if execSafe(g.ctx, g.tx, func() error {
							return g.botTurn(b, "strike", 0, map[string]any{"fromId": e.from, "toId": e.to, "kind": "bomb"}).military()
						}) {
							g.refreshBot(b)
							defPow = math.Max(0, defPow-5)
						}
					} else if b.econ >= 3 && b.gold >= 22000 && b.industry >= 3500 {
						if execSafe(g.ctx, g.tx, func() error {
							return g.botTurn(b, "strike", 0, map[string]any{"fromId": e.from, "toId": e.to, "kind": "drone"}).military()
						}) {
							g.refreshBot(b)
							defPow = math.Max(0, defPow-2.5)
						}
					}
				}
				if attPow > defPow*1.12 {
					execSafe(g.ctx, g.tx, func() error {
						return g.botTurn(b, "march", 0, march{FromID: e.from, ToID: e.to, Action: "assault", Units: send}).military()
					})
				}
			}
		}

		// Amphibious naval landing between ports if available.
		prows, perr := g.tx.Query(g.ctx, `SELECT a.id, q.id FROM provinces a, provinces q
			WHERE a.country_id=$1 AND 'port'=ANY(a.buildings) AND a.radiation=0 AND a.cruisers>=1 AND a.soldiers>=3
			AND q.country_id IS NOT NULL AND 'port'=ANY(q.buildings) AND q.radiation=0 AND pact(q.country_id,$1,'war')
			ORDER BY q.is_hub DESC, (q.soldiers+q.tanks*5) ASC LIMIT 1`, b.id)
		if perr == nil {
			var fromPort, toPort int
			if prows.Next() {
				_ = prows.Scan(&fromPort, &toPort)
			}
			prows.Close()
			if fromPort > 0 {
				attGroups, _ := g.forces(fromPort)
				for _, ag := range attGroups {
					if ag.ID == 0 && ag.Controller == b.id && ag.Ready.Cruisers >= 1 && ag.Ready.Soldiers >= 3 {
						sol := min(ag.Ready.Soldiers-1, ag.Ready.Cruisers*4)
						if sol < 2 {
							break
						}
						send := units{Soldiers: sol, Cruisers: ag.Ready.Cruisers}
						defGroups, _ := g.forces(toPort)
						defPow := 0.0
						for _, d := range defGroups {
							defPow += d.Units.power(d.Level, d.Short)
						}
						attPow := (units{Soldiers: sol}).power(b.mil, b.shortage) + float64(send.Cruisers)*4
						if attPow > defPow*1.20 {
							execSafe(g.ctx, g.tx, func() error {
								return g.botTurn(b, "march", 0, march{FromID: fromPort, ToID: toPort, Action: "assault", Units: send}).military()
							})
						}
						break
					}
				}
			}
		}
	}

	// 3. Reposition interior troops 1 step closer to frontlines (enemies first, then rivals).
	g.botReposition(b, activeWars > 0, isWinter)
}

func (g turn) botReposition(b *botState, atWar, isWinter bool) {
	// Load own province adjacency (passable edges only).
	owned := map[int]bool{}
	erows, err := g.tx.Query(g.ctx, `SELECT id FROM provinces WHERE country_id=$1 AND radiation=0`, b.id)
	if err != nil {
		return
	}
	for erows.Next() {
		var id int
		if erows.Scan(&id) == nil {
			owned[id] = true
		}
	}
	erows.Close()
	if len(owned) < 2 {
		return
	}
	adj := map[int][]int{}
	arows, err := g.tx.Query(g.ctx, `SELECT n.src, n.dst FROM neighbors n
		JOIN provinces a ON a.id=n.src AND a.country_id=$1 AND a.radiation=0
		JOIN provinces q ON q.id=n.dst AND q.country_id=$1 AND q.radiation=0
		WHERE NOT n.river OR n.bridge OR $2`, b.id, isWinter)
	if err != nil {
		return
	}
	for arows.Next() {
		var u, v int
		if arows.Scan(&u, &v) == nil {
			adj[u] = append(adj[u], v)
		}
	}
	arows.Close()

	// Find frontline provinces (BFS sources).
	frontQ := `SELECT DISTINCT a.id FROM provinces a JOIN neighbors n ON n.src=a.id JOIN provinces q ON q.id=n.dst
		WHERE a.country_id=$1 AND a.radiation=0 AND q.country_id IS NOT NULL AND q.country_id<>$1 AND NOT allied(q.country_id,$1)`
	if atWar {
		frontQ += ` AND pact(q.country_id,$1,'war')`
	}
	frows, err := g.tx.Query(g.ctx, frontQ, b.id)
	if err != nil {
		return
	}
	dist := map[int]int{}
	nextHop := map[int]int{}
	queue := []int{}
	for frows.Next() {
		var id int
		if frows.Scan(&id) == nil {
			dist[id] = 0
			queue = append(queue, id)
		}
	}
	frows.Close()
	if len(queue) == 0 {
		return
	}
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		for _, v := range adj[u] {
			if _, seen := dist[v]; !seen {
				dist[v] = dist[u] + 1
				nextHop[v] = u
				queue = append(queue, v)
			}
		}
	}

	moves := 0
	for pid, d := range dist {
		if d == 0 || moves >= 6 {
			continue
		}
		hop := nextHop[pid]
		if hop == 0 {
			continue
		}
		groups, err := g.forces(pid)
		if err != nil {
			continue
		}
		for _, ag := range groups {
			if ag.ID != 0 || ag.Controller != b.id {
				continue
			}
			keep := int64(1)
			if pid == b.capitalID {
				keep = 2
			}
			sol := max(0, ag.Ready.Soldiers-keep)
			tnk := ag.Ready.Tanks
			if sol == 0 && tnk == 0 {
				continue
			}
			if execSafe(g.ctx, g.tx, func() error {
				return g.botTurn(b, "march", 0, march{FromID: pid, ToID: hop, Action: "move", Units: units{Soldiers: sol, Tanks: tnk}}).military()
			}) {
				moves++
			}
		}
	}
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
	advCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if _, err := s.administer(advCtx, "host:ready", fmt.Sprintf("ready-%d", tick+1), payload); err != nil {
		log.Printf("auto-advance on ready failed (tick %d): %v", tick, err)
	}
}

// recordTimelapseTx saves a compact ownership snapshot for the current tick.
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
