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
	ID        int64 `json:"id"`
	Mine      bool  `json:"mine"`
	Terms     terms `json:"terms"`
	UnitPrice int64 `json:"unitPrice"`
	Expires   int64 `json:"expiresTick"`
}

type marketQuote struct {
	Food     int64  `json:"food"`
	Industry int64  `json:"industry"`
	Event    string `json:"event,omitempty"`
}

type querier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func currentPrices(ctx context.Context, q querier) (marketQuote, error) {
	var ev string
	var fb, fs, ib, is int64
	err := q.QueryRow(ctx, `SELECT (SELECT event FROM world),
  coalesce((SELECT count(*) FROM market_orders WHERE status='open' AND resource='food' AND side='buy'),0),
  coalesce((SELECT count(*) FROM market_orders WHERE status='open' AND resource='food' AND side='sell'),0),
  coalesce((SELECT count(*) FROM market_orders WHERE status='open' AND resource='industry' AND side='buy'),0),
  coalesce((SELECT count(*) FROM market_orders WHERE status='open' AND resource='industry' AND side='sell'),0)`).Scan(&ev, &fb, &fs, &ib, &is)
	if err != nil {
		return marketQuote{Food: 100, Industry: 300}, err
	}
	foodPct := int64(100)
	indPct := int64(100)
	switch ev {
	case "drought":
		foodPct += 30
	case "winter":
		indPct += 25
	case "boom":
		foodPct += 10
		indPct += 10
	}
	foodShift := max(-15, min(15, (fb-fs)*5))
	indShift := max(-15, min(15, (ib-is)*5))
	return marketQuote{
		Food:     100 * (foodPct + foodShift) / 100,
		Industry: 300 * (indPct + indShift) / 100,
		Event:    ev,
	}, nil
}

func (s *Server) orders(ctx context.Context, actor int64) (any, error) {
	var quote marketQuote
	var items []order
	err := s.queryRoom(ctx, func(tx pgx.Tx) error {
		var err error
		quote, err = currentPrices(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id,country_id IS NOT DISTINCT FROM (SELECT country_id FROM members WHERE tg_id=$1),
 side,resource,quantity,CASE WHEN unit_price>0 THEN unit_price WHEN resource='food' THEN 100 ELSE 300 END,expires_tick FROM market_orders WHERE status='open' ORDER BY id`, actor)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (order, error) {
			var o order
			err := row.Scan(&o.ID, &o.Mine, &o.Terms.Side, &o.Terms.Resource, &o.Terms.Quantity, &o.UnitPrice, &o.Expires)
			return o, err
		})
		return err
	})
	if items == nil {
		items = []order{}
	}
	return map[string]any{"items": items, "prices": quote}, err
}

func (t terms) amountsWith(unitPrice int64) (gold, food, industry int64) {
	if unitPrice <= 0 {
		if t.Resource == "food" {
			unitPrice = 100
		} else {
			unitPrice = 300
		}
	}
	if t.Resource == "food" {
		return unitPrice * t.Quantity, 100 * t.Quantity, 0
	}
	return unitPrice * t.Quantity, 0, 100 * t.Quantity
}

func (t terms) reserveWith(unitPrice int64) (gold, food, industry int64) {
	g, f, i := t.amountsWith(unitPrice)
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
	var unitPrice int64
	err := tx.QueryRow(ctx, `UPDATE market_orders SET status=$3 WHERE id=$1 AND country_id=$2 AND status='open'
 RETURNING side,resource,quantity,unit_price`, id, owner, status).Scan(&t.Side, &t.Resource, &t.Quantity, &unitPrice)
	if errors.Is(err, pgx.ErrNoRows) {
		return problem{"closed", "Заявка недоступна.", 409}
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "SELECT set_config('game.reason','refund',true)"); err != nil {
		return err
	}
	g, f, i := t.reserveWith(unitPrice)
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
	quote, err := currentPrices(ctx, tx)
	if err != nil {
		return err
	}
	unitPrice := quote.Industry
	if t.Resource == "food" {
		unitPrice = quote.Food
	}
	gross, _, _ := t.amountsWith(unitPrice)
	if gross+turnover > 30000 {
		return problem{"turnover_limit", "Лимит биржи за восемь дней — 300 золота. Уменьшите объём или отмените открытые заявки.", 409}
	}
	g, f, i := t.reserveWith(unitPrice)
	if err = change(ctx, tx, id, -g, -f, -i); err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `INSERT INTO market_orders(country_id,side,resource,quantity,unit_price,expires_tick) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, id, t.Side, t.Resource, t.Quantity, unitPrice, result.Tick+8).Scan(&result.ID)
	if err != nil {
		return err
	}
	remaining := t.Quantity
	rows, err := tx.Query(ctx, `SELECT id,country_id,quantity,CASE WHEN unit_price>0 THEN unit_price WHEN resource='food' THEN 100 ELSE 300 END FROM market_orders WHERE status='open' AND country_id<>$1 AND side<>$2
  AND resource=$3 AND NOT pact(country_id,$1,'war') ORDER BY id FOR UPDATE`, id, t.Side, t.Resource)
	if err != nil {
		return err
	}
	type counter struct {
		id, other, qty, price int64
	}
	matches, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (counter, error) {
		var m counter
		err := row.Scan(&m.id, &m.other, &m.qty, &m.price)
		return m, err
	})
	if err != nil {
		return err
	}
	if len(matches) == 0 {
		return nil
	}
	if _, err = tx.Exec(ctx, "SELECT set_config('game.reason','settlement',true)"); err != nil {
		return err
	}
	for _, m := range matches {
		if remaining <= 0 {
			break
		}
		fillQty := min(remaining, m.qty)
		buyer, seller := id, m.other
		buyerReservedPrice := unitPrice
		if t.Side == "sell" {
			buyer, seller = seller, buyer
			buyerReservedPrice = m.price
		}
		fillTerms := terms{Side: t.Side, Resource: t.Resource, Quantity: fillQty}
		fg, ff, fi := fillTerms.amountsWith(buyerReservedPrice)
		fee := (fg*5 + 99) / 100
		if err = change(ctx, tx, buyer, 0, ff, fi); err != nil {
			return err
		}
		if err = change(ctx, tx, seller, fg-fee, 0, 0); err != nil {
			return err
		}
		if fillQty == m.qty {
			if _, err = tx.Exec(ctx, "UPDATE market_orders SET status='filled' WHERE id=$1", m.id); err != nil {
				return err
			}
		} else {
			if _, err = tx.Exec(ctx, "UPDATE market_orders SET quantity=quantity-$2 WHERE id=$1", m.id, fillQty); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `INSERT INTO events(kind,source,target,gold,food,industry,fee) VALUES('trade',$1,$2,$3,$4,$5,$6)`, buyer, seller, fg, ff, fi, fee); err != nil {
			return err
		}
		remaining -= fillQty
	}
	if remaining == 0 {
		_, err = tx.Exec(ctx, "UPDATE market_orders SET status='filled' WHERE id=$1", result.ID)
	} else if remaining != t.Quantity {
		_, err = tx.Exec(ctx, "UPDATE market_orders SET quantity=$2 WHERE id=$1", result.ID, remaining)
	}
	return err
}

// instantTrade executes an immediate order against the world market at a ±35% spread.
func instantTrade(ctx context.Context, tx pgx.Tx, id int64, raw []byte, result *receipt) error {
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
	var turnover int64
	if err = tx.QueryRow(ctx, "SELECT turnover($1,$2)", id, result.Tick).Scan(&turnover); err != nil {
		return err
	}
	quote, err := currentPrices(ctx, tx)
	if err != nil {
		return err
	}
	basePrice := quote.Industry
	if t.Resource == "food" {
		basePrice = quote.Food
	}
	var unitPrice int64
	if t.Side == "buy" {
		unitPrice = (basePrice*135 + 99) / 100
	} else {
		unitPrice = basePrice * 65 / 100
	}
	if unitPrice < 1 {
		unitPrice = 1
	}
	g, f, i := t.amountsWith(unitPrice)
	if g+turnover > 30000 {
		return problem{"turnover_limit", "Лимит биржи за восемь дней — 300 золота. Уменьшите объём или отмените открытые заявки.", 409}
	}
	if _, err = tx.Exec(ctx, "SELECT set_config('game.reason','world_trade_delta',true)"); err != nil {
		return err
	}
	if t.Side == "buy" {
		if err = change(ctx, tx, id, -g, f, i); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO events(kind,source,target,gold,food,industry,fee) VALUES('world_trade',$1,NULL,$2,$3,$4,0)`, id, g, f, i)
		return err
	}
	if err = change(ctx, tx, id, g, -f, -i); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO events(kind,source,target,gold,food,industry,fee) VALUES('world_trade',NULL,$1,$2,$3,$4,0)`, id, g, f, i)
	return err
}
