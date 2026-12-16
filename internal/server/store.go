package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"hegemony/internal/domain"
	"hegemony/internal/world"
)

type Server struct {
	Web             *Website
	Cache           *redis.Client
	Hub             *Hub
	BotName         string
	BotToken        string
	TelegramPlayers bool
	Pool            *pgxpool.Pool
	Map             world.Map
	roomMaps        sync.Map

	clock func() time.Time
	Admin AdminConfig
	Dump  func(context.Context, string, string) error
}

type receipt struct {
	Invite *invitation `json:"invite,omitempty"`
	Tick   int64       `json:"tick"`
	ID     int64       `json:"id,omitempty"`
}

type problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Status  int    `json:"-"`
}

func (p problem) Error() string { return p.Message }

var invalid = problem{"invalid", "Проверьте параметры команды.", 400}
var forbidden = problem{"forbidden", "Для этого действия нужны другие права.", 403}
var missing = problem{"not_found", "Провинция не найдена.", 404}

type command struct {
	Revision    int64
	Actor       int64
	Action, Key string
	Body        []byte
	Hash        [32]byte
	Province    int
}

func (s *Server) execute(ctx context.Context, cmd command) (receipt, error) {
	var result receipt
	var err error
	var newRev int64
	rm := roomFrom(ctx)
	for attempt := range 5 {
		result = receipt{}
		newRev = 0
		err = pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.Serializable}, func(tx pgx.Tx) error {
			if err := s.setRoomPath(ctx, tx); err != nil {
				return err
			}
			var paused bool
			var next time.Time
			if err := tx.QueryRow(ctx, "SELECT tick,paused,next_tick_at,revision FROM world FOR UPDATE").Scan(&result.Tick, &paused, &next, &cmd.Revision); err != nil {
				return err
			}
			var prev []byte
			err := tx.QueryRow(ctx, "SELECT fingerprint,receipt FROM audit_logs WHERE tg_id=$1 AND key=$2", cmd.Actor, cmd.Key).Scan(&prev, &result)
			if err == nil {
				if !bytes.Equal(prev, cmd.Hash[:]) {
					return problem{"key_reused", "Этот ключ уже использован для другой команды.", 409}
				}
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			nightPause := true
			if rm != nil {
				nightPause = rm.NightPause
			}
			if err := statusWithNight(s.now(), next, paused, nightPause).blocked(); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "SELECT set_config('game.tick',$1,true),set_config('game.reason',$2,true),set_config('game.command',$3,true)", fmt.Sprint(result.Tick), cmd.Action, fmt.Sprintf("%d/%s", cmd.Actor, cmd.Key)); err != nil {
				return err
			}
			if err := s.apply(ctx, tx, cmd, &result); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "INSERT INTO audit_logs(tick,tg_id,key,action,fingerprint,receipt) VALUES($1,$2,$3,$4,$5,$6)", result.Tick, cmd.Actor, cmd.Key, cmd.Action, cmd.Hash[:], result); err != nil {
				return err
			}
			if rm != nil {
				if err := tx.QueryRow(ctx, "SELECT revision FROM world").Scan(&newRev); err != nil {
					return err
				}
				_, err = tx.Exec(ctx, "UPDATE public.rooms SET revision=$2 WHERE id=$1", rm.ID, newRev)
			}
			return err
		})
		var db *pgconn.PgError
		if !errors.As(err, &db) {
			break
		}
		if db.Code == "23505" && db.ConstraintName == "country_colors" {
			return receipt{}, problem{"color_taken", "Этот цвет уже занят. Выберите другой.", 409}
		}
		if db.Code == "23505" && db.ConstraintName == "country_names" {
			return receipt{}, problem{"name_taken", "Это название уже занято.", 409}
		}
		if db.Code == "23505" {
			return receipt{}, conflict("Это место, имя или предложение уже занято.")
		}
		if db.Code != "40001" && db.Code != "40P01" {
			break
		}
		select {
		case <-ctx.Done():
			return receipt{}, ctx.Err()
		case <-time.After(time.Millisecond << attempt):
		}
	}
	if err == nil && rm != nil && newRev > 0 && s.Hub != nil {
		s.Hub.broadcastRoom(rm.ID, newRev)
	}
	return result, err
}

const countrySQL = `SELECT id,name,color,flag,coalesce(capital_id,0),gold,food,industry,happiness,tax_rate,borders_open,quarantine,report,hunger_days,idle_days FROM countries `

func country(ctx context.Context, tx pgx.Tx, id int64) (domain.Country, error) {
	var c domain.Country
	err := tx.QueryRow(ctx, countrySQL+"WHERE id=$1", id).Scan(&c.ID, &c.Name, &c.Color, &c.Flag, &c.CapitalID, &c.Gold, &c.Food, &c.Industry, &c.Happiness, &c.TaxRate, &c.BordersOpen, &c.Quarantine, &c.Report, &c.HungerDays, &c.IdleDays)
	return c, err
}

func (s *Server) land(ctx context.Context, id int) domain.Land {
	p := s.roomMap(ctx).Provinces[id-1]
	return domain.Land{ID: id, Terrain: p.Terrain, Modifier: p.Modifier}
}
