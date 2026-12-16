package server

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

type terms struct {
	Side     string `json:"side"`
	Resource string `json:"resource"`
	Quantity int64  `json:"quantity"`
}

type order struct {
	ID      int64 `json:"id"`
	Mine    bool  `json:"mine"`
	Terms   terms `json:"terms"`
	Expires int64 `json:"expiresTick"`
}

func (s *Server) orders(ctx context.Context, actor int64) (any, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id,country_id IS NOT DISTINCT FROM (SELECT country_id FROM members WHERE tg_id=$1),
 side,resource,quantity,expires_tick FROM market_orders WHERE status='open' ORDER BY id`, actor)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (order, error) {
		var o order
		err := row.Scan(&o.ID, &o.Mine, &o.Terms.Side, &o.Terms.Resource, &o.Terms.Quantity, &o.Expires)
		return o, err
	})
	if items == nil {
		items = []order{}
	}
	return map[string]any{"items": items}, err
}

func (t terms) amounts() (gold, food, industry int64) {
	if t.Resource == "food" {
		return 100 * t.Quantity, 100 * t.Quantity, 0
	}
	return 300 * t.Quantity, 0, 100 * t.Quantity
}

func (t terms) reserve() (gold, food, industry int64) {
	g, f, i := t.amounts()
	if t.Side == "buy" {
		return g, 0, 0
	}
	return 0, f, i
}

func change(ctx context.Context, tx pgx.Tx, id, g, f, i int64) error {
	tag, err := tx.Exec(ctx, `UPDATE countries SET gold=gold+$2,food=food+$3,industry=industry+$4
 WHERE id=$1 AND gold+$2>=0 AND food+$3>=0 AND industry+$4>=0`, id, g, f, i)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return problem{"funds", "Для резерва не хватает ресурсов.", 409}
	}
	return nil
}

func refund(ctx context.Context, tx pgx.Tx, id, owner int64, status string) error {
	var t terms
	err := tx.QueryRow(ctx, `UPDATE market_orders SET status=$3 WHERE id=$1 AND country_id=$2 AND status='open'
 RETURNING side,resource,quantity`, id, owner, status).Scan(&t.Side, &t.Resource, &t.Quantity)
	if errors.Is(err, pgx.ErrNoRows) {
		return problem{"closed", "Заявка недоступна.", 409}
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "SELECT set_config('game.reason','refund',true)"); err != nil {
		return err
	}
	g, f, i := t.reserve()
	return change(ctx, tx, owner, g, f, i)
}

func expire(ctx context.Context, tx pgx.Tx, tick int64) error {
	rows, err := tx.Query(ctx, "SELECT id,country_id FROM market_orders WHERE status='open' AND expires_tick<=$1 ORDER BY id", tick)
	if err != nil {
		return err
	}
	pending, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([2]int64, error) {
		var pair [2]int64
		err := row.Scan(&pair[0], &pair[1])
		return pair, err
	})
	if err != nil {
		return err
	}
	for _, pair := range pending {
		if err := refund(ctx, tx, pair[0], pair[1], "expired"); err != nil {
			return err
		}
	}
	return nil
}

func place(ctx context.Context, tx pgx.Tx, id int64, raw []byte, result *receipt) error {
	var t terms
	if !decode(raw, &t) || t.Quantity < 1 || t.Quantity > 100 || (t.Side != "sell" && t.Side != "buy") || (t.Resource != "food" && t.Resource != "industry") {
		return invalid
	}
	c, err := country(ctx, tx, id)
	if err != nil {
		return err
	}
	if c.Quarantine > 0 {
		return problem{"quarantine", "Торговля доступна после четырёх игровых дней.", 409}
	}
	var count int
	var turnover int64
	if err = tx.QueryRow(ctx, "SELECT count(*),turnover($1,$2) FROM market_orders WHERE country_id=$1 AND status='open'", id, result.Tick).Scan(&count, &turnover); err != nil {
		return err
	}
	if count >= 5 {
		return problem{"order_limit", "Можно открыть до пяти заявок.", 409}
	}
	gross, _, _ := t.amounts()
	if gross+turnover > 30000 {
		return problem{"turnover_limit", "Лимит биржи за восемь дней — 300 золота. Уменьшите объём или отмените открытые заявки.", 409}
	}
	g, f, i := t.reserve()
	if err = change(ctx, tx, id, -g, -f, -i); err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `INSERT INTO market_orders(country_id,side,resource,quantity,expires_tick) VALUES ($1,$2,$3,$4,$5) RETURNING id`, id, t.Side, t.Resource, t.Quantity, result.Tick+8).Scan(&result.ID)
	if err != nil {
		return err
	}
	var match, other int64
	err = tx.QueryRow(ctx, `SELECT id,country_id FROM market_orders WHERE status='open' AND country_id<>$1 AND side<>$2
  AND resource=$3 AND quantity=$4 AND NOT pact(country_id,$1,'war') ORDER BY id LIMIT 1 FOR UPDATE`, id, t.Side, t.Resource, t.Quantity).Scan(&match, &other)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	buyer, seller := id, other
	if t.Side == "sell" {
		buyer, seller = seller, buyer
	}
	g, f, i = t.amounts()
	fee := (g*5 + 99) / 100
	if _, err = tx.Exec(ctx, "SELECT set_config('game.reason','settlement',true)"); err != nil {
		return err
	}
	if err = change(ctx, tx, buyer, 0, f, i); err != nil {
		return err
	}
	if err = change(ctx, tx, seller, g-fee, 0, 0); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "UPDATE market_orders SET status='filled' WHERE id IN ($1,$2)", match, result.ID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO events(kind,source,target,gold,food,industry,fee) VALUES('trade',$1,$2,$3,$4,$5,$6)`, buyer, seller, g, f, i, fee)
	return err
}
