package server

import (
	"fmt"
	"github.com/jackc/pgx/v5"
	"slices"
)

type march struct {
	FromID, ToID int
	Action       string
	Units        units
	GroupID      int64
}

func (g turn) military() error {
	if !g.can("general") {
		return forbidden
	}
	if g.cmd.Action == "revolt" {
		return g.revolt()
	}
	var in march
	kind := ""
	if g.cmd.Action == "strike" {
		var a struct {
			FromID, ToID int
			Kind         string
		}
		if !decode(g.cmd.Body, &a) || a.Kind == "" {
			return invalid
		}
		in.FromID, in.ToID, kind = a.FromID, a.ToID, a.Kind
	} else if !decode(g.cmd.Body, &in) || !in.Units.valid() || in.Action != "move" && in.Action != "assault" && in.Action != "naval" {
		return invalid
	}
	if in.FromID == in.ToID || in.FromID < 1 || in.ToID < 1 {
		return invalid
	}
	var source, target int64
	var pass, near, friend, war, nap, ports bool
	if err := g.row(`SELECT a.country_id,b.country_id,EXISTS(SELECT FROM neighbors WHERE src=a.id AND dst=b.id AND (NOT river OR bridge OR (SELECT event='winter' FROM world))),EXISTS(SELECT FROM neighbors WHERE src=a.id AND dst=b.id),
 allied(b.country_id,$3),pact(b.country_id,$3,'war'),pact(b.country_id,$3,'nap'),'port'=ANY(a.buildings) AND 'port'=ANY(b.buildings)
 FROM provinces a JOIN provinces b ON b.id=$2 WHERE a.id=$1 AND a.country_id IS NOT NULL AND b.country_id IS NOT NULL AND a.radiation+b.radiation=0 AND (a.country_id=$3 OR allied(a.country_id,$3))`, in.FromID, in.ToID, g.id).Scan(&source, &target, &pass, &near, &friend, &war, &nap, &ports); err != nil {
		return err
	}
	sea := ports && in.Units.Cruisers > 0 && in.Units.Soldiers+in.Units.Tanks == 0
	amphibious := ports && in.Units.Cruisers > 0 && in.Units.Tanks == 0 && in.Units.Soldiers > 0 && in.Units.Soldiers <= in.Units.Cruisers*4
	if in.Action == "naval" && !sea {
		return conflict("Для морского боя нужны крейсеры и два действующих порта.")
	}
	if !near && !sea && !amphibious {
		return conflict("Провинции не граничат (для морского десанта нужны порты и до 4 пехотинцев на крейсер).")
	}
	if in.Action == "move" {
		if target != g.id && !friend {
			return forbidden
		}
		if err := g.fits(in.ToID, in.Units); err != nil {
			return err
		}
	} else if !war || nap || friend || source != g.id || target == g.id {
		return conflict("Нужно объявить войну. Проверьте пакты и границы.")
	}
	defenders, err := g.forces(in.ToID)
	if err != nil {
		return err
	}
	if kind != "" {
		return g.strike(in.ToID, target, kind, defenders)
	}
	if !pass && !amphibious && in.Units.Soldiers+in.Units.Tanks > 0 {
		return conflict("На реке нужен мост.")
	}
	if in.Units.Cruisers > 0 && !amphibious && (g.s.land(g.ctx, in.ToID).Terrain != "coast" || g.s.land(g.ctx, in.FromID).Terrain != "coast" || in.Action == "assault") {
		return conflict("Крейсеру нужен переход между портами (для десанта — с пехотой до 4 на крейсер).")
	}
	groups, err := g.forces(in.FromID)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(groups, func(f force) bool { return f.ID == in.GroupID && f.Controller == g.id })
	if index < 0 {
		return forbidden
	}
	f := groups[index]
	if f.Short && (in.Units.Tanks+in.Units.Cruisers) > 0 {
		return conflict("Не хватает промышленности для техники.")
	}
	if f.ID == 0 {
		var reserved units
		if err := g.row(`SELECT coalesce(sum((terms->'units'->>'soldiers')::int),0),coalesce(sum((terms->'units'->>'tanks')::int),0),coalesce(sum((terms->'units'->>'cruisers')::int),0) FROM contracts WHERE author=$1 AND (terms->>'provinceId')::int=$2`, g.id, in.FromID).Scan(&reserved.Soldiers, &reserved.Tanks, &reserved.Cruisers); err != nil {
			return err
		}
		if !f.Ready.contains(in.Units.add(reserved)) {
			return conflict("Часть гарнизона уже действовала или зарезервирована.")
		}
	}
	if !f.Ready.contains(in.Units) {
		return conflict("Отряд уже действовал или недостаточен.")
	}
	var until *int64
	if f.ID > 0 {
		if err := g.row("SELECT return_at FROM groups_abroad WHERE id=$1", f.ID).Scan(&until); err != nil {
			return err
		}
	}
	f.Units = f.Units.sub(in.Units)
	f.Ready = f.Ready.sub(in.Units)
	if err := g.writeForce(in.FromID, f); err != nil {
		return err
	}
	if in.Action == "naval" {
		if f.Owner == target || f.Owner != g.id && g.protectedOwner(f.Owner, target) {
			return forbidden
		}
		return g.naval(in, f, target, defenders, until)
	}
	destination := in.ToID
	if in.Action == "assault" {
		if f.Owner == target || f.Owner != g.id && g.protectedOwner(f.Owner, target) {
			return forbidden
		}
		var attackerName, defenderName string
		_ = g.row("SELECT name FROM countries WHERE id=$1", g.id).Scan(&attackerName)
		_ = g.row("SELECT name FROM countries WHERE id=$1", target).Scan(&defenderName)
		provName := fmt.Sprintf("земля №%d", in.ToID)
		rmMap := g.s.roomMap(g.ctx)
		if in.ToID >= 1 && in.ToID <= len(rmMap.Provinces) {
			provName = rmMap.Provinces[in.ToID-1].Name
		}
		var strength float64
		for _, d := range defenders {
			v := d.Units.power(d.Level, d.Short)
			if d.General {
				v *= 1.15
			}
			strength += v
		}
		if g.s.land(g.ctx, in.ToID).Terrain == "hills" {
			strength *= 1.25
		}
		// Amphibious landing adds coastal bombardment support from accompanying cruisers (4 power each).
		attack := in.Units.power(f.Level, f.Short)
		if amphibious {
			attack = units{Soldiers: in.Units.Soldiers}.power(f.Level, f.Short) + float64(in.Units.Cruisers)*4
		}
		sent := in.Units
		if attack <= strength {
			if err := g.damage(in.ToID, defenders, attack*0.55); err != nil {
				return err
			}
			// Smooth retreat losses: close battle preserves up to ~65%, lopsided assault loses up to ~63%.
			ratio := 0.2
			if strength > 0 {
				ratio = max(0.2, min(1.0, attack/strength))
			}
			keep := 0.30 + 0.35*ratio
			in.Units.Soldiers = int64(float64(in.Units.Soldiers) * keep)
			in.Units.Tanks = int64(float64(in.Units.Tanks) * keep)
			in.Units.Cruisers = int64(float64(in.Units.Cruisers) * keep)
			destination = in.FromID
			summary := fmt.Sprintf("Бой за %s (№%d): %s (сила %.1f) отбита %s (защита %.1f). Выжило %d/%d отрядов.", provName, in.ToID, attackerName, attack, defenderName, strength, in.Units.count(), sent.count())
			if err := g.alert(target, summary); err != nil {
				return err
			}
			if err := g.note(g.id, summary); err != nil {
				return err
			}
			if err := g.note(0, summary); err != nil {
				return err
			}
		} else {
			in.Units.damage(strength*.65, g.seed("loss"))
			if err := g.damage(in.ToID, defenders, 10000); err != nil {
				return err
			}
			if in.Units.count() == 0 {
				summary := fmt.Sprintf("Бой за %s (№%d): силы %s и %s взаимно уничтожены, земля сохранила владельца.", provName, in.ToID, attackerName, defenderName)
				_ = g.note(0, summary)
				return g.note(g.id, summary)
			}
			if amphibious && in.Units.Soldiers == 0 {
				destination = in.FromID
				summary := fmt.Sprintf("Десант на %s (№%d): пехота %s погибла при высадке, крейсеры вернулись в порт.", provName, in.ToID, attackerName)
				_ = g.note(0, summary)
				if err := g.note(g.id, summary); err != nil {
					return err
				}
				if in.Units.count() > 0 {
					if source == g.id && f.Owner == g.id {
						return g.addHome(destination, in.Units)
					}
					return g.exec("INSERT INTO groups_abroad(owner,controller,province,units,moved_at,return_at) VALUES($1,$2,$3,$4,$5,$6)", f.Owner, g.id, destination, in.Units.array(), g.out.Tick, until)
				}
				return nil
			}
			if err := g.capture(in.ToID, target, true); err != nil {
				return err
			}
			kindLabel := "Штурм"
			if amphibious {
				kindLabel = "Морской десант"
			}
			summary := fmt.Sprintf("%s %s (№%d): %s (сила %.1f) захватила землю у %s (защита %.1f). Уцелело %d/%d.", kindLabel, provName, in.ToID, attackerName, attack, defenderName, strength, in.Units.count(), sent.count())
			_ = g.note(0, summary)
			_ = g.note(g.id, summary)
			target = g.id
		}
	}
	if in.Units.count() == 0 {
		return nil
	}
	if (destination == in.FromID && source == g.id || destination == in.ToID && target == g.id) && f.Owner == g.id {
		return g.addHome(destination, in.Units)
	}
	return g.exec("INSERT INTO groups_abroad(owner,controller,province,units,moved_at,return_at) VALUES($1,$2,$3,$4,$5,$6)", f.Owner, g.id, destination, in.Units.array(), g.out.Tick, until)
}
func (g turn) seed(label string) string {
	return fmt.Sprintf("%s/%d/%d/%x", label, g.out.Tick, g.id, g.cmd.Revision)
}
func (g turn) damage(p int, forces []force, points float64) error {
	for i := range forces {
		d := &forces[i]
		points = d.Units.damage(points, g.seed(fmt.Sprint("def", d.ID)))
		if err := g.writeForce(p, *d); err != nil {
			return err
		}
		if points <= 0 {
			break
		}
	}
	return g.expireContracts()
}
func (g turn) strike(p int, target int64, kind string, defenders []force) error {
	tech, err := advancement(g.ctx, g.tx, g.id)
	if err != nil {
		return err
	}
	var buildings []string
	if err := g.row("SELECT buildings FROM provinces WHERE id=$1", p).Scan(&buildings); err != nil {
		return err
	}
	var damage float64
	var chance int
	switch kind {
	case "drone":
		if tech.Economy < 3 {
			return forbidden
		}
		damage, chance = 2.5, 60
		err = g.spend(12000, 0, 1500)
	case "bomb":
		if tech.Military < 4 {
			return forbidden
		}
		damage, chance = 6, 40
		err = g.spend(25000, 0, 3500)
		if len(defenders) > 0 && defenders[0].Level >= 3 {
			damage *= .8
		}
	case "strategic":
		if tech.Military < 4 {
			return forbidden
		}
		damage = 10000
		err = g.spend(200000, 0, 30000)
	default:
		return invalid
	}
	if err != nil {
		return err
	}
	if chance > 0 && len(defenders) > 0 && !defenders[0].Short && slices.Contains(buildings, "air_defense") && draw(g.seed("shield"), 100) < chance {
		if err := g.note(g.id, "Удар перехвачен."); err != nil {
			return err
		}
		return g.alert(target, fmt.Sprintf("Перехвачен удар по земле №%d.", p))
	}
	if err := g.damage(p, defenders, damage); err != nil {
		return err
	}
	if kind == "bomb" {
		if len(buildings) > 0 && draw(g.seed("building"), 100) < 40 {
			n := draw(g.seed("pick"), len(buildings))
			buildings = slices.Delete(buildings, n, n+1)
		}
		if draw(g.seed("bridge"), 100) < 35 {
			if err := g.exec(`UPDATE frontiers SET bridge=false WHERE (a,b)=(SELECT a,b FROM frontiers WHERE $1 IN(a,b) AND bridge ORDER BY a,b LIMIT 1)`, p); err != nil {
				return err
			}
		}
	}
	if kind == "strategic" {
		for i := len(buildings) * 4 / 5; i > 0; i-- {
			n := draw(g.seed(fmt.Sprint("building", i)), len(buildings))
			buildings = slices.Delete(buildings, n, n+1)
		}
		if err := g.exec("UPDATE provinces SET radiation=$1,population=0,growth=0 WHERE id=$2", g.out.Tick+6, p); err != nil {
			return err
		}
		if err := g.exec("DELETE FROM recruits WHERE province=$1", p); err != nil {
			return err
		}
	}
	if err := g.exec("UPDATE provinces SET buildings=$2 WHERE id=$1", p, buildings); err != nil {
		return err
	}
	if err := g.checkFacilities(); err != nil {
		return err
	}
	return g.alert(target, fmt.Sprintf("Удар по земле №%d. Проверьте гарнизон и постройки.", p))
}
func (g turn) revolt() error {
	var in struct{ ProvinceID int }
	if g.role != "owner" || !decode(g.cmd.Body, &in) {
		return forbidden
	}
	p := in.ProvinceID
	var former int64
	if err := g.row(`SELECT p.country_id FROM provinces p JOIN countries c ON c.id=$2 WHERE p.id=$1 AND c.underground AND c.resistance=8 AND radiation=0 AND p.country_id IS NOT NULL AND NOT pact(c.id,p.country_id,'nap') AND EXISTS(SELECT FROM events WHERE province=p.id AND source=c.id AND kind='capture') AND NOT EXISTS(SELECT FROM colonies WHERE target=p.id)
 AND soldiers+tanks+cruisers+coalesce((SELECT sum(units[1]+units[2]+units[3]) FROM groups_abroad WHERE province=p.id),0)<=2`, p, g.id).Scan(&former); err != nil {
		return err
	}
	defenders, err := g.forces(p)
	if err != nil {
		return err
	}
	if err := g.capture(p, former, false); err != nil {
		return err
	}
	if err := g.exec("UPDATE countries SET underground=false,resistance=0,capital_id=$2,happiness=5000 WHERE id=$1", g.id, p); err != nil {
		return err
	}
	if err := g.exec("UPDATE provinces SET soldiers=3,moved='{3,0,0}' WHERE id=$1", p); err != nil {
		return err
	}
	for _, f := range defenders {
		if err := g.retreat(f.Owner, p, f.Units); err != nil {
			return err
		}
	}
	return nil
}
func (g turn) capture(p int, loser int64, loot bool) error {
	var capital bool
	var tech int
	if err := g.row("SELECT capital_id=$2,state_level FROM countries WHERE id=$1", loser, p).Scan(&capital, &tech); err != nil {
		return err
	}
	if err := g.alert(loser, fmt.Sprintf("Потеряна провинция №%d.", p)); err != nil {
		return err
	}
	if err := g.exec("DELETE FROM groups_abroad WHERE province=$1", p); err != nil {
		return err
	}
	if err := g.exec("DELETE FROM recruits WHERE province=$1", p); err != nil {
		return err
	}
	if err := g.exec("DELETE FROM colonies WHERE origin=$1", p); err != nil {
		return err
	}
	if loot {
		var buildings []string
		if err := g.row("SELECT buildings FROM provinces WHERE id=$1", p).Scan(&buildings); err != nil {
			return err
		}
		kept := []string{}
		for i, b := range buildings {
			if draw(g.seed(fmt.Sprintf("ruin/%d", i)), 100) >= 20 {
				kept = append(kept, b)
			}
		}
		if err := g.exec("UPDATE provinces SET buildings=$2 WHERE id=$1", p, kept); err != nil {
			return err
		}
	}
	if err := g.exec("UPDATE provinces SET country_id=$1,soldiers=0,tanks=0,cruisers=0,moved='{0,0,0}' WHERE id=$2", g.id, p); err != nil {
		return err
	}
	if err := g.note(g.id, fmt.Sprintf("Провинция №%d вошла в состав страны.", p)); err != nil {
		return err
	}
	if !capital {
		return nil
	}
	if err := g.releaseTreasury(loser); err != nil {
		return err
	}
	if loot {
		if err := g.exec("SELECT set_config('game.reason','conquest',true)"); err != nil {
			return err
		}
		var gold, food int64
		if err := g.row(`SELECT CASE WHEN x.quarantine+y.quarantine=0 AND NOT EXISTS(SELECT FROM events WHERE kind='loot' AND $1 IN(source,target) AND $2 IN(source,target) AND tick>$3::bigint-8) THEN least(x.gold*4/10,30000) ELSE 0 END,
 CASE WHEN x.quarantine+y.quarantine=0 AND NOT EXISTS(SELECT FROM events WHERE kind='loot' AND $1 IN(source,target) AND $2 IN(source,target) AND tick>$3::bigint-8) THEN x.food*4/10 ELSE 0 END FROM countries x JOIN countries y ON y.id=$2 WHERE x.id=$1`, loser, g.id, g.out.Tick).Scan(&gold, &food); err != nil {
			return err
		}
		if err := change(g.ctx, g.tx, loser, -gold, -food, 0); err != nil {
			return err
		}
		if err := change(g.ctx, g.tx, g.id, gold, food, 0); err != nil {
			return err
		}
		if err := g.exec("UPDATE countries SET happiness=greatest(0,happiness-1500) WHERE id=$1", loser); err != nil {
			return err
		}
		if err := g.exec("INSERT INTO events(kind,source,target,province,gold,food) VALUES('loot',$1,$2,$3,$4,$5)", loser, g.id, p, gold, food); err != nil {
			return err
		}
	}
	var next int
	if err := g.row("SELECT coalesce((SELECT id FROM provinces WHERE country_id=$1 ORDER BY radiation>0,population DESC,id LIMIT 1),0)", loser).Scan(&next); err != nil {
		return err
	}
	if next > 0 {
		return g.exec("UPDATE countries SET capital_id=$2 WHERE id=$1", loser, next)
	}
	if tech < 4 {
		return removeCountry(g.ctx, g.tx, loser)
	}
	if err := g.detach(loser); err != nil {
		return err
	}
	return g.exec("UPDATE countries SET underground=true,hunger_days=0,idle_days=0,capital_id=NULL,resistance=0,recruiting=false WHERE id=$1", loser)
}
func (g turn) releaseTreasury(id int64) error {
	if err := g.cancelBetween(id, 0); err != nil {
		return err
	}
	rows, err := g.tx.Query(g.ctx, "SELECT id FROM market_orders WHERE country_id=$1 AND status='open' ORDER BY id", id)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, order := range ids {
		if err := refund(g.ctx, g.tx, order, id, "cancelled"); err != nil {
			return err
		}
	}
	return nil
}
func (g turn) detach(id int64) error {
	if err := g.releaseTreasury(id); err != nil {
		return err
	}
	if err := g.leaveAlliance(id); err != nil {
		return err
	}
	for _, q := range []string{"DELETE FROM ally_invites WHERE target=$1", "DELETE FROM invites WHERE country_id=$1", "DELETE FROM applications WHERE country_id=$1", "DELETE FROM colonies WHERE country_id=$1", "DELETE FROM focuses WHERE country_id=$1", "DELETE FROM recruits WHERE country_id=$1", "DELETE FROM pacts WHERE $1 IN(a,b)", "DELETE FROM groups_abroad WHERE $1 IN(owner,controller)"} {
		if err := g.exec(q, id); err != nil {
			return err
		}
	}
	return nil
}

// A lease cannot circumvent a treaty signed by the owner.
func (g turn) protectedOwner(owner, target int64) bool {
	var protected bool
	err := g.row("SELECT pact($1,$2,'nap') OR allied($1,$2)", owner, target).Scan(&protected)
	return err != nil || protected
}

// Sea orders resolve only between fleets. A port does not change hands.
func (g turn) naval(in march, f force, target int64, defenders []force, until *int64) error {
	var defense float64
	var ships int64
	for _, d := range defenders {
		ships += d.Units.Cruisers
		if !d.Short {
			power := float64(d.Units.Cruisers * 8)
			if d.General {
				power *= 1.15
			}
			defense += power
		}
	}
	if ships == 0 {
		return conflict("В порту нет флота.")
	}
	u := in.Units
	attack := u.power(f.Level, f.Short)
	points := attack * .5
	if attack > defense {
		points = float64(ships * 8)
		u.damage(defense*.65, g.seed("sea"))
	} else {
		u.Cruisers = u.Cruisers * 3 / 10
	}
	for _, d := range defenders {
		if d.Units.Cruisers == 0 || points <= 0 {
			continue
		}
		pool := units{Cruisers: d.Units.Cruisers}
		points = pool.damage(points, g.seed(fmt.Sprint("sea/", d.ID)))
		d.Units.Cruisers = pool.Cruisers
		if err := g.writeForce(in.ToID, d); err != nil {
			return err
		}
	}
	if err := g.expireContracts(); err != nil {
		return err
	}
	if err := g.alert(target, fmt.Sprintf("Морской бой у порта №%d.", in.ToID)); err != nil {
		return err
	}
	if err := g.note(g.id, fmt.Sprintf("Из морского боя вернулось крейсеров — %d.", u.Cruisers)); err != nil {
		return err
	}
	if u.Cruisers == 0 {
		return nil
	}
	if f.ID == 0 {
		return g.addHome(in.FromID, u)
	}
	return g.exec("INSERT INTO groups_abroad(owner,controller,province,units,moved_at,return_at) VALUES($1,$2,$3,$4,$5,$6)", f.Owner, g.id, in.FromID, u.array(), g.out.Tick, until)
}
