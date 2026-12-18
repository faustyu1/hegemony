package server

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"github.com/jackc/pgx/v5"
	"hegemony/internal/domain"
	"slices"
	"time"
)

type unitRule struct {
	key, site      string
	limit, pace    int
	gold, industry int64
}

var roster = []unitRule{{"soldier", "barracks", 20, 300, 4000, 0}, {"tank", "factory", 3, 100, 25000, 3000}, {"cruiser", "port", 2, 100, 40000, 5000}}

func unitIndex(name string) int {
	return slices.IndexFunc(roster, func(u unitRule) bool { return u.key == name })
}

func (g turn) recruit(p progress) error {
	if !g.can("general") {
		return forbidden
	}
	var in struct {
		Unit   string
		Amount int
	}
	if !decode(g.cmd.Body, &in) {
		return invalid
	}
	index := unitIndex(in.Unit)
	if index < 0 || in.Amount < 1 || in.Amount > roster[index].limit {
		return invalid
	}
	u := roster[index]
	if index == 1 && !p.effects().CanRecruitTank() {
		return conflict("Нужны индустриализация и бронетанковый корпус.")
	}
	err := g.require(`INSERT INTO recruits(province,country_id,unit,quantity)
 SELECT id,$2,$3,$4::integer FROM provinces p WHERE id=$1 AND country_id=$2 AND $5=ANY(buildings) AND radiation=0 AND
 (ARRAY[soldiers,tanks,cruisers])[$6]+coalesce((SELECT sum(units[$6]) FROM groups_abroad WHERE province=p.id),0)+coalesce((SELECT quantity FROM recruits WHERE province=p.id AND unit=$3),0)+$4 <= $7
 ON CONFLICT(province,unit) DO UPDATE SET quantity=recruits.quantity+excluded.quantity`, g.cmd.Province, g.id, u.key, in.Amount, u.site, index+1, u.limit)
	if err != nil {
		return err
	}
	return g.spend(u.gold*int64(in.Amount), 0, u.industry*int64(in.Amount))
}

func draw(seed string, limit int) int {
	h := sha256.Sum256([]byte(seed))
	return int(binary.BigEndian.Uint64(h[:8]) % uint64(limit))
}
func (g turn) startDay() error {
	tick := g.out.Tick
	if tick%8 == 0 {
		ev := []string{"drought", "boom", "winter", "summit"}[draw(fmt.Sprint("world/", tick), 4)]
		if err := g.exec("UPDATE world SET event=$1,event_until=$2", ev, tick+1); err != nil {
			return err
		}
		if err := g.note(0, map[string]string{"drought": "Засуха. Фермы дают на 30% меньше еды.", "boom": "Торговый бум. Банки и торговые пути приносят на 25% больше.", "winter": "Зима. Реки замёрзли, содержание техники удвоилось.", "summit": "Саммит. Новые войны запрещены."}[ev]); err != nil {
			return err
		}
	} else if err := g.exec("UPDATE world SET event='' WHERE event_until<$1 AND event<>''", tick); err != nil {
		return err
	}
	if tick%2 == 0 && draw(fmt.Sprint("disease/", tick), 100) < 10 {
		var id int64
		if err := g.row(`SELECT coalesce((SELECT id FROM countries WHERE archived_at IS NULL AND NOT underground AND happiness<5000 AND state_level<2 AND sick_until<$1 ORDER BY happiness,id LIMIT 1),0)`, tick).Scan(&id); err != nil {
			return err
		}
		if id != 0 {
			if err := g.exec("UPDATE countries SET sick_until=$2,happiness=greatest(0,happiness-1000) WHERE id=$1", id, tick+1); err != nil {
				return err
			}
			if err := g.exec("UPDATE provinces SET population=greatest(least(1,population),population*85/100) WHERE country_id=$1", id); err != nil {
				return err
			}
			if err := g.note(id, "Эпидемия. Рост населения остановлен на два дня."); err != nil {
				return err
			}
		}
	}
	return g.exec("UPDATE provinces SET moved='{0,0,0}' WHERE country_id IS NOT NULL AND moved<>'{0,0,0}'")
}
func (g turn) finishDay() error {
	tick := g.out.Tick
	if err := g.crises(); err != nil {
		return err
	}
	if err := g.exec(`WITH done AS (DELETE FROM colonies WHERE due<=$1 RETURNING *),
 success AS (SELECT d.*,row_number() OVER(PARTITION BY origin ORDER BY target) AS pos FROM done d JOIN provinces a ON a.id=origin JOIN provinces b ON b.id=target JOIN neighbors n ON n.src=origin AND n.dst=target WHERE a.country_id=d.country_id AND a.radiation=0 AND b.radiation=0 AND b.country_id IS NULL AND NOT EXISTS(SELECT FROM ruins WHERE province=b.id) AND (NOT river OR bridge OR (SELECT event='winter' FROM world))),
 valid AS (SELECT s.* FROM success s JOIN provinces p ON p.id=origin AND p.soldiers>=pos),
 settlers AS (UPDATE provinces p SET soldiers=soldiers-v.n FROM (SELECT origin,count(*) AS n FROM valid GROUP BY origin) v WHERE p.id=v.origin),
 settled AS (UPDATE provinces p SET country_id=v.country_id,population=12,soldiers=1 FROM valid v WHERE p.id=v.target RETURNING p.id)
 INSERT INTO notices(country_id,tick,body) SELECT d.country_id,$1,CASE WHEN s.id IS NULL THEN 'Не удалось заселить землю №' ELSE 'Новая колония №' END||d.target FROM done d LEFT JOIN settled s ON d.target=s.id`, tick); err != nil {
		return err
	}
	if err := g.checkFacilities(); err != nil {
		return err
	}
	for i, u := range roster {
		col := []string{"soldiers", "tanks", "cruisers"}[i]
		if err := g.exec(fmt.Sprintf(`WITH work AS (SELECT r.province,r.quantity,r.progress+$2::integer*CASE WHEN EXISTS(SELECT FROM members WHERE country_id=r.country_id AND role='general' AND active_at>$3 AND active_at<=$4) THEN 115 ELSE 100 END/100 AS total FROM recruits r WHERE unit=$1),
 job AS (SELECT *,least(quantity,total/100) AS n FROM work),
 production AS (UPDATE provinces p SET %s=%s+j.n FROM job j WHERE p.id=j.province)
 UPDATE recruits r SET progress=j.total-100*j.n,quantity=r.quantity-j.n FROM job j WHERE r.province=j.province AND r.unit=$1`, col, col), u.key, u.pace, g.now.Add(-24*time.Hour), g.now); err != nil {
			return err
		}
		if err := g.exec("DELETE FROM recruits WHERE quantity=0"); err != nil {
			return err
		}
	}
	for _, sql := range []string{
		`WITH done AS (DELETE FROM focuses WHERE due<=$1 RETURNING *), advanced AS (UPDATE countries SET economy=economy+(branch='economy')::int,military=military+(branch='military')::int,state_level=state_level+(branch='state')::int FROM done WHERE id=country_id)
 INSERT INTO notices(country_id,tick,body) SELECT country_id,$1,'Исследование завершено. Уровень '||level FROM done`,
		"UPDATE provinces SET population=CASE WHEN radiation<=$1 THEN 1 ELSE population END,radiation=CASE WHEN radiation<=$1 THEN 0 ELSE radiation END WHERE radiation>0",
		"UPDATE countries SET resistance=least(8,resistance+1) WHERE underground AND archived_at IS NULL AND $1::bigint>=0",
		"DELETE FROM applications WHERE expires<=$1", "DELETE FROM ally_invites WHERE expires<=$1", "DELETE FROM pacts WHERE expires<=$1",
	} {
		if err := g.exec(sql, tick); err != nil {
			return err
		}
	}
	if err := g.exec("DELETE FROM invites WHERE expires_at<=$1 OR remaining=0", g.now); err != nil {
		return err
	}
	if err := g.expireContracts(); err != nil {
		return err
	}
	return expire(g.ctx, g.tx, tick)
}

func (g turn) crises() error {
	// Rank destinations against post-growth capacity, one family per country.
	rows, err := g.tx.Query(g.ctx, `SELECT id FROM countries WHERE archived_at IS NULL AND NOT underground AND happiness<4000 AND borders_open ORDER BY id`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err = g.exec(`WITH choice AS (SELECT src,dst FROM neighbors JOIN provinces a ON a.id=src JOIN provinces b ON b.id=dst JOIN countries c ON c.id=b.country_id
 WHERE a.country_id=$1 AND b.country_id<>$1 AND a.population>1 AND b.radiation=0 AND c.borders_open AND c.happiness>=6000 AND (NOT river OR bridge OR (SELECT event='winter' FROM world))
 AND b.population<25+15*cardinality(array_positions(b.buildings,'house')) ORDER BY a.population DESC,c.happiness DESC,dst,src LIMIT 1),
 moved AS (UPDATE provinces SET population=population+CASE WHEN id=src THEN -1 ELSE 1 END FROM choice WHERE id IN(src,dst))
 INSERT INTO events(kind,source,target,province) SELECT 'migration',$1,country_id,dst FROM choice JOIN provinces ON id=dst`, id); err != nil {
			return err
		}
	}
	rows, err = g.tx.Query(g.ctx, `SELECT id,capital_id,happiness FROM countries WHERE archived_at IS NULL AND NOT underground AND happiness<2000 ORDER BY id`)
	if err != nil {
		return err
	}
	type risk struct {
		id             int64
		capital, happy int
	}
	risks, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (risk, error) {
		var r risk
		err := row.Scan(&r.id, &r.capital, &r.happy)
		return r, err
	})
	if err != nil {
		return err
	}
	for _, r := range risks {
		seed := fmt.Sprintf("%d/%d", g.out.Tick, r.id)
		if draw("riot/"+seed, 2) == 0 {
			if _, err := g.loseBuilding(r.id, seed); err != nil {
				return err
			}
		}
		if r.happy < 1000 {
			if err := g.secede(r.id, r.capital); err != nil {
				return err
			}
		}
	}
	return nil
}
func (g turn) secede(id int64, capital int) error {
	rows, err := g.tx.Query(g.ctx, "SELECT id FROM provinces WHERE country_id=$1 ORDER BY id", id)
	if err != nil {
		return err
	}
	lands, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil || len(lands) < 2 {
		return err
	}
	roads, err := g.tx.Query(g.ctx, `SELECT src,dst FROM neighbors n JOIN provinces a ON a.id=src JOIN provinces b ON b.id=dst WHERE a.country_id=$1 AND b.country_id=$1 AND (NOT river OR bridge OR (SELECT event='winter' FROM world))`, id)
	if err != nil {
		return err
	}
	adj := map[int][]int{}
	for roads.Next() {
		var a, b int
		if err := roads.Scan(&a, &b); err != nil {
			roads.Close()
			return err
		}
		adj[a] = append(adj[a], b)
	}
	if err = roads.Err(); err != nil {
		return err
	}
	dist := map[int]int{capital: 0}
	queue := []int{capital}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, b := range adj[p] {
			if _, ok := dist[b]; !ok {
				dist[b] = dist[p] + 1
				queue = append(queue, b)
			}
		}
	}
	target := capital
	for _, land := range lands {
		if _, ok := dist[land]; !ok {
			target = land
			break
		}
		if dist[land] > dist[target] {
			target = land
		}
	}
	if err := g.exec("UPDATE provinces SET country_id=NULL,population=0,growth=0,buildings='{}',soldiers=0,tanks=0,cruisers=0 WHERE id=$1", target); err != nil {
		return err
	}
	return g.note(id, fmt.Sprintf("Восстание. Провинция №%d отделилась.", target))
}

func (g turn) effects(id int64) (domain.Effects, error) {
	var e domain.Effects
	var isBot bool
	err := g.row(`SELECT economy,military,state_level,is_bot,event='winter',event='boom',event='drought',sick_until>=$2 FROM countries CROSS JOIN world WHERE id=$1`, id, g.out.Tick).Scan(&e.Economy, &e.Military, &e.State, &isBot, &e.Winter, &e.Boom, &e.Drought, &e.Sick)
	if err != nil {
		return e, err
	}
	if isBot {
		e.Ruler = true
		e.Abandoned = false
	} else {
		err = g.row(`SELECT count(*) FILTER(WHERE role<>'owner'),count(*) FILTER(WHERE role='owner')>0,count(*) FILTER(WHERE role='minister_economy')>0,NOT EXISTS(SELECT FROM members WHERE country_id=$1 AND active_at>$4 AND active_at<=$3) FROM members WHERE country_id=$1 AND active_at>$2 AND active_at<=$3`, id, g.now.Add(-24*time.Hour), g.now, g.now.Add(-7*24*time.Hour)).Scan(&e.ActiveOthers, &e.Ruler, &e.Economist, &e.Abandoned)
		if err != nil {
			return e, err
		}
	}
	err = g.row(`SELECT coalesce(sum(units[1]),0),coalesce(sum(units[2]),0),coalesce(sum(units[3]),0) FROM groups_abroad WHERE controller=$1`, id).Scan(&e.AwaySoldiers, &e.AwayTanks, &e.AwayCruisers)
	return e, err
}

func (s *Server) advance(ctx context.Context, tx pgx.Tx, tick int64, at time.Time) error {
	g := turn{s: s, ctx: ctx, tx: tx, out: &receipt{Tick: tick}, now: at}
	if err := g.startDay(); err != nil {
		return err
	}
	routes, err := g.routes()
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, "SELECT id FROM countries WHERE archived_at IS NULL AND NOT underground ORDER BY id FOR UPDATE")
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		c, err := country(ctx, tx, id)
		if err != nil {
			return err
		}
		e, err := g.effects(id)
		if err != nil {
			return err
		}
		e.Routes = routes[id]
		rows, err = tx.Query(ctx, "SELECT id,population,soldiers,tanks,cruisers,growth,buildings FROM provinces WHERE country_id=$1 AND radiation=0 ORDER BY id FOR UPDATE", id)
		if err != nil {
			return err
		}
		lands, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Land, error) {
			var p domain.Land
			err := row.Scan(&p.ID, &p.Population, &p.Soldiers, &p.Tanks, &p.Cruisers, &p.Growth, &p.Buildings)
			if err == nil {
				base := s.land(ctx, p.ID)
				p.Terrain = base.Terrain
				p.Modifier = base.Modifier
			}
			return p, err
		})
		if err != nil {
			return err
		}
		if err := g.subsidy(id, &e); err != nil {
			return err
		}
		domain.Advance(tick, &c, lands, e)
		if err := g.decline(&c); err != nil {
			return err
		}
		if c.Report.Starving {
			if err := g.exec("UPDATE groups_abroad SET units[1]=units[1]*85/100 WHERE controller=$1", id); err != nil {
				return err
			}
			if err := g.note(id, "Голод! Не хватило провизии — счастье упало на 12%, часть пехоты погибла."); err != nil {
				return err
			}
		}
		if err := g.exec(`UPDATE countries SET gold=$2,food=$3,industry=$4,happiness=$5,quarantine=$6,report=$7,hunger_days=$8,idle_days=$9 WHERE id=$1`, id, c.Gold, c.Food, c.Industry, c.Happiness, c.Quarantine, c.Report, c.HungerDays, c.IdleDays); err != nil {
			return err
		}
		for _, p := range lands {
			if err := g.exec("UPDATE provinces SET population=$2,soldiers=$3,growth=$4 WHERE id=$1", p.ID, p.Population, p.Soldiers, p.Growth); err != nil {
				return err
			}
		}
		if err := g.exec("INSERT INTO tick_reports VALUES($1,$2,$3)", tick, id, c.Report); err != nil {
			return err
		}
		if err := g.note(id, fmt.Sprintf("День %d. Золото %+.2f, еда %+.2f, промышленность %+.2f.", tick, float64(c.Report.GoldDelta)/100, float64(c.Report.FoodDelta)/100, float64(c.Report.IndustryDelta)/100)); err != nil {
			return err
		}
	}
	if err := g.runBots(); err != nil {
		return err
	}
	if err := g.finishDay(); err != nil {
		return err
	}
	if err := g.resolveRuins(); err != nil {
		return err
	}
	if err := g.exec("DELETE FROM groups_abroad WHERE units='{0,0,0}'"); err != nil {
		return err
	}
	if err := recordTimelapseTx(ctx, tx, tick); err != nil {
		return err
	}
	if err := g.exec(`INSERT INTO notices(tick,body) SELECT $1,'День '||$1::bigint||'. Стран в игре — '||count(*)||'. Провинций под управлением — '||coalesce(sum(lands),0)||'.' FROM scores`, tick); err != nil {
		return err
	}
	var endTick int64
	if err := g.row("SELECT season_end_tick FROM world").Scan(&endTick); err != nil {
		return err
	}
	if endTick > 0 && tick >= endTick {
		return g.finishSeason()
	}
	return nil
}
