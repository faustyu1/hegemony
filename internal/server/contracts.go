package server

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
)

type asset struct {
	Resource string `json:"resource"`
	Amount   int64  `json:"amount"`
}

func (a asset) value() int64 {
	if a.Amount < 1 || a.Amount > 30000 {
		return 0
	}
	switch a.Resource {
	case "gold", "food":
		return a.Amount
	case "industry":
		return a.Amount * 3
	}
	return 0
}
func (a asset) transfer(ctx context.Context, tx pgx.Tx, id, sign int64) error {
	n := a.Amount * sign
	switch a.Resource {
	case "gold":
		return change(ctx, tx, id, n, 0, 0)
	case "food":
		return change(ctx, tx, id, 0, n, 0)
	case "industry":
		return change(ctx, tx, id, 0, 0, n)
	}
	return invalid
}

type agreement struct {
	CountryID int64  `json:"countryId"`
	Give      *asset `json:"give,omitempty"`
	Receive   *asset `json:"receive,omitempty"`
	Province  int    `json:"provinceId,omitempty"`
	Units     *units `json:"units,omitempty"`
	Ticks     int64  `json:"ticks,omitempty"`
	Gold      int64  `json:"gold,omitempty"`
}

func (g turn) exchange() error {
	if !g.can("minister_economy") && g.role != "minister_foreign" {
		return forbidden
	}
	if g.cmd.Action == "contract" {
		var a agreement
		if !decode(g.cmd.Body, &a) || a.CountryID <= 0 || a.CountryID == g.id {
			return invalid
		}
		var value int64
		if a.Units == nil {
			if a.Give == nil || a.Receive == nil || a.Gold != 0 || a.Province != 0 || a.Ticks != 0 || a.Give.Resource == a.Receive.Resource {
				return invalid
			}
			value = a.Give.value()
			if value == 0 || value != a.Receive.value() {
				return conflict("Стоимость обеих частей должна совпадать по курсу биржи.")
			}
			if err := a.Give.transfer(g.ctx, g.tx, g.id, -1); err != nil {
				return err
			}
		} else {
			if a.Give != nil || a.Receive != nil || !a.Units.valid() || a.Ticks < 1 || a.Ticks > 8 || a.Province < 1 {
				return invalid
			}
			value = (a.Units.Soldiers*400 + a.Units.Tanks*2500 + a.Units.Cruisers*4000) * a.Ticks
			if a.Gold != value {
				return conflict("Плата за аренду составляет 10% цены найма за день.")
			}
			var ok bool
			if err := g.row(`SELECT allied($1,$2) AND NOT EXISTS(SELECT FROM contracts WHERE author=$1 AND terms->>'provinceId'=$3) FROM provinces WHERE id=$4 AND country_id=$1 AND radiation=0 AND soldiers-moved[1]>=$5 AND tanks-moved[2]>=$6 AND cruisers-moved[3]>=$7`, g.id, a.CountryID, fmt.Sprint(a.Province), a.Province, a.Units.Soldiers, a.Units.Tanks, a.Units.Cruisers).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return conflict("Нужен союзник и свободный отряд.")
			}
		}
		if value > 30000 {
			return conflict("Лимит оборота за восемь дней — 300 золота.")
		}
		if err := g.row(`INSERT INTO contracts(author,target,terms,expires,value)
 SELECT x.id,y.id,$3,$4::bigint+8,$5 FROM countries x JOIN countries y ON y.id=$2 WHERE x.id=$1 AND x.quarantine+y.quarantine=0 AND NOT pact(x.id,y.id,'war') AND y.archived_at IS NULL AND NOT y.underground AND turnover(x.id,$4)+$5<=30000 AND (SELECT count(*) FROM contracts WHERE author=$1)<5 RETURNING id`, g.id, a.CountryID, a, g.out.Tick, value).Scan(&g.out.ID); err != nil {
			return err
		}
		return g.note(a.CountryID, "Вам предложен договор на бирже.")
	}
	var in struct{ Action string }
	if !decode(g.cmd.Body, &in) {
		return invalid
	}
	var author, value int64
	var a agreement
	if err := g.row("DELETE FROM contracts WHERE id=$1 AND $2 IN(author,target) RETURNING author,terms,value", g.cmd.Province, g.id).Scan(&author, &a, &value); err != nil {
		return err
	}
	if err := g.exec("SELECT set_config('game.reason','settlement',true)"); err != nil {
		return err
	}
	if (in.Action == "cancel" && author == g.id) || (in.Action == "reject" && a.CountryID == g.id) {
		if err := g.exec("SELECT set_config('game.reason','refund',true)"); err != nil {
			return err
		}
		if a.Give != nil {
			return a.Give.transfer(g.ctx, g.tx, author, 1)
		}
		return nil
	}
	if in.Action != "accept" || a.CountryID != g.id {
		return forbidden
	}
	var ok bool
	if err := g.row(`SELECT a.quarantine+b.quarantine=0 AND NOT pact(a.id,b.id,'war') AND turnover(b.id,$3)+$4<=30000 FROM countries a JOIN countries b ON b.id=$2 WHERE a.id=$1 AND a.archived_at IS NULL AND NOT a.underground`, author, g.id, g.out.Tick, value).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return conflict("Договор нарушает карантин, условия мира или лимит оборота.")
	}
	payer, payee := g.id, author
	kind := "trade"
	fee := (value*5 + 99) / 100
	if a.Units != nil {
		kind = "lease"
		u := a.Units
		if err := g.require(`UPDATE provinces SET soldiers=soldiers-$3,tanks=tanks-$4,cruisers=cruisers-$5 WHERE id=$1 AND country_id=$2 AND soldiers-moved[1]>=$3 AND tanks-moved[2]>=$4 AND cruisers-moved[3]>=$5 AND allied($2,$6)`, a.Province, author, u.Soldiers, u.Tanks, u.Cruisers, g.id); err != nil {
			return err
		}
		if err := g.exec("INSERT INTO groups_abroad(owner,controller,province,units,moved_at,return_at) VALUES($1,$2,$3,$4,-1,$5)", author, g.id, a.Province, u.array(), g.out.Tick+a.Ticks); err != nil {
			return err
		}
		if err := g.spend(value, 0, 0); err != nil {
			return err
		}
		if err := change(g.ctx, g.tx, author, value-fee, 0, 0); err != nil {
			return err
		}
	} else {
		if err := a.Receive.transfer(g.ctx, g.tx, g.id, -1); err != nil {
			return err
		}
		if a.Give.Resource == "gold" {
			payer, payee = author, g.id
			a.Give.Amount -= fee
		} else if a.Receive.Resource == "gold" {
			a.Receive.Amount -= fee
		} else {
			kind = "barter"
			if err := g.spend(fee, 0, 0); err != nil {
				return err
			}
		}
		if err := a.Give.transfer(g.ctx, g.tx, g.id, 1); err != nil {
			return err
		}
		if err := a.Receive.transfer(g.ctx, g.tx, author, 1); err != nil {
			return err
		}
	}
	var food, industry int64
	for _, side := range []*asset{a.Give, a.Receive} {
		if side == nil {
			continue
		}
		switch side.Resource {
		case "food":
			food = side.Amount
		case "industry":
			industry = side.Amount
		}
	}
	if err := g.exec("INSERT INTO events(kind,source,target,gold,fee,food,industry) VALUES($1,$2,$3,$4,$5,$6,$7)", kind, payer, payee, value, fee, food, industry); err != nil {
		return err
	}
	return g.note(author, "Договор исполнен. Комиссия списана.")
}
func (g turn) cancelBetween(a, b int64) error {
	return g.releaseContracts("($1 IN(author,target) AND ($2::bigint=0 OR $2 IN(author,target)))", a, b)
}
func (g turn) expireContracts() error {
	return g.releaseContracts(`expires<=$1 OR (terms?'units' AND (NOT allied(author,target) OR NOT EXISTS(SELECT FROM provinces p WHERE p.id=(terms->>'provinceId')::int AND country_id=author AND soldiers>=(terms->'units'->>'soldiers')::int AND tanks>=(terms->'units'->>'tanks')::int AND cruisers>=(terms->'units'->>'cruisers')::int)))`, g.out.Tick)
}
func (g turn) releaseContracts(predicate string, args ...any) error {
	rows, err := g.tx.Query(g.ctx, "DELETE FROM contracts WHERE "+predicate+" RETURNING author,terms", args...)
	if err != nil {
		return err
	}
	type held struct {
		id    int64
		terms agreement
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (held, error) {
		var h held
		err := row.Scan(&h.id, &h.terms)
		return h, err
	})
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	var reason string
	if err := g.row("SELECT coalesce(current_setting('game.reason',true),'')").Scan(&reason); err != nil {
		return err
	}
	if err := g.exec("SELECT set_config('game.reason','refund',true)"); err != nil {
		return err
	}
	for _, h := range items {
		if h.terms.Give != nil {
			if err := h.terms.Give.transfer(g.ctx, g.tx, h.id, 1); err != nil {
				return err
			}
		}
	}
	return g.exec("SELECT set_config('game.reason',$1,true)", reason)
}
