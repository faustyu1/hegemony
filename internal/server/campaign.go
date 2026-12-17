package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"hegemony/internal/moderation"

	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"hegemony/internal/domain"
)

var campaignRoutes = map[string]string{
	"GET /ranking": "ranking", "GET /timelapse": "timelapse", "GET /country/council": "council", "GET /diplomacy": "diplomacy", "GET /market/contracts": "contracts",
	"POST /country/invites": "invite", "POST /country/invites/revoke": "revoke", "POST /country/join": "join", "POST /country/recruiting": "recruiting", "POST /applications": "apply", "POST /applications/{id}/decision": "review", "POST /members/{id}/role": "assign", "POST /country/membership": "membership",
	"POST /country/messages": "message", "POST /country/messages/{id}/vote": "vote", "POST /country/citizen-action": "citizenAction",
	"POST /ruins/{id}/restore": "restore", "POST /country/capital": "capital", "POST /country/focus": "focus", "POST /buildings/{id}/demolish": "demolish", "POST /bridges": "bridge", "POST /colonies": "colony", "POST /provinces/{id}/recruit": "recruit",
	"POST /orders": "march", "POST /strikes": "strike", "POST /resistance": "revolt",
	"POST /alliances": "alliance", "POST /alliance/invitations": "ally", "POST /alliance/invitations/{id}/decision": "reviewAlly", "POST /alliance/members": "removeAlly", "POST /alliance/deposits": "deposit",
	"POST /pacts": "propose", "POST /pacts/{id}/decision": "decide", "POST /market/contracts": "contract", "POST /market/contracts/{id}/decision": "settle",
}

func conflict(message string) error { return problem{"conflict", message, 409} }

type turn struct {
	s    *Server
	ctx  context.Context
	tx   pgx.Tx
	cmd  command
	id   int64
	role string
	out  *receipt
	now  time.Time
}

func (g turn) can(role string) bool                { return g.id > 0 && (g.role == "owner" || g.role == role) }
func (g turn) row(sql string, args ...any) pgx.Row { return g.tx.QueryRow(g.ctx, sql, args...) }
func (g turn) exec(sql string, args ...any) error {
	_, err := g.tx.Exec(g.ctx, sql, args...)
	return err
}
func (g turn) require(sql string, args ...any) error {
	tag, err := g.tx.Exec(g.ctx, sql, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return conflict("Действие недоступно. Проверьте условия и обновите данные.")
	}
	return nil
}
func (g turn) spend(gold, food, industry int64) error {
	return change(g.ctx, g.tx, g.id, -gold, -food, -industry)
}
func (g turn) note(id int64, body string) error {
	return g.exec("INSERT INTO notices(country_id,tick,body) VALUES(NULLIF($1::bigint,0),$2,$3)", id, g.out.Tick, body)
}
func (g turn) command() error {
	if g.id > 0 {
		var hiding bool
		if err := g.row("SELECT underground FROM countries WHERE id=$1", g.id).Scan(&hiding); err != nil {
			return err
		}
		if hiding {
			switch g.cmd.Action {
			case "revolt", "message", "vote", "assign", "membership":
			default:
				return forbidden
			}
		}
	}
	var err error
	switch g.cmd.Action {
	case "invite", "revoke", "join", "recruiting", "apply", "review", "assign", "membership", "message", "vote":
		err = g.social()
	case "citizenAction":
		err = g.citizenAction()
	case "restore":
		err = g.restore()
	case "capital", "focus", "demolish", "bridge", "colony", "recruit":
		err = g.develop()
	case "alliance", "ally", "reviewAlly", "removeAlly", "deposit", "propose", "decide":
		err = g.diplomacy()
	case "march", "strike", "revolt":
		err = g.military()
	case "contract", "settle":
		err = g.exchange()
	default:
		return invalid
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return conflict("Объект больше недоступен. Обновите карту.")
	}
	if err != nil {
		return err
	}
	details := g.cmd.Body
	switch g.cmd.Action {
	case "join", "revoke", "message":
		details = []byte("{}")
	}
	return g.exec("INSERT INTO campaign_history(tick,actor,country_id,action,details) VALUES($1,$2,NULLIF($3::bigint,0),$4,$5::jsonb||jsonb_build_object('revision',$6::bigint,'objectId',$7::bigint))", g.out.Tick, g.cmd.Actor, g.id, g.cmd.Action, details, g.cmd.Revision, g.cmd.Province)
}

func (g turn) admit(actor, countryID int64) error {
	if err := g.require(`INSERT INTO members(tg_id,country_id,role,active_at)
 SELECT $1,id,'citizen',$3 FROM countries WHERE id=$2 AND archived_at IS NULL AND NOT underground ON CONFLICT DO NOTHING`, actor, countryID, g.now); err != nil {
		return err
	}
	if err := g.exec("DELETE FROM applications WHERE actor=$1", actor); err != nil {
		return err
	}
	return g.note(countryID, fmt.Sprintf("Игрок №%d вступил в страну.", actor))
}
func (g turn) social() error {
	body, actor, key := g.cmd.Body, g.cmd.Actor, g.cmd.Province
	switch g.cmd.Action {
	case "invite":
		if !g.can("minister_foreign") {
			return forbidden
		}
		var in struct{ Uses int }
		if !decode(body, &in) || in.Uses < 1 || in.Uses > 10 {
			return invalid
		}
		var b [16]byte
		rand.Read(b[:])
		code := hex.EncodeToString(b[:])
		expires := g.now.Add(24 * time.Hour)
		g.out.Invite = &invitation{code, in.Uses, expires}
		return g.exec("INSERT INTO invites VALUES($1,$2,$3,$4)", code, g.id, in.Uses, expires)
	case "revoke", "join":
		var in struct{ Code string }
		if !decode(body, &in) || in.Code == "" {
			return invalid
		}
		if g.cmd.Action == "revoke" {
			if !g.can("minister_foreign") {
				return forbidden
			}
			return g.require("DELETE FROM invites WHERE code=$1 AND country_id=$2", in.Code, g.id)
		}
		if g.id != 0 {
			return conflict("Вы уже состоите в стране.")
		}
		var target int64
		if err := g.row("UPDATE invites SET remaining=remaining-1 WHERE code=$1 AND remaining>0 AND expires_at>$2 RETURNING country_id", strings.TrimPrefix(in.Code, "join_"), g.now).Scan(&target); err != nil {
			return err
		}
		return g.admit(actor, target)
	case "recruiting":
		if g.role != "owner" {
			return forbidden
		}
		var in struct{ Open *bool }
		if !decode(body, &in) || in.Open == nil {
			return invalid
		}
		return g.exec("UPDATE countries SET recruiting=$2 WHERE id=$1", g.id, *in.Open)
	case "apply":
		if g.id != 0 {
			return forbidden
		}
		var in struct{ CountryID int64 }
		if !decode(body, &in) || in.CountryID < 1 {
			return invalid
		}
		if err := g.require(`INSERT INTO applications(country_id,actor,expires) SELECT id,$1,$2 FROM countries WHERE id=$3 AND recruiting AND archived_at IS NULL AND NOT underground ON CONFLICT DO NOTHING`, actor, g.out.Tick+8, in.CountryID); err != nil {
			return err
		}
		return g.note(in.CountryID, fmt.Sprintf("Новая заявка от игрока №%d.", actor))
	case "review":
		if !g.can("minister_foreign") {
			return forbidden
		}
		var in struct{ Accept *bool }
		if !decode(body, &in) || in.Accept == nil {
			return invalid
		}
		var applicant int64
		if err := g.row("DELETE FROM applications WHERE id=$1 AND country_id=$2 AND expires>$3 RETURNING actor", key, g.id, g.out.Tick).Scan(&applicant); err != nil {
			return err
		}
		if *in.Accept {
			return g.admit(applicant, g.id)
		}
		return nil
	case "assign":
		if g.role != "owner" || int64(key) == actor {
			return forbidden
		}
		var in struct{ Role string }
		if !decode(body, &in) {
			return invalid
		}
		switch in.Role {
		case "general", "minister_foreign", "minister_economy", "citizen":
		case "owner":
			var old string
			if err := g.row("SELECT role FROM members WHERE tg_id=$1 AND country_id=$2", key, g.id).Scan(&old); err != nil {
				return err
			}
			if err := g.exec("UPDATE members SET role='citizen' WHERE tg_id IN ($1,$2)", key, actor); err != nil {
				return err
			}
			if err := g.exec("UPDATE members SET role=$1 WHERE tg_id=$2", old, actor); err != nil {
				return err
			}
		default:
			return invalid
		}
		return g.require("UPDATE members SET role=$1 WHERE tg_id=$2 AND country_id=$3", in.Role, key, g.id)
	case "membership":
		var in struct{ Action string }
		if !decode(body, &in) {
			return invalid
		}
		if in.Action == "leave" && g.id > 0 && g.role != "owner" {
			return g.require("DELETE FROM members WHERE tg_id=$1", actor)
		}
		if in.Action != "dissolve" || g.role != "owner" {
			return forbidden
		}
		var war bool
		if err := g.row("SELECT EXISTS(SELECT FROM pacts WHERE kind='war' AND active AND $1 IN(a,b))", g.id).Scan(&war); err != nil {
			return err
		}
		if war {
			return conflict("Во время войны распустить страну нельзя.")
		}
		return removeCountry(g.ctx, g.tx, g.id)
	case "message":
		if g.id == 0 {
			return forbidden
		}
		var in struct {
			Body string
			Poll bool
		}
		if !decode(body, &in) {
			return invalid
		}
		in.Body = strings.TrimSpace(in.Body)
		if in.Body == "" || utf8.RuneCountInString(in.Body) > 500 {
			return invalid
		}
		if !moderation.Allowed(in.Body) {
			return language
		}
		return g.row("INSERT INTO messages(country_id,actor,body,tick,poll) VALUES($1,$2,$3,$4,$5) RETURNING id", g.id, actor, in.Body, g.out.Tick, in.Poll).Scan(&g.out.ID)
	case "vote":
		if g.id == 0 {
			return forbidden
		}
		var in struct{ Yes *bool }
		if !decode(body, &in) || in.Yes == nil {
			return invalid
		}
		return g.require("INSERT INTO votes SELECT id,$1,$2 FROM messages WHERE id=$3 AND country_id=$4 AND poll AND tick+8>$5 ON CONFLICT(message_id,actor) DO UPDATE SET yes=excluded.yes", actor, *in.Yes, key, g.id, g.out.Tick)
	}
	return invalid
}

type invitation struct {
	Code    string    `json:"code"`
	Uses    int       `json:"usesLeft"`
	Expires time.Time `json:"expiresAt"`
}
type progress struct {
	Economy     int       `json:"economy"`
	Military    int       `json:"military"`
	State       int       `json:"state"`
	Moves       int       `json:"moves"`
	Underground bool      `json:"underground"`
	Resistance  int       `json:"resistance"`
	SickUntil   int64     `json:"sickUntil"`
	Research    *research `json:"research,omitempty"`
}
type research struct {
	Branch string `json:"branch"`
	Level  int    `json:"level"`
	Due    int64  `json:"due"`
}

func (p progress) effects() domain.Effects {
	return domain.Effects{Economy: p.Economy, Military: p.Military, State: p.State}
}
func advancement(ctx context.Context, tx pgx.Tx, id int64) (progress, error) {
	var p progress
	err := tx.QueryRow(ctx, `SELECT economy,military,state_level,relocations,underground,resistance,sick_until,
 (SELECT jsonb_build_object('branch',branch,'level',level,'due',due) FROM focuses WHERE country_id=c.id) FROM countries c WHERE id=$1`, id).Scan(&p.Economy, &p.Military, &p.State, &p.Moves, &p.Underground, &p.Resistance, &p.SickUntil, &p.Research)
	return p, err
}

func (g turn) develop() error {
	p, err := advancement(g.ctx, g.tx, g.id)
	if err != nil {
		return err
	}
	body := g.cmd.Body
	switch g.cmd.Action {
	case "focus":
		var in struct {
			Branch string
			Level  int
		}
		if !decode(body, &in) || in.Level < 1 || in.Level > 4 {
			return invalid
		}
		level, ok := map[string]int{"state": p.State, "military": p.Military, "economy": p.Economy}[in.Branch]
		if !ok {
			return invalid
		}
		if !g.can(map[string]string{"economy": "minister_economy", "military": "general", "state": "owner"}[in.Branch]) {
			return forbidden
		}
		if p.Research != nil || in.Level != level+1 {
			return conflict("Сначала завершите текущее исследование и предыдущие уровни.")
		}
		if err := g.spend([]int64{40000, 55000, 70000, 90000}[level], 0, 0); err != nil {
			return err
		}
		return g.exec("INSERT INTO focuses VALUES($1,$2,$3,$4)", g.id, in.Branch, in.Level, g.out.Tick+2)
	case "capital":
		if g.role != "owner" {
			return forbidden
		}
		var in struct{ ProvinceID int }
		if !decode(body, &in) || in.ProvinceID < 1 {
			return invalid
		}
		return g.require(`UPDATE countries SET capital_id=$2,relocations=relocations+1,gold=gold-30000 WHERE id=$1 AND gold>=30000 AND capital_id<>$2 AND relocations<2 AND EXISTS(SELECT FROM provinces WHERE id=$2 AND country_id=$1 AND radiation=0) AND NOT EXISTS(SELECT FROM pacts WHERE active AND kind='war' AND $1 IN(a,b))`, g.id, in.ProvinceID)
	case "demolish":
		if !g.can("minister_economy") {
			return forbidden
		}
		var in struct {
			Confirm  bool
			Building string
		}
		if !decode(body, &in) || !in.Confirm {
			return invalid
		}
		prov, slot := g.cmd.Province/10, g.cmd.Province%10
		if slot < 1 || slot > 5 {
			return invalid
		}
		if err := g.require(`UPDATE provinces SET buildings=buildings[:$2-1]||buildings[$2+1:] WHERE id=$1 AND country_id=$3 AND buildings[$2]=$4 AND radiation=0 AND (buildings[$2]<>'port' OR cruisers=0)`, prov, slot, g.id, in.Building); err != nil {
			return err
		}
		return g.checkFacilities()
	case "bridge", "colony":
		if !g.can("general") {
			return forbidden
		}
		var in struct{ FromID, ToID int }
		if !decode(body, &in) || in.FromID <= 0 || in.ToID <= 0 {
			return invalid
		}
		if g.cmd.Action == "bridge" {
			if err := g.require(`UPDATE frontiers SET bridge=true WHERE a=least($1::int,$2::int) AND b=greatest($1::int,$2::int) AND river AND NOT bridge AND EXISTS(SELECT FROM provinces WHERE id IN(a,b) AND country_id=$3 AND radiation=0)`, in.FromID, in.ToID, g.id); err != nil {
				return err
			}
			cost := int64(15000)
			if p.State >= 2 {
				cost /= 2
			}
			return g.spend(cost, 0, 0)
		}
		if p.State < 1 {
			return conflict("Нужен фокус «Колонизация».")
		}
		limit := 3
		if p.State >= 2 {
			limit = 5
		}
		cost := int64(15000)
		var diplomat bool
		if err := g.row(`SELECT EXISTS(SELECT FROM members WHERE country_id=$1 AND role='minister_foreign' AND active_at>$2)`, g.id, g.now.Add(-24*time.Hour)).Scan(&diplomat); err != nil {
			return err
		}
		if diplomat {
			cost = 12750
		}
		if err := g.require(`INSERT INTO colonies SELECT dst,src,$3,$4 FROM neighbors JOIN provinces p ON p.id=src JOIN provinces q ON q.id=dst WHERE src=$1 AND dst=$2 AND (NOT river OR bridge OR (SELECT event='winter' FROM world)) AND p.country_id=$3 AND p.soldiers>0 AND p.radiation=0 AND q.country_id IS NULL AND NOT EXISTS(SELECT FROM ruins WHERE province=q.id) AND q.radiation=0 AND (SELECT count(*) FROM colonies WHERE country_id=$3)<$5 AND p.soldiers>(SELECT count(*) FROM colonies WHERE origin=src) ON CONFLICT DO NOTHING`, in.FromID, in.ToID, g.id, g.out.Tick+1, limit); err != nil {
			return err
		}
		return g.spend(cost, 1500, 0)
	case "recruit":
		return g.recruit(p)
	}
	return invalid
}

func getList(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]map[string]any, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, pgx.RowToMap)
	if items == nil {
		items = []map[string]any{}
	}
	return items, err
}
func (s *Server) campaignRead(ctx context.Context, actor int64, action string) (any, error) {
	var out any
	err := pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := s.setRoomPath(ctx, tx); err != nil {
			return err
		}
		var id int64
		var role string
		err := tx.QueryRow(ctx, "SELECT country_id,role FROM members WHERE tg_id=$1", actor).Scan(&id, &role)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		switch action {
		case "ranking":
			out, err = ranking(ctx, tx)
		case "timelapse":
			out, err = readTimelapse(ctx, tx)
		case "council":
			if id == 0 {
				return forbidden
			}
			out, err = council(ctx, tx, id, actor, role, s.now())
		case "diplomacy":
			out, err = relations(ctx, tx, id)
		case "contracts":
			if id == 0 {
				return forbidden
			}
			var list []map[string]any
			list, err = getList(ctx, tx, `SELECT id,author AS "authorId",terms,expires AS "expiresTick" FROM contracts WHERE $1 IN(author,target) ORDER BY id`, id)
			out = map[string]any{"items": list}
		}
		return err
	})
	return out, err
}
func council(ctx context.Context, tx pgx.Tx, id, actor int64, role string, now time.Time) (map[string]any, error) {
	out := map[string]any{"me": actor}
	var recruiting bool
	if err := tx.QueryRow(ctx, "SELECT recruiting FROM countries WHERE id=$1", id).Scan(&recruiting); err != nil {
		return nil, err
	}
	out["recruiting"] = recruiting
	for field, q := range map[string]string{
		"members": `SELECT m.tg_id AS id,
			coalesce(NULLIF(CASE WHEN pr.telegram_username<>'' THEN '@'||pr.telegram_username ELSE '' END,''), NULLIF(pr.display_name,''), 'Игрок №'||m.tg_id) AS name,
			m.role, m.active_at>$2 AS active
			FROM members m LEFT JOIN profiles pr ON pr.id=m.tg_id
			WHERE m.country_id=$1 ORDER BY m.role='owner' DESC, m.tg_id`,
		"applications": `SELECT a.id,
			coalesce(NULLIF(CASE WHEN pr.telegram_username<>'' THEN '@'||pr.telegram_username ELSE '' END,''), NULLIF(pr.display_name,''), 'Игрок №'||a.actor) AS "playerName",
			a.expires AS "expiresTick"
			FROM applications a LEFT JOIN profiles pr ON pr.id=a.actor
			WHERE a.country_id=$1 AND $2::bool ORDER BY a.id`,
		"invites": `SELECT code,remaining AS "usesLeft",expires_at AS "expiresAt" FROM invites WHERE country_id=$1 AND remaining>0 AND expires_at>$2 ORDER BY expires_at DESC`,
		"messages": `SELECT m.id, m.actor,
			coalesce(NULLIF(CASE WHEN pr.telegram_username<>'' THEN '@'||pr.telegram_username ELSE '' END,''), NULLIF(pr.display_name,''), 'Игрок №'||m.actor) AS "authorName",
			coalesce(pr.avatar_url,'') AS "authorAvatar",
			m.body, m.poll, m.tick,
			(SELECT count(*) FROM votes WHERE message_id=m.id AND yes) AS yes,
			(SELECT count(*) FROM votes WHERE message_id=m.id AND NOT yes) AS no,
			coalesce((SELECT CASE WHEN yes THEN 'yes' ELSE 'no' END FROM votes WHERE message_id=m.id AND actor=$2),'') AS vote
			FROM messages m LEFT JOIN profiles pr ON pr.id=m.actor
			WHERE m.country_id=$1 ORDER BY m.id DESC LIMIT 50`,
	} {
		var arg any
		switch field {
		case "members":
			arg = now.Add(-24 * time.Hour)
		case "messages":
			arg = actor
		case "applications":
			arg = role == "owner" || role == "minister_foreign"
		case "invites":
			if role != "owner" && role != "minister_foreign" {
				out[field] = []any{}
				continue
			}
			arg = now
		}
		list, err := getList(ctx, tx, q, id, arg)
		if err != nil {
			return nil, err
		}
		out[field] = list
	}
	return out, nil
}
func ranking(ctx context.Context, tx pgx.Tx) (map[string]any, error) {
	var out map[string]any
	if err := tx.QueryRow(ctx, "SELECT final_ranking FROM world").Scan(&out); err != nil {
		return nil, err
	}
	if out != nil {
		return out, nil
	}
	countries, err := getList(ctx, tx, `SELECT id,name,color,flag,recruiting,underground,is_bot AS "isBot",hubs,coalesce(capital_id,0) AS "capitalId",coalesce(alliance_id,0) AS "allianceId",lands,people,buildings,levels,points,row_number() OVER(ORDER BY points DESC,lands DESC,id) AS rank FROM scores ORDER BY rank`)
	if err != nil {
		return nil, err
	}
	for _, row := range countries {
		if isBot, _ := row["isBot"].(bool); isBot {
			name, _ := row["name"].(string)
			id, _ := row["id"].(int64)
			row["botStyle"] = botStyleLabel(name, id)
		}
	}
	alliances, err := getList(ctx, tx, `SELECT a.id,a.name,sum(s.points)::bigint AS points,row_number() OVER(ORDER BY sum(s.points) DESC,a.id) AS rank FROM alliances a JOIN scores s ON s.alliance_id=a.id GROUP BY a.id ORDER BY rank`)
	if err != nil {
		return nil, err
	}
	return map[string]any{"countries": countries, "alliances": alliances, "final": false}, nil
}

func (g turn) citizenAction() error {
	if g.id == 0 {
		return forbidden
	}
	var in struct {
		Kind string
	}
	if !decode(g.cmd.Body, &in) || (in.Kind != "work" && in.Kind != "festival" && in.Kind != "mobilize") {
		return invalid
	}
	if err := g.require("UPDATE members SET last_action_tick=$2 WHERE tg_id=$1 AND country_id=$3 AND last_action_tick<$2", g.cmd.Actor, g.out.Tick, g.id); err != nil {
		return conflict("Личное действие уже использовано в этот игровой день.")
	}
	switch in.Kind {
	case "work":
		if err := change(g.ctx, g.tx, g.id, 2000, 500, 0); err != nil {
			return err
		}
		if err := g.exec("UPDATE countries SET happiness=least(10000,happiness+100) WHERE id=$1", g.id); err != nil {
			return err
		}
		if err := g.exec("INSERT INTO events(kind,source,gold,food) VALUES('citizen_action',$1,2000,500)", g.id); err != nil {
			return err
		}
		return g.note(g.id, "Субботник гражданина: +20 золота, +5 еды и +1% счастья.")
	case "festival":
		if err := g.exec("UPDATE countries SET happiness=least(10000,happiness+300) WHERE id=$1", g.id); err != nil {
			return err
		}
		return g.note(g.id, "Народный праздник: счастье страны выросло на +3%.")
	default:
		tag, err := g.tx.Exec(g.ctx, `UPDATE recruits SET progress=progress+100 WHERE ctid=(SELECT ctid FROM recruits WHERE country_id=$1 ORDER BY province,unit LIMIT 1)`, g.id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 1 {
			return g.note(g.id, "Ополчение: очередь найма ускорена (+100 прогресса).")
		}
		if err := g.exec("UPDATE countries SET happiness=least(10000,happiness+200) WHERE id=$1", g.id); err != nil {
			return err
		}
		return g.note(g.id, "Смотр ополчения: очереди найма нет, счастье выросло на +2%.")
	}
}

func (g turn) finishSeason() error {
	if err := g.releaseContracts("true"); err != nil {
		return err
	}
	if err := expire(g.ctx, g.tx, 1<<62); err != nil {
		return err
	}
	if err := g.exec("UPDATE groups_abroad SET return_at=0 WHERE return_at IS NOT NULL"); err != nil {
		return err
	}
	if err := g.recall(); err != nil {
		return err
	}
	standings, err := ranking(g.ctx, g.tx)
	if err != nil {
		return err
	}
	standings["final"] = true
	standings["nominations"] = computeNominations(g.ctx, g.tx)
	if err := g.exec("UPDATE world SET paused=true,final_ranking=$1", standings); err != nil {
		return err
	}
	return g.note(0, "Сезон завершён. Итоговый рейтинг опубликован.")
}
