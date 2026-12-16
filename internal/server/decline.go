package server

import (
	"fmt"
	"github.com/jackc/pgx/v5"
	"hegemony/internal/domain"
)

func (g turn) loseBuilding(id int64, seed string) (bool, error) {
	tag, err := g.tx.Exec(g.ctx, `WITH loss AS (
   SELECT id,pos FROM provinces CROSS JOIN LATERAL generate_subscripts(buildings,1) pos
   WHERE country_id=$1 AND radiation=0 ORDER BY md5($2||'/'||id||'/'||pos) LIMIT 1)
   UPDATE provinces p SET buildings=buildings[:pos-1]||buildings[pos+1:] FROM loss WHERE p.id=loss.id`, id, seed)
	return tag.RowsAffected() > 0, err
}

func (g turn) decline(c *domain.Country) error {
	days := max(c.HungerDays, c.IdleDays)
	if days >= 7 {
		lost, err := g.loseBuilding(c.ID, fmt.Sprint("decline/", g.out.Tick))
		if err != nil {
			return err
		}
		c.Report.BuildingLost = lost
	}
	switch days {
	case 1, 4, 7, 9:
		reason := "Голод"
		if c.IdleDays > c.HungerDays {
			reason = "Запустение"
		}
		return g.note(c.ID, fmt.Sprintf("%s, день %d. С 4-го дня страна теряет жителей, с 7-го — постройки. С 10-го дня без жителей столица станет руинами.", reason, days))
	}
	return nil
}

func (g turn) resolveRuins() error {
	if err := g.exec(`WITH gone AS (DELETE FROM ruins WHERE expires<=$1 RETURNING *)
 INSERT INTO events(kind,source,province) SELECT 'ruin_expired',former_id,province FROM gone`, g.out.Tick); err != nil {
		return err
	}
	rows, err := g.tx.Query(g.ctx, `SELECT id,capital_id,name,CASE WHEN idle_days>hunger_days THEN 'abandoned' ELSE 'hunger' END AS cause
 FROM countries c WHERE archived_at IS NULL AND NOT underground AND greatest(hunger_days,idle_days)>=10
 AND EXISTS(SELECT FROM provinces WHERE country_id=c.id AND radiation=0)
 AND NOT EXISTS(SELECT FROM provinces WHERE country_id=c.id AND population>0) ORDER BY id`)
	if err != nil {
		return err
	}
	type fallen struct {
		ID          int64
		Capital     int
		Name, Cause string
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[fallen])
	if err != nil {
		return err
	}
	for _, f := range list {
		if err := g.archiveCountry(f.ID, f.Cause); err != nil {
			return err
		}
		if err := g.exec(`INSERT INTO ruins(province,former_id,since,expires) VALUES($1,$2,$3,$3::bigint+15)`, f.Capital, f.ID, g.out.Tick); err != nil {
			return err
		}
		if err := g.exec("INSERT INTO events(kind,source,province) VALUES('ruin',$1,$2)", f.ID, f.Capital); err != nil {
			return err
		}
		if err := g.note(0, fmt.Sprintf("Страна «%s» опустела. На месте столицы остались руины в провинции №%d.", f.Name, f.Capital)); err != nil {
			return err
		}
		if err := g.exec("SELECT set_config('game.reason','tick',true)"); err != nil {
			return err
		}
	}
	return nil
}

func (g turn) restore() error {
	if !g.can("general") {
		return forbidden
	}
	var in struct{ FormerID int64 }
	if !decode(g.cmd.Body, &in) || in.FormerID <= 0 {
		return invalid
	}
	if err := g.require(`UPDATE provinces SET country_id=$2,population=12 WHERE id=$1 AND country_id IS NULL AND radiation=0
 AND EXISTS(SELECT FROM neighbors JOIN provinces p ON p.id=src WHERE dst=$1 AND p.country_id=$2 AND p.radiation=0
 AND (NOT river OR bridge OR (SELECT event='winter' FROM world)))`, g.cmd.Province, g.id); err != nil {
		return err
	}
	return g.claimRuin(g.cmd.Province, in.FormerID)
}

func (g turn) claimRuin(province int, former int64) error {
	if err := g.require("DELETE FROM ruins WHERE province=$1 AND former_id=$2 AND expires>$3", province, former, g.out.Tick); err != nil {
		return err
	}
	if err := g.exec("SELECT set_config('game.reason','restore',true)"); err != nil {
		return err
	}
	if err := g.spend(20000, 0, 0); err != nil {
		return err
	}
	return g.exec("INSERT INTO events(kind,source,target,province) VALUES('restored',$1,$2,$3)", former, g.id, province)
}
