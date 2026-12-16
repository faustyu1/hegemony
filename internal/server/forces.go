package server

import (
	"math"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

type units struct {
	Soldiers int64 `json:"soldiers"`
	Tanks    int64 `json:"tanks"`
	Cruisers int64 `json:"cruisers"`
}

func (u units) array() []int64  { return []int64{u.Soldiers, u.Tanks, u.Cruisers} }
func fromArray(a []int64) units { return units{a[0], a[1], a[2]} }
func (u units) count() int64    { return u.Soldiers + u.Tanks + u.Cruisers }
func (u units) valid() bool {
	return u.count() > 0 && u.Soldiers >= 0 && u.Soldiers <= 20 && u.Tanks >= 0 && u.Tanks <= 3 && u.Cruisers >= 0 && u.Cruisers <= 2
}
func (u units) add(v units) units {
	return units{u.Soldiers + v.Soldiers, u.Tanks + v.Tanks, u.Cruisers + v.Cruisers}
}
func (u units) sub(v units) units {
	return units{u.Soldiers - v.Soldiers, u.Tanks - v.Tanks, u.Cruisers - v.Cruisers}
}
func (u units) contains(v units) bool {
	return u.Soldiers >= v.Soldiers && u.Tanks >= v.Tanks && u.Cruisers >= v.Cruisers
}
func (u units) power(level int, shortage bool) float64 {
	p := float64(u.Soldiers)
	if level >= 1 {
		p *= 1.15
	}
	if shortage {
		return p
	}
	t := float64(u.Tanks * 5)
	if level >= 2 {
		t *= 1.10
	}
	return p + t + float64(u.Cruisers*8)
}
func (u *units) damage(points float64, seed string) float64 {
	for index, group := range []*int64{&u.Soldiers, &u.Tanks, &u.Cruisers} {
		weight := []float64{1, 5, 8}[index]
		for *group > 0 && points > 0 {
			if points >= weight || float64(draw(seed, 10000)) < points/weight*10000 {
				*group--
			}
			points = math.Max(0, points-weight)
		}
	}
	return points
}

type force struct {
	ID, Owner, Controller int64
	Units, Ready          units
	Level                 int
	General, Short        bool
}

func (g turn) forces(province int) ([]force, error) {
	rows, err := g.tx.Query(g.ctx, `WITH f AS (
 SELECT 0::bigint AS id,country_id AS owner,country_id AS controller,ARRAY[soldiers,tanks,cruisers] AS units,moved FROM provinces WHERE id=$1 AND country_id IS NOT NULL
 UNION ALL SELECT id,owner,controller,units,CASE WHEN moved_at=$2 THEN units ELSE '{0,0,0}' END FROM groups_abroad WHERE province=$1)
 SELECT f.id,owner,controller,units,moved,military,coalesce((report->>'shortage')::bool,false),EXISTS(SELECT FROM members WHERE country_id=controller AND role='general' AND active_at>$3)
 FROM f JOIN countries c ON c.id=controller ORDER BY f.id`, province, g.out.Tick, g.now.Add(-24*time.Hour))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (force, error) {
		var f force
		var all, moved []int64
		err := row.Scan(&f.ID, &f.Owner, &f.Controller, &all, &moved, &f.Level, &f.Short, &f.General)
		if err == nil {
			f.Units = fromArray(all)
			f.Ready = f.Units.sub(fromArray(moved))
		}
		return f, err
	})
}
func (g turn) writeForce(p int, f force) error {
	if f.ID == 0 {
		moved := f.Units.sub(f.Ready)
		return g.exec("UPDATE provinces SET soldiers=$2,tanks=$3,cruisers=$4,moved=$5 WHERE id=$1", p, f.Units.Soldiers, f.Units.Tanks, f.Units.Cruisers, []int64{max(0, moved.Soldiers), max(0, moved.Tanks), max(0, moved.Cruisers)})
	}
	if f.Units.count() == 0 {
		return g.exec("DELETE FROM groups_abroad WHERE id=$1", f.ID)
	}
	return g.exec("UPDATE groups_abroad SET units=$2 WHERE id=$1", f.ID, f.Units.array())
}
func (g turn) fits(p int, u units) error {
	var ok bool
	err := g.row(`SELECT soldiers+coalesce((SELECT sum(units[1]) FROM groups_abroad WHERE province=$1),0)+coalesce((SELECT quantity FROM recruits WHERE province=$1 AND unit='soldier'),0)+$2<=20
 AND tanks+coalesce((SELECT sum(units[2]) FROM groups_abroad WHERE province=$1),0)+coalesce((SELECT quantity FROM recruits WHERE province=$1 AND unit='tank'),0)+$3<=3
 AND cruisers+coalesce((SELECT sum(units[3]) FROM groups_abroad WHERE province=$1),0)+coalesce((SELECT quantity FROM recruits WHERE province=$1 AND unit='cruiser'),0)+$4<=2
 AND ($4=0 OR 'port'=ANY(buildings)) AND radiation=0 FROM provinces WHERE id=$1`, p, u.Soldiers, u.Tanks, u.Cruisers).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return conflict("В провинции нет места или подходящего порта.")
	}
	return nil
}
func (g turn) recall() error {
	rows, err := g.tx.Query(g.ctx, `DELETE FROM groups_abroad f USING provinces p WHERE p.id=f.province AND
 (return_at<=$1 OR (f.owner<>controller AND NOT allied(f.owner,controller)) OR (controller IS DISTINCT FROM p.country_id AND NOT coalesce(allied(controller,p.country_id),false)) OR (units[3]>0 AND NOT 'port'=ANY(p.buildings))) RETURNING f.id,f.owner,f.province,units`, g.out.Tick)
	if err != nil {
		return err
	}
	type party struct {
		id, owner int64
		p         int
		u         []int64
	}
	groups, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (party, error) {
		var f party
		err := row.Scan(&f.id, &f.owner, &f.p, &f.u)
		return f, err
	})
	if err != nil {
		return err
	}
	slices.SortFunc(groups, func(a, b party) int { return int(a.id - b.id) })
	for _, f := range groups {
		if err := g.retreat(f.owner, f.p, fromArray(f.u)); err != nil {
			return err
		}
	}
	return nil
}
func (g turn) retreat(id int64, from int, u units) error {
	rows, err := g.tx.Query(g.ctx, "SELECT id FROM provinces WHERE country_id=$1 AND radiation=0 AND id<>$2 ORDER BY id", id, from)
	if err != nil {
		return err
	}
	lands, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil {
		return err
	}
	if g.s != nil {
		rmMap := g.s.roomMap(g.ctx)
		center := rmMap.Provinces[from-1].Center
		dist := func(p int) float64 { q := rmMap.Provinces[p-1].Center; return math.Hypot(q.X-center.X, q.Y-center.Y) }
		slices.SortStableFunc(lands, func(a, b int) int {
			if dist(a) < dist(b) {
				return -1
			}
			if dist(a) > dist(b) {
				return 1
			}
			return 0
		})
	}
	lands = append(lands, from)
	for _, p := range lands {
		var home bool
		if err := g.row("SELECT country_id IS NOT DISTINCT FROM $1 FROM provinces WHERE id=$2", id, p).Scan(&home); err != nil {
			return err
		}
		if !home {
			continue
		}
		for _, one := range []units{{Soldiers: 1}, {Tanks: 1}, {Cruisers: 1}} {
			for u.contains(one) {
				if err := g.fits(p, one); err != nil {
					if _, ok := err.(problem); ok {
						break
					}
					return err
				}
				if err := g.addHome(p, one); err != nil {
					return err
				}
				u = u.sub(one)
			}
		}
		if u.count() == 0 {
			break
		}
	}
	return nil
}
func (g turn) addHome(p int, u units) error {
	return g.exec(`UPDATE provinces SET soldiers=soldiers+$2,tanks=tanks+$3,cruisers=cruisers+$4,moved=ARRAY[moved[1]+$2,moved[2]+$3,moved[3]+$4] WHERE id=$1`, p, u.Soldiers, u.Tanks, u.Cruisers)
}

// Resolve loss of a facility immediately, before it can be rebuilt in the same day.
func (g turn) checkFacilities() error {
	for _, u := range roster {
		if err := g.exec(`DELETE FROM recruits r USING provinces p WHERE p.id=r.province AND r.unit=$1 AND (p.country_id IS DISTINCT FROM r.country_id OR p.radiation>0 OR NOT $2=ANY(p.buildings))`, u.key, u.site); err != nil {
			return err
		}
	}
	rows, err := g.tx.Query(g.ctx, "SELECT id,country_id,cruisers FROM provinces WHERE cruisers>0 AND NOT 'port'=ANY(buildings) ORDER BY id")
	if err != nil {
		return err
	}
	type fleet struct {
		Province int
		Owner, N int64
	}
	fleets, err := pgx.CollectRows(rows, pgx.RowToStructByPos[fleet])
	if err != nil {
		return err
	}
	for _, f := range fleets {
		if err := g.exec("UPDATE provinces SET cruisers=0,moved[3]=0 WHERE id=$1", f.Province); err != nil {
			return err
		}
		if err := g.retreat(f.Owner, f.Province, units{Cruisers: f.N}); err != nil {
			return err
		}
	}
	if err := g.expireContracts(); err != nil {
		return err
	}
	return g.recall()
}
