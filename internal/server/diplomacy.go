package server

import (
	"context"
	"github.com/jackc/pgx/v5"
	"hegemony/internal/domain"
	"hegemony/internal/moderation"
	"strings"
	"time"
	"unicode/utf8"
)

func relations(ctx context.Context, tx pgx.Tx, id int64) (map[string]any, error) {
	out := map[string]any{}
	for field, q := range map[string]string{
		"alliances":   `SELECT a.id,a.name,a.tag,a.leader AS "leaderId",array_agg(b.country_id ORDER BY joined) AS members,coalesce((SELECT sum(amount)::bigint FROM deposits WHERE alliance_id=a.id),0) AS fund FROM alliances a JOIN allies b ON b.alliance_id=a.id WHERE $1::bigint>=0 GROUP BY a.id ORDER BY a.id`,
		"invitations": `SELECT i.id,i.alliance_id AS "allianceId",target,expires AS "expiresTick" FROM ally_invites i JOIN alliances a ON a.id=i.alliance_id WHERE target=$1 OR leader=$1 ORDER BY i.id`,
		"pacts":       `SELECT id,a,b,kind,CASE WHEN NOT active THEN 'pending' WHEN kind='trade_route' AND NOT working THEN 'suspended' ELSE 'active' END AS status,coalesce(expires,0) AS "expiresTick",duration AS ticks FROM pacts WHERE active OR $1 IN(a,b) ORDER BY id`,
	} {
		list, err := getList(ctx, tx, q, id)
		if err != nil {
			return nil, err
		}
		out[field] = list
	}
	return out, nil
}
func (g turn) diplomacy() error {
	body, key := g.cmd.Body, g.cmd.Province
	if !g.can("minister_foreign") {
		return forbidden
	}
	switch g.cmd.Action {
	case "alliance":
		if g.role != "owner" {
			return forbidden
		}
		var in struct{ Name, Tag string }
		if !decode(body, &in) {
			return invalid
		}
		in.Name = strings.TrimSpace(in.Name)
		in.Tag = strings.ToUpper(strings.TrimSpace(in.Tag))
		if utf8.RuneCountInString(in.Name) < 2 || utf8.RuneCountInString(in.Name) > 64 || in.Tag == "" || utf8.RuneCountInString(in.Tag) > 8 {
			return invalid
		}
		if !moderation.Title(in.Name) || !moderation.Title(in.Tag) {
			return language
		}
		if err := g.spend(100000, 0, 0); err != nil {
			return err
		}
		if err := g.row(`INSERT INTO alliances(name,tag,leader) VALUES($1,$2,$3) RETURNING id`, in.Name, in.Tag, g.id).Scan(&g.out.ID); err != nil {
			return err
		}
		if err := g.exec("DELETE FROM ally_invites WHERE target=$1", g.id); err != nil {
			return err
		}
		return g.exec("INSERT INTO allies(country_id,alliance_id) VALUES($1,$2)", g.id, g.out.ID)
	case "ally":
		var in struct{ CountryID int64 }
		if !decode(body, &in) || in.CountryID == g.id {
			return invalid
		}
		if err := g.require(`INSERT INTO ally_invites(alliance_id,target,expires) SELECT a.id,c.id,$3 FROM alliances a JOIN countries c ON c.id=$2 WHERE a.leader=$1 AND c.archived_at IS NULL AND NOT c.underground AND NOT EXISTS(SELECT FROM allies WHERE country_id=c.id) AND (SELECT count(*) FROM allies WHERE alliance_id=a.id)<4 AND NOT EXISTS(SELECT FROM allies WHERE alliance_id=a.id AND pact(country_id,$2,'war'))`, g.id, in.CountryID, g.out.Tick+8); err != nil {
			return err
		}
		return g.note(in.CountryID, "Вас пригласили в альянс.")
	case "reviewAlly":
		if g.role != "owner" {
			return forbidden
		}
		var in struct{ Accept *bool }
		if !decode(body, &in) || in.Accept == nil {
			return invalid
		}
		var alliance int64
		if err := g.row("DELETE FROM ally_invites WHERE id=$1 AND target=$2 AND expires>$3 RETURNING alliance_id", key, g.id, g.out.Tick).Scan(&alliance); err != nil {
			return err
		}
		if !*in.Accept {
			return nil
		}
		if err := g.exec("DELETE FROM ally_invites WHERE target=$1", g.id); err != nil {
			return err
		}
		return g.require(`INSERT INTO allies(country_id,alliance_id) SELECT $1,$2 WHERE (SELECT count(*) FROM allies WHERE alliance_id=$2)<4 AND NOT EXISTS(SELECT FROM allies WHERE alliance_id=$2 AND pact(country_id,$1,'war'))`, g.id, alliance)
	case "removeAlly":
		if g.role != "owner" {
			return forbidden
		}
		var in struct{ CountryID int64 }
		if !decode(body, &in) {
			return invalid
		}
		var ok bool
		if err := g.row("SELECT EXISTS(SELECT FROM allies m JOIN alliances a ON a.id=m.alliance_id WHERE m.country_id=$1 AND ($2=m.country_id OR $2=a.leader))", in.CountryID, g.id).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return forbidden
		}
		return g.leaveAlliance(in.CountryID)
	case "deposit":
		if g.role != "owner" {
			return forbidden
		}
		var in struct{ Gold int64 }
		if !decode(body, &in) || in.Gold < 1 || in.Gold > 30000 {
			return invalid
		}
		if err := g.spend(in.Gold, 0, 0); err != nil {
			return err
		}
		return g.require(`INSERT INTO deposits SELECT alliance_id,country_id,$2 FROM allies JOIN countries ON id=country_id WHERE country_id=$1 AND quarantine=0 ON CONFLICT(alliance_id,country_id) DO UPDATE SET amount=deposits.amount+excluded.amount`, g.id, in.Gold)
	case "propose":
		var in struct {
			CountryID int64
			Kind      string
			Ticks     int
		}
		if !decode(body, &in) || in.CountryID <= 0 || in.CountryID == g.id {
			return invalid
		}
		if in.Kind != "nap" && in.Ticks != 0 {
			return invalid
		}
		var war, nap, ally, summit, ready bool
		var name string
		if err := g.row(`SELECT pact($1,$2,'war'),pact($1,$2,'nap'),allied($1,$2),(SELECT event='summit' FROM world),a.quarantine+b.quarantine=0,a.name FROM countries a JOIN countries b ON b.id=$2 WHERE a.id=$1 AND b.archived_at IS NULL AND NOT b.underground`, g.id, in.CountryID).Scan(&war, &nap, &ally, &summit, &ready, &name); err != nil {
			return err
		}
		var expires any = g.out.Tick + 8
		switch in.Kind {
		case "war":
			if g.role != "owner" {
				return forbidden
			}
			if ally || nap || summit || war {
				return conflict("Объявление войны запрещено действующими отношениями или саммитом.")
			}
			if err := g.exec("DELETE FROM pacts WHERE $1 IN(a,b) AND $2 IN(a,b)", g.id, in.CountryID); err != nil {
				return err
			}
			if err := g.cancelBetween(g.id, in.CountryID); err != nil {
				return err
			}
			expires = nil
		case "peace":
			if !war {
				return conflict("Страны уже живут в мире.")
			}
		case "nap":
			if war || in.Ticks != 8 && in.Ticks != 16 {
				return invalid
			}
		case "trade_route":
			if war || !ready {
				return conflict("Для маршрута нужен мир и завершённый карантин.")
			}
		default:
			return invalid
		}
		if err := g.row("INSERT INTO pacts(a,b,kind,active,expires,duration) VALUES($1,$2,$3,$4,$5,$6) RETURNING id", g.id, in.CountryID, in.Kind, in.Kind == "war", expires, in.Ticks).Scan(&g.out.ID); err != nil {
			return err
		}
		if in.Kind == "war" {
			return g.alert(in.CountryID, name+" объявляет войну.")
		}
		return g.note(in.CountryID, "Новое предложение от страны «"+name+"».")
	case "decide":
		var in struct{ Action string }
		if !decode(body, &in) {
			return invalid
		}
		var a, b int64
		var kind string
		var active bool
		var duration int
		if err := g.row("SELECT a,b,kind,active,duration FROM pacts WHERE id=$1 AND $2 IN(a,b)", key, g.id).Scan(&a, &b, &kind, &active, &duration); err != nil {
			return err
		}
		if active {
			if in.Action != "terminate" || kind != "trade_route" {
				return forbidden
			}
			return g.exec("DELETE FROM pacts WHERE id=$1", key)
		}
		if in.Action == "withdraw" && g.id == a || in.Action == "reject" && g.id == b {
			return g.exec("DELETE FROM pacts WHERE id=$1", key)
		}
		if in.Action != "accept" || g.id != b {
			return forbidden
		}
		if kind == "peace" {
			return g.exec("DELETE FROM pacts WHERE $1 IN(a,b) AND $2 IN(a,b) AND kind IN ('war','peace')", a, b)
		}
		var expires any
		if kind == "nap" {
			expires = g.out.Tick + int64(duration)
		}
		return g.require("UPDATE pacts SET active=true,expires=$2 WHERE id=$1 AND NOT pact(a,b,'war')", key, expires)
	}
	return invalid
}

func (g turn) alert(id int64, body string) error {
	return g.exec("INSERT INTO notices(country_id,tick,body) SELECT id,$2,$3 FROM countries WHERE id=$1 OR allied(id,$1)", id, g.out.Tick, body)
}
func (g turn) leaveAlliance(id int64) error {
	var alliance int64
	if err := g.row("SELECT coalesce((SELECT alliance_id FROM allies WHERE country_id=$1),0)", id).Scan(&alliance); err != nil || alliance == 0 {
		return err
	}
	if err := g.exec("DELETE FROM allies WHERE country_id=$1", id); err != nil {
		return err
	}
	var leader int64
	if err := g.row("SELECT coalesce((SELECT country_id FROM allies WHERE alliance_id=$1 ORDER BY joined LIMIT 1),0)", alliance).Scan(&leader); err != nil {
		return err
	}
	if leader == 0 {
		if err := g.exec("SELECT set_config('game.reason','fund_refund',true)"); err != nil {
			return err
		}
		if err := g.exec("UPDATE countries SET gold=gold+amount FROM deposits WHERE countries.id=country_id AND alliance_id=$1 AND archived_at IS NULL", alliance); err != nil {
			return err
		}
		if err := g.exec("DELETE FROM alliances WHERE id=$1", alliance); err != nil {
			return err
		}
	} else if err := g.exec("UPDATE alliances SET leader=$2 WHERE id=$1 AND leader=$3", alliance, leader, id); err != nil {
		return err
	}
	if err := g.expireContracts(); err != nil {
		return err
	}
	return g.recall()
}

func (g turn) routes() (map[int64]int64, error) {
	slots := map[int64]int64{}
	routes := map[int64]int64{}
	rows, err := g.tx.Query(g.ctx, `SELECT c.id,1+2*EXISTS(SELECT FROM members WHERE country_id=c.id AND role='minister_foreign' AND active_at>$1 AND active_at<=$2)::int FROM countries c WHERE archived_at IS NULL`, g.now.Add(-24*time.Hour), g.now)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, n int64
		if err = rows.Scan(&id, &n); err != nil {
			rows.Close()
			return nil, err
		}
		slots[id] = n
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows, err = g.tx.Query(g.ctx, "SELECT id,country_id FROM provinces WHERE country_id IS NOT NULL AND radiation=0")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p int
		var id int64
		if err = rows.Scan(&p, &id); err != nil {
			rows.Close()
			return nil, err
		}
		if g.s.land(g.ctx, p).Modifier == "trade_hub" {
			slots[id]++
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows, err = g.tx.Query(g.ctx, `SELECT d.id,d.a,d.b FROM pacts d JOIN countries x ON x.id=d.a JOIN countries y ON y.id=d.b
 WHERE kind='trade_route' AND active AND x.quarantine+y.quarantine=0 AND NOT pact(d.a,d.b,'war') AND
 (EXISTS(SELECT FROM neighbors JOIN provinces p ON p.id=src JOIN provinces q ON q.id=dst WHERE p.country_id=d.a AND q.country_id=d.b AND p.radiation+q.radiation=0)
 OR (SELECT count(DISTINCT country_id) FROM provinces WHERE country_id IN(d.a,d.b) AND 'port'=ANY(buildings) AND radiation=0)=2) ORDER BY d.id`)
	if err != nil {
		return nil, err
	}
	active := []int64{}
	for rows.Next() {
		var id, a, b int64
		if err = rows.Scan(&id, &a, &b); err != nil {
			rows.Close()
			return nil, err
		}
		if slots[a] > 0 && slots[b] > 0 {
			slots[a]--
			slots[b]--
			routes[a]++
			routes[b]++
			active = append(active, id)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return routes, g.exec("UPDATE pacts SET working=id=ANY($1::bigint[]) WHERE kind='trade_route'", active)
}
func (g turn) subsidy(id int64, e *domain.Effects) error {
	var limit, alliance int64
	if err := g.row(`SELECT coalesce(sum(cardinality(array_positions(buildings,'barracks'))*500),0),coalesce(max(alliance_id),0) FROM provinces p JOIN allies USING(country_id) WHERE country_id=$1 AND radiation=0 AND EXISTS(SELECT FROM pacts WHERE $1 IN(a,b) AND kind='war' AND active)`, id).Scan(&limit, &alliance); err != nil || limit == 0 {
		return err
	}
	return g.row(`WITH use AS (SELECT country_id,least(amount,greatest(0,$2::bigint-coalesce(sum(amount) OVER(ORDER BY country_id ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING),0)))::bigint AS n FROM deposits WHERE alliance_id=$1), paid AS (UPDATE deposits d SET amount=amount-n FROM use u WHERE d.country_id=u.country_id AND alliance_id=$1 RETURNING u.n) SELECT coalesce(sum(n),0)::bigint FROM paid`, alliance, limit).Scan(&e.Subsidy)
}
