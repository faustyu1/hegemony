package server

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *Server) audit(ctx context.Context) (map[string]any, error) {
	return s.auditPage(ctx, 0, "")
}
func (s *Server) auditPage(ctx context.Context, before int64, query string) (map[string]any, error) {
	out := map[string]any{}
	err := pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := s.setRoomPath(ctx, tx); err != nil {
			return err
		}
		var tick, available, reserved, burned, expected int64
		err := tx.QueryRow(ctx, `SELECT tick,
    (SELECT coalesce(sum(gold),0) FROM countries),
    (SELECT coalesce(sum(quantity*CASE WHEN unit_price>0 THEN unit_price WHEN resource='food' THEN 100 ELSE 300 END),0) FROM market_orders WHERE status='open' AND side='buy')+ (SELECT coalesce(sum((terms->'give'->>'amount')::bigint),0) FROM contracts WHERE terms->'give'->>'resource'='gold'),
    (SELECT coalesce(sum(fee),0) FROM events),
    (SELECT coalesce(sum(gold),0) FROM events WHERE kind IN ('opening','build','tick','admin_adjust','admin_delete','collapse','restore','focus','bridge','colony','capital','recruit','alliance','strike','conquest','deposit','removeAlly','fund_refund','citizen_action','world_trade_delta','bot')) FROM world`).Scan(&tick, &available, &reserved, &burned, &expected)
		if err != nil {
			return err
		}
		out["tick"] = tick
		out["available"] = available
		out["reserved"] = reserved
		out["burned"] = burned
		out["discrepancy"] = available + reserved + burned - expected
		rows, err := tx.Query(ctx, `SELECT e.id,tick,kind,coalesce(a.name,'') AS source,coalesce(b.name,'') AS target,
    coalesce(province,0) AS province,e.gold,e.food,e.industry,fee,command,e.created_at AS "createdAt"
    FROM events e LEFT JOIN countries a ON e.source=a.id LEFT JOIN countries b ON e.target=b.id WHERE ($1::bigint=0 OR e.id<$1) AND ($2::text='' OR strpos(lower(concat_ws(' ',a.name,b.name,e.kind,e.command,e.province)),lower($2))>0)
 ORDER BY e.id DESC LIMIT 201`, before, query)
		if err != nil {
			return err
		}
		events, err := pgx.CollectRows(rows, pgx.RowToMap)
		if err != nil {
			return err
		}
		if events == nil {
			events = []map[string]any{}
		}
		out["more"] = len(events) > 200
		out["events"] = events[:min(200, len(events))]
		flows, err := getList(ctx, tx, `SELECT a.name AS source,b.name AS target,e.kind,sum(e.gold)::bigint AS gold,count(*) AS count,sum(e.fee)::bigint AS fee
   FROM events e JOIN countries a ON a.id=e.source JOIN countries b ON b.id=e.target
   WHERE e.tick>$1::bigint-8 AND e.kind IN ('trade','barter','lease','loot') AND e.gold>0
   GROUP BY a.id,b.id,e.kind ORDER BY sum(e.gold) DESC,a.id,b.id,e.kind`, tick)
		if err != nil {
			return err
		}
		out["flows"] = flows
		rows, err = tx.Query(ctx, `WITH recent AS (
    SELECT *,least(source,target) AS lo,greatest(source,target) AS hi FROM events
    WHERE tick>$1::bigint-8 AND kind IN ('trade','barter','lease','loot','capture')
  ), edges AS (
    SELECT source,target,sum(gold)::bigint AS gold,count(*) AS n FROM recent WHERE kind IN ('trade','barter','lease','loot') GROUP BY source,target
  ), flags AS (
    SELECT 'repeat' AS kind,lo,hi,0 AS province,count(*) AS n,sum(gold)::bigint AS gold,NULL::bigint AS via FROM recent WHERE kind IN ('trade','barter','lease','loot') GROUP BY lo,hi HAVING count(*)>=3
    UNION ALL SELECT 'reverse',lo,hi,0,count(*),sum(gold)::bigint,NULL FROM recent WHERE kind IN ('trade','barter','lease','loot') GROUP BY lo,hi HAVING count(distinct source)=2
    UNION ALL SELECT 'recapture',lo,hi,province,count(*),0,NULL FROM recent WHERE kind='capture' GROUP BY lo,hi,province HAVING count(*)>=2
    UNION ALL SELECT 'large',source,target,0,count(*),sum(gold)::bigint,NULL FROM recent WHERE kind IN ('trade','barter','lease','loot') AND gold>=20000 GROUP BY source,target
    UNION ALL SELECT 'cycle',x.source,x.target,0,(x.n+y.n+z.n)::bigint,(x.gold+y.gold+z.gold)::bigint,z.source
      FROM edges x JOIN edges y ON y.source=x.target JOIN edges z ON z.source=y.target AND z.target=x.source
      WHERE x.source<y.source AND x.source<z.source
  ) SELECT f.kind,a.name AS source,b.name AS target,province,n AS count,f.gold,coalesce(v.name,'') AS via
  FROM flags f JOIN countries a ON a.id=lo JOIN countries b ON b.id=hi LEFT JOIN countries v ON v.id=f.via ORDER BY n DESC,lo,hi,f.kind`, tick)
		if err != nil {
			return err
		}
		flags, err := pgx.CollectRows(rows, pgx.RowToMap)
		if err != nil {
			return err
		}
		if flags == nil {
			flags = []map[string]any{}
		}
		out["signals"] = flags
		var paused, finished bool
		var next time.Time
		if err := tx.QueryRow(ctx, "SELECT paused,next_tick_at,final_ranking IS NOT NULL FROM world").Scan(&paused, &next, &finished); err != nil {
			return err
		}
		out["paused"] = paused
		out["final"] = finished
		now := s.now()
		out["clock"] = status(now, next, paused)
		out["night"] = now.Hour() < 9
		out["mode"] = s.Admin.Mode
		for field, query := range map[string]string{
			"countries": `SELECT id,name,color,gold,food,industry,coalesce(capital_id,0) AS "capitalId",quarantine,
      (SELECT count(*) FROM members WHERE country_id=c.id) AS members,turnover(id,(SELECT tick FROM world)) AS turnover
      FROM countries c WHERE archived_at IS NULL ORDER BY name,id`,
			"history": `SELECT a.id,actor,a.tick,action,coalesce(c.name,'') AS country,coalesce(details->>'reason','') AS reason,
      coalesce(backup,'') AS backup,a.created_at AS "createdAt" FROM admin_actions a LEFT JOIN countries c ON c.id=a.country_id
      ORDER BY a.id DESC LIMIT 50`,
			"backups": `SELECT backup AS name,CASE WHEN action='advance' THEN tick-1 ELSE tick END AS tick,created_at AS "createdAt" FROM admin_actions WHERE backup IS NOT NULL ORDER BY id DESC`,
		} {
			rows, err := tx.Query(ctx, query)
			if err != nil {
				return err
			}
			list, err := pgx.CollectRows(rows, pgx.RowToMap)
			if err != nil {
				return err
			}
			if list == nil {
				list = []map[string]any{}
			}
			out[field] = list
		}
		return nil
	})
	return out, err
}
