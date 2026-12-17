package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"hegemony/internal/moderation"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

var language = problem{"language", "Проверьте текст. Уберите ругательства и скрытые знаки.", 422}
var colorPattern = regexp.MustCompile("^#[a-fA-F0-9]{6}$")

func decode(raw []byte, v any) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(v) == nil && dec.Decode(new(any)) == io.EOF
}

func (s *Server) apply(ctx context.Context, tx pgx.Tx, cmd command, result *receipt) error {
	var id int64
	var role string
	err := tx.QueryRow(ctx, "UPDATE members SET active_at=$2 WHERE tg_id=$1 RETURNING country_id,role", cmd.Actor, s.now()).Scan(&id, &role)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if id > 0 && (cmd.Action == "order" || cmd.Action == "instant_trade" || cmd.Action == "policy" || cmd.Action == "build" || cmd.Action == "ready") {
		var hiding bool
		if err := tx.QueryRow(ctx, "SELECT underground FROM countries WHERE id=$1", id).Scan(&hiding); err != nil {
			return err
		}
		if hiding {
			return forbidden
		}
	}
	switch cmd.Action {
	case "found":
		var in struct {
			Name, Color, Flag string
			ProvinceID        int
			RuinID            int64
		}
		if !decode(cmd.Body, &in) {
			return invalid
		}
		in.Name = strings.TrimSpace(in.Name)
		if utf8.RuneCountInString(in.Name) < 2 || utf8.RuneCountInString(in.Name) > 64 || (in.Flag != "stripe" && in.Flag != "diagonal" && in.Flag != "cross" && in.Flag != "diamond") ||
			!colorPattern.MatchString(in.Color) || in.ProvinceID < 1 {
			return invalid
		}
		if !moderation.Title(in.Name) {
			return language
		}
		if id != 0 {
			return problem{"already_member", "Вы уже состоите в стране.", 409}
		}
		var founded bool
		err = tx.QueryRow(ctx, previousFoundation, cmd.Actor).Scan(&founded)
		if err != nil {
			return err
		}
		if founded {
			return conflict("В этом сезоне вы уже основали страну. Можно вступить в другую.")
		}
		var taken bool
		var former int64
		err = tx.QueryRow(ctx, "SELECT country_id IS NOT NULL OR radiation>0 OR EXISTS(SELECT FROM colonies WHERE target=$1),coalesce((select former_id from ruins where province=$1),0) FROM provinces WHERE id=$1 FOR UPDATE", in.ProvinceID).Scan(&taken, &former)
		if errors.Is(err, pgx.ErrNoRows) {
			return missing
		}
		if err != nil {
			return err
		}
		if former != in.RuinID {
			return conflict("Состояние руин изменилось. Обновите карту.")
		}
		if taken {
			return problem{"occupied", "Эту провинцию уже заняли. Выберите другую.", 409}
		}
		err = tx.QueryRow(ctx, "INSERT INTO countries(name,color,flag,capital_id) VALUES($1,$2,$3,$4) RETURNING id", in.Name, in.Color, in.Flag, in.ProvinceID).Scan(&result.ID)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "UPDATE provinces SET country_id=$1,population=12,soldiers=2 WHERE id=$2", result.ID, in.ProvinceID); err != nil {
			return err
		}
		if former > 0 {
			g := turn{ctx: ctx, tx: tx, id: result.ID, out: result}
			if err := g.claimRuin(in.ProvinceID, former); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, "DELETE FROM applications WHERE actor=$1", cmd.Actor); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO members(tg_id,country_id,role,active_at) VALUES($1,$2,'owner',$3)", cmd.Actor, result.ID, s.now())
		return err
	case "order", "instant_trade", "cancel":
		if role != "owner" && role != "minister_economy" {
			return forbidden
		}
		if cmd.Action == "order" {
			return place(ctx, tx, id, cmd.Body, result)
		}
		if cmd.Action == "instant_trade" {
			return instantTrade(ctx, tx, id, cmd.Body, result)
		}
		var in struct{ Action string }
		if !decode(cmd.Body, &in) || in.Action != "cancel" {
			return invalid
		}
		return refund(ctx, tx, int64(cmd.Province), id, "cancelled")
	case "ready":
		if role == "" || role == "citizen" {
			return forbidden
		}
		var cur int64
		if err := tx.QueryRow(ctx, "SELECT ready_tick FROM countries WHERE id=$1", id).Scan(&cur); err != nil {
			return err
		}
		nextTick := result.Tick + 1
		if cur == nextTick {
			nextTick = 0
		}
		_, err = tx.Exec(ctx, "UPDATE countries SET ready_tick=$2 WHERE id=$1", id, nextTick)
		return err
	case "policy":
		if role != "owner" {
			return forbidden
		}
		var in struct {
			TaxRate     *int64
			BordersOpen *bool
		}
		if !decode(cmd.Body, &in) || in.TaxRate == nil || *in.TaxRate < 0 || *in.TaxRate > 5000 || in.BordersOpen == nil {
			return invalid
		}
		_, err = tx.Exec(ctx, "UPDATE countries SET tax_rate=$1,borders_open=$2 WHERE id=$3", *in.TaxRate, *in.BordersOpen, id)
		return err
	case "build":
		if role != "owner" && role != "minister_economy" {
			return forbidden
		}
		var in struct{ Building string }
		if !decode(cmd.Body, &in) {
			return invalid
		}
		if cmd.Province < 1 || cmd.Province > len(s.roomMap(ctx).Provinces) {
			return missing
		}
		p := s.land(ctx, cmd.Province)
		var gold int64
		err = tx.QueryRow(ctx, `SELECT p.buildings,c.gold FROM provinces p JOIN countries c ON c.id=p.country_id
    WHERE p.id=$1 AND c.id=$2 AND p.radiation=0 FOR UPDATE`, p.ID, id).Scan(&p.Buildings, &gold)
		if errors.Is(err, pgx.ErrNoRows) {
			return forbidden
		}
		if err != nil {
			return err
		}
		tech, err := advancement(ctx, tx, id)
		if err != nil {
			return err
		}
		for _, o := range p.Offers(gold, tech.effects()) {
			if o.Building != in.Building {
				continue
			}
			if o.Blocked != "" {
				return problem{o.Blocked, map[string]string{"full": "Нет свободных мест.", "funds": "Не хватает золота.", "technology": "Нужна военная доктрина III.", "limit": "Достигнут предел для этой постройки.", "terrain": "Для порта нужен берег."}[o.Blocked], 409}
			}
			if _, err = tx.Exec(ctx, "UPDATE countries SET gold=gold-$1 WHERE id=$2", o.Cost, id); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, "UPDATE provinces SET buildings=array_append(buildings,$1) WHERE id=$2", o.Building, p.ID)
			return err
		}
	default:
		return (turn{s, ctx, tx, cmd, id, role, result, s.now()}).command()
	}
	return invalid
}

const previousFoundation = `SELECT EXISTS(SELECT FROM audit_logs l WHERE tg_id=$1 AND action='found'
  AND NOT EXISTS(SELECT FROM admin_actions WHERE action='delete' AND country_id=(l.receipt->>'id')::bigint))`
