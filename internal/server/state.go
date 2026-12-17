package server

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"hegemony/internal/domain"
	"hegemony/internal/world"
)

type ruin struct {
	FormerID int64  `json:"formerId"`
	Name     string `json:"name"`
	Color    string `json:"color"`
	Flag     string `json:"flag"`
	Cause    string `json:"cause"`
	Since    int64  `json:"since"`
	Expires  int64  `json:"expires"`
}
type visible struct {
	Ruin      *ruin  `json:"ruin,omitempty"`
	Visiting  int64  `json:"visiting,omitempty"`
	Port      bool   `json:"port,omitempty"`
	Tanks     *int64 `json:"tanks,omitempty"`
	Cruisers  *int64 `json:"cruisers,omitempty"`
	Ready     *units `json:"ready,omitempty"`
	Intel     string `json:"intel,omitempty"`
	Radiation int64  `json:"radiation,omitempty"`
	Colony    int64  `json:"colony,omitempty"`

	world.Province
	CanFound   bool           `json:"canFound"`
	OwnerID    int64          `json:"ownerId,omitempty"`
	OwnerName  string         `json:"ownerName,omitempty"`
	OwnerFlag  string         `json:"ownerFlag,omitempty"`
	OwnerColor string         `json:"ownerColor,omitempty"`
	Capital    bool           `json:"capital,omitempty"`
	Population *int64         `json:"population,omitempty"`
	Soldiers   *int64         `json:"soldiers,omitempty"`
	Buildings  *[]string      `json:"buildings,omitempty"`
	Offers     []domain.Offer `json:"offers,omitempty"`
}

type readyState struct {
	Ready bool `json:"ready"`
	Count int  `json:"count"`
	Total int  `json:"total"`
}

type state struct {
	WebSession       bool             `json:"webSession,omitempty"`
	BotName          string           `json:"botName,omitempty"`
	RoomName         string           `json:"roomName,omitempty"`
	IsHost           bool             `json:"isHost,omitempty"`
	IsAdmin          bool             `json:"isAdmin,omitempty"`
	Founded          bool             `json:"founded,omitempty"`
	Final            bool             `json:"final"`
	SeasonEndTick    int64            `json:"seasonEndTick"`
	CanCitizenAction bool             `json:"canCitizenAction,omitempty"`
	LatestChatID     int64            `json:"latestChatId,omitempty"`
	LatestChatActor  int64            `json:"latestChatActor,omitempty"`
	Forecast         *domain.Report   `json:"forecast,omitempty"`
	Ready            *readyState      `json:"ready,omitempty"`
	Event            string           `json:"event"`
	EventUntil       int64            `json:"eventUntil"`
	Tech             *progress        `json:"tech,omitempty"`
	Queue            []map[string]any `json:"queue"`
	Groups           []map[string]any `json:"groups"`
	Notices          []map[string]any `json:"notices"`
	WorldNews        []map[string]any `json:"worldNews"`

	Revision  int64           `json:"-"`
	Paused    bool            `json:"paused"`
	Tick      int64           `json:"tick"`
	Clock     clockState      `json:"clock"`
	Provinces []visible       `json:"provinces"`
	Borders   []world.Border  `json:"borders"`
	Country   *domain.Country `json:"country,omitempty"`
	Role      string          `json:"role,omitempty"`
}

func (s *Server) snapshot(ctx context.Context, actor int64, active bool) (state, error) {
	rmMap := s.roomMap(ctx)
	rm := roomFrom(ctx)
	nightPause := true
	if rm != nil {
		nightPause = rm.NightPause
	}
	out := state{BotName: s.BotName, Borders: append([]world.Border{}, rmMap.Borders...)}
	if rm != nil {
		out.RoomName = rm.Name
		out.IsHost = actor > 0 && rm.HostActor == actor
	}
	if actor > 0 {
		out.IsAdmin = s.isGlobalAdmin(ctx, actor)
	}
	now := s.now()
	if active && (!nightPause || now.Hour() >= 9) {
		err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
			if err := s.setRoomPath(ctx, tx); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "UPDATE members SET active_at=$2 WHERE tg_id=$1 AND EXISTS(SELECT 1 FROM world WHERE NOT paused AND next_tick_at>$2)", actor, now)
			return err
		})
		if err != nil {
			return out, err
		}
	}
	err := pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := s.setRoomPath(ctx, tx); err != nil {
			return err
		}
		var next time.Time
		if err := tx.QueryRow(ctx, "SELECT tick,paused,revision,next_tick_at,final_ranking IS NOT NULL,event,event_until,season_end_tick FROM world").Scan(&out.Tick, &out.Paused, &out.Revision, &next, &out.Final, &out.Event, &out.EventUntil, &out.SeasonEndTick); err != nil {
			return err
		}
		out.Clock = statusWithNight(now, next, out.Paused, nightPause)
		var id, lastAction int64
		var shared bool
		err := tx.QueryRow(ctx, "SELECT country_id,role,last_action_tick,EXISTS(SELECT FROM allies a JOIN allies b USING(alliance_id) WHERE a.country_id=m.country_id AND b.country_id<>m.country_id) FROM members m WHERE tg_id=$1", actor).Scan(&id, &out.Role, &lastAction, &shared)
		if err == nil {
			out.CanCitizenAction = lastAction < out.Tick
		_ = tx.QueryRow(ctx, "SELECT id, actor FROM messages WHERE country_id=$1 ORDER BY id DESC LIMIT 1", id).Scan(&out.LatestChatID, &out.LatestChatActor)
			c, err := country(ctx, tx, id)
			if err != nil {
				return err
			}
			out.Country = &c
			p, err := advancement(ctx, tx, id)
			if err != nil {
				return err
			}
			out.Tech = &p
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if actor > 0 && id == 0 {
			if err := tx.QueryRow(ctx, previousFoundation, actor).Scan(&out.Founded); err != nil {
				return err
			}
		}
		out.Notices, err = getList(ctx, tx, `SELECT id,tick,body FROM notices WHERE country_id IS NULL OR country_id=$1 ORDER BY id DESC LIMIT 50`, id)
		if err != nil {
			return err
		}
		out.WorldNews, err = getList(ctx, tx, `SELECT id,tick,body FROM notices WHERE country_id IS NULL ORDER BY id DESC LIMIT 30`)
		if err != nil {
			return err
		}
		out.Queue, err = getList(ctx, tx, `SELECT province,unit,quantity,progress FROM recruits WHERE country_id=$1 ORDER BY province,unit`, id)
		if err != nil {
			return err
		}
		out.Groups, err = getList(ctx, tx, `SELECT id,owner,controller,province,units,moved_at AS "movedAt",coalesce(return_at,0) AS "returnAt" FROM groups_abroad WHERE controller=$1 OR owner=$1 ORDER BY id`, id)
		if err != nil {
			return err
		}
		bridges, err := tx.Query(ctx, "SELECT a,b FROM frontiers WHERE bridge")
		if err != nil {
			return err
		}
		built := map[[2]int]bool{}
		for bridges.Next() {
			var pair [2]int
			if err := bridges.Scan(&pair[0], &pair[1]); err != nil {
				bridges.Close()
				return err
			}
			built[pair] = true
		}
		if err = bridges.Err(); err != nil {
			return err
		}
		for i, b := range out.Borders {
			out.Borders[i].Bridge = built[[2]int{b.A, b.B}]
		}
		for _, p := range rmMap.Provinces {
			out.Provinces = append(out.Provinces, visible{Province: p, CanFound: id == 0 && !out.Final && !out.Founded})
		}
		ruins, err := tx.Query(ctx, "SELECT province,former_id,name,color,flag,collapse_reason,since,expires FROM ruins JOIN countries ON id=former_id")
		if err != nil {
			return err
		}
		for ruins.Next() {
			var pos int
			var r ruin
			if err := ruins.Scan(&pos, &r.FormerID, &r.Name, &r.Color, &r.Flag, &r.Cause, &r.Since, &r.Expires); err != nil {
				ruins.Close()
				return err
			}
			out.Provinces[pos-1].Ruin = &r
			out.Provinces[pos-1].CanFound = false
		}
		if err := ruins.Err(); err != nil {
			return err
		}
		if !out.Final {
			var rs readyState
			var myReadyTick int64
			if err := tx.QueryRow(ctx, `SELECT count(*)::int, count(*) FILTER (WHERE ready_tick=$1)::int,
				coalesce((SELECT ready_tick FROM countries WHERE id=$2),0)
				FROM countries WHERE archived_at IS NULL AND NOT underground AND NOT is_bot`, out.Tick+1, id).Scan(&rs.Total, &rs.Count, &myReadyTick); err == nil {
				rs.Ready = id > 0 && myReadyTick == out.Tick+1
				out.Ready = &rs
			}
		}
		var ownLands []domain.Land
		rows, err := tx.Query(ctx, `SELECT p.id,coalesce(p.country_id,0),coalesce(c.name,''),coalesce(c.color,''),coalesce(c.flag,''),coalesce(c.capital_id=p.id,false),p.population,p.soldiers,p.tanks,p.cruisers,p.moved,p.buildings,p.radiation,coalesce(k.country_id,0),allied($1,p.country_id),
 EXISTS(SELECT FROM neighbors n JOIN provinces v ON v.id=n.dst WHERE n.src=p.id AND (v.country_id=$1 OR allied($1,v.country_id))),
 coalesce((SELECT sum(units[1]+units[2]+units[3]) FROM groups_abroad WHERE province=p.id),0)
 FROM provinces p LEFT JOIN countries c ON c.id=p.country_id LEFT JOIN colonies k ON k.target=p.id WHERE p.country_id IS NOT NULL OR k.target IS NOT NULL OR radiation>0`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p visible
			var land domain.Land
			var moved []int64
			var ally, near bool
			var visiting int64
			if err := rows.Scan(&land.ID, &p.OwnerID, &p.OwnerName, &p.OwnerColor, &p.OwnerFlag, &p.Capital, &land.Population, &land.Soldiers, &land.Tanks, &land.Cruisers, &moved, &land.Buildings, &p.Radiation, &p.Colony, &ally, &near, &visiting); err != nil {
				return err
			}
			p.Province = rmMap.Provinces[land.ID-1]
			p.Port = p.Radiation == 0 && slices.Contains(land.Buildings, "port")
			own := id != 0 && p.OwnerID == id
			if (out.Final && p.OwnerID != 0) || own || ally || near && out.Tech != nil && (shared || out.Tech.State >= 3) {
				p.Visiting = visiting
				p.Soldiers = &land.Soldiers
				p.Tanks = &land.Tanks
				p.Cruisers = &land.Cruisers
			} else if near && p.OwnerID != 0 {
				total := land.Soldiers + land.Tanks + land.Cruisers + visiting
				switch {
				case total <= 2:
					p.Intel = "0–2"
				case total <= 5:
					p.Intel = "3–5"
				case total <= 10:
					p.Intel = "6–10"
				default:
					p.Intel = "11+"
				}
			} else if id != 0 && p.OwnerID != 0 {
				p.Intel = "?"
			}
			if own {
				p.Population = &land.Population
				p.Buildings = &land.Buildings
				land.Terrain = p.Terrain
				ready := units{max(0, land.Soldiers-moved[0]), max(0, land.Tanks-moved[1]), max(0, land.Cruisers-moved[2])}
				p.Ready = &ready
				if p.Radiation == 0 {
					if out.Role == "owner" || out.Role == "minister_economy" {
						p.Offers = land.Offers(out.Country.Gold, out.Tech.effects())
					}
					land.Modifier = p.Modifier
					ownLands = append(ownLands, land)
				}
			} else if out.Final && p.OwnerID != 0 {
				p.Population = &land.Population
				p.Buildings = &land.Buildings
			}
			out.Provinces[land.ID-1] = p
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if id > 0 && out.Country != nil && out.Tech != nil && !out.Tech.Underground && !out.Final {
			g := turn{s: s, ctx: ctx, tx: tx, out: &receipt{Tick: out.Tick + 1}, now: now}
			if e, eerr := g.effects(id); eerr == nil {
				_ = tx.QueryRow(ctx, `SELECT count(*)::bigint FROM pacts WHERE kind='trade_route' AND active AND working AND $1 IN (a,b)`, id).Scan(&e.Routes)
				var subLimit, allianceID int64
				if tx.QueryRow(ctx, `SELECT coalesce(sum(cardinality(array_positions(buildings,'barracks'))*500),0),coalesce(max(alliance_id),0) FROM provinces JOIN allies USING(country_id) WHERE country_id=$1 AND radiation=0 AND EXISTS(SELECT FROM pacts WHERE $1 IN(a,b) AND kind='war' AND active)`, id).Scan(&subLimit, &allianceID) == nil && subLimit > 0 {
					var pool int64
					_ = tx.QueryRow(ctx, `SELECT coalesce(sum(amount),0)::bigint FROM deposits WHERE alliance_id=$1`, allianceID).Scan(&pool)
					e.Subsidy = min(subLimit, pool)
				}
				simC := *out.Country
				simLands := append([]domain.Land(nil), ownLands...)
				domain.Advance(out.Tick+1, &simC, simLands, e)
				out.Forecast = simC.Report
			}
		}
		return nil
	})
	return out, err
}
