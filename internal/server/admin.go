package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type adminCommand struct {
	Action       string `json:"action"`
	CountryID    int64  `json:"countryId,omitempty"`
	ExpectedTick int64  `json:"expectedTick"`
	Reason       string `json:"reason,omitempty"`
	Confirm      string `json:"confirm,omitempty"`
	Gold         int64  `json:"gold,omitempty"`
	Food         int64  `json:"food,omitempty"`
	Industry     int64  `json:"industry,omitempty"`
}

type adminResult struct {
	ID     int64  `json:"id"`
	Tick   int64  `json:"tick"`
	Backup string `json:"backup,omitempty"`
}

var validDump = regexp.MustCompile(`^world-[0-9]+-[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}\.dump$`)

func (s *Server) adminActor(w http.ResponseWriter, r *http.Request) string {
	if actor := s.Admin.actor(r.Header.Get("X-Telegram-Init-Data")); actor != "" {
		return actor
	}
	if id, err := s.profile(w, r, false); err == nil && s.isGlobalAdmin(r.Context(), id) {
		return fmt.Sprintf("telegram:%d", s.Admin.TelegramID)
	}
	return ""
}

func (s *Server) operatorRoute(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	actor := s.adminActor(w, r)
	if actor == "" {
		w.WriteHeader(403)
		json.NewEncoder(w).Encode(problem{"forbidden", "Откройте панель через Telegram с правами администратора.", 403})
		return
	}
	ctx := r.Context()
	if code := r.URL.Query().Get("room"); code != "" {
		rm, loadErr := s.loadRoom(ctx, code)
		if loadErr != nil {
			w.WriteHeader(404)
			json.NewEncoder(w).Encode(problem{"not_found", "Комната не найдена.", 404})
			return
		}
		if rm.Status == "lobby" {
			w.WriteHeader(409)
			json.NewEncoder(w).Encode(problem{"not_started", "Игра в этой комнате ещё не началась.", 409})
			return
		}
		ctx = withRoom(ctx, rm)
	}
	var result any
	var err error
	switch {
	case r.Method == "POST":
		raw, readErr := io.ReadAll(io.LimitReader(r.Body, 4097))
		key := r.Header.Get("Idempotency-Key")
		if readErr != nil || len(raw) > 4096 || !commandKey.MatchString(key) {
			err = invalid
			break
		}
		result, err = s.administer(ctx, actor, key, raw)
	case r.PathValue("name") != "":
		name := r.PathValue("name")
		if !validDump.MatchString(name) || s.Admin.BackupDir == "" {
			err = invalid
			break
		}
		file, openErr := os.Open(filepath.Join(s.Admin.BackupDir, name))
		if openErr != nil {
			err = problem{"not_found", "Копия не найдена.", 404}
			break
		}
		defer file.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", "attachment; filename="+name)
		http.ServeContent(w, r, name, time.Time{}, file)
		return
	default:
		var before int64
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if value := r.URL.Query().Get("before"); value != "" {
			before, err = strconv.ParseInt(value, 10, 64)
			if err != nil || before < 1 {
				err = invalid
				break
			}
		}
		if utf8.RuneCountInString(q) > 128 {
			err = invalid
			break
		}
		result, err = s.auditPage(ctx, before, q)
	}
	if err != nil {
		p, ok := err.(problem)
		if !ok {
			log.Printf("operator: %v", err)
			p = problem{"unavailable", "Не удалось завершить действие. Проверьте журнал.", 503}
		}
		w.WriteHeader(p.Status)
		result = p
	}
	json.NewEncoder(w).Encode(result)
}

func (s *Server) Operator() http.Handler {
	mux := http.NewServeMux()
	for _, route := range []string{"GET /api/v1/audit", "POST /api/v1/admin/actions", "GET /api/v1/admin/backups/{name}"} {
		mux.HandleFunc(route, s.operatorRoute)
	}
	return mux
}

func (s *Server) administer(ctx context.Context, actor, key string, raw []byte) (adminResult, error) {
	var out adminResult
	var cmd adminCommand
	var required struct{ ExpectedTick *int64 }
	if !decode(raw, &cmd) || json.Unmarshal(raw, &required) != nil || required.ExpectedTick == nil || cmd.ExpectedTick < 0 {
		return out, invalid
	}
	cmd.Reason = strings.TrimSpace(cmd.Reason)
	hash := sha256.Sum256(raw)
	rm := roomFrom(ctx)
	var newRev int64
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := s.setRoomPath(ctx, tx); err != nil {
			return err
		}
		var paused, finished bool
		var next time.Time
		if err := tx.QueryRow(ctx, "SELECT tick,paused,next_tick_at,final_ranking IS NOT NULL FROM world FOR UPDATE").Scan(&out.Tick, &paused, &next, &finished); err != nil {
			return err
		}
		var prior []byte
		err := tx.QueryRow(ctx, `SELECT id,tick,coalesce(backup,''),fingerprint FROM admin_actions WHERE actor=$1 AND request_key=$2`, actor, key).Scan(&out.ID, &out.Tick, &out.Backup, &prior)
		if err == nil {
			if !bytes.Equal(prior, hash[:]) {
				return problem{"key_reused", "Этот ключ уже занят.", 409}
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if finished && cmd.Action != "backup" {
			return conflict("Сезон завершён. Итоговый рейтинг зафиксирован.")
		}
		if out.Tick != cmd.ExpectedTick {
			return problem{"stale_tick", "День изменился. Обновите панель.", 409}
		}
		now := s.now()
		tickInterval := 180
		nightPause := true
		if rm != nil {
			tickInterval = rm.TickIntervalMinutes
			nightPause = rm.NightPause
		}
		phase := statusWithNight(now, next, paused, nightPause)
		scheduled := actor == "scheduler"
		at := now
		if scheduled {
			if cmd.Action != "advance" || key != slotKey(next) || phase.Phase != "processing" {
				return problem{"stale_tick", "День уже рассчитан или остановлен.", 409}
			}
			at = next
		} else if cmd.Action != "backup" {
			if phase.Phase == "processing" {
				return phase.blocked()
			}
			if nightPause && now.Hour() < 9 && cmd.Action != "pause" && cmd.Action != "resume" && cmd.Action != "finish" && !strings.HasPrefix(actor, "host:") {
				return clockState{Phase: "night"}.blocked()
			}
		}
		if cmd.Action == "advance" {
			out.Tick++
		}
		if _, err = tx.Exec(ctx, "SELECT set_config('game.tick',$1,true),set_config('game.command',$2,true)", fmt.Sprint(out.Tick), actor+"/"+key); err != nil {
			return err
		}
		switch cmd.Action {
		case "finish":
			if cmd.Confirm != "ЗАВЕРШИТЬ" || utf8.RuneCountInString(cmd.Reason) < 3 || utf8.RuneCountInString(cmd.Reason) > 200 {
				return invalid
			}
			out.Backup, err = s.backup(ctx, tx, out.Tick)
			if err != nil {
				return err
			}
			g := turn{s: s, ctx: ctx, tx: tx, out: &receipt{Tick: out.Tick}, now: now}
			if err = g.finishSeason(); err != nil {
				return err
			}
		case "pause", "resume":
			if cmd.Action == "resume" && paused {
				next = nextSlotWithInterval(now, tickInterval, nightPause)
			}
			_, err = tx.Exec(ctx, "UPDATE world SET paused=$1,next_tick_at=$2", cmd.Action == "pause", next)
		case "advance":
			if paused {
				return problem{"paused", "Сначала возобновите игру.", 409}
			}
			if _, err = tx.Exec(ctx, "SELECT set_config('game.reason','tick',true)"); err != nil {
				return err
			}
			out.Backup, err = s.backup(ctx, tx, out.Tick-1)
			if err != nil {
				return err
			}
			if scheduled || strings.HasPrefix(actor, "host:") {
				next = nextSlotWithInterval(at, tickInterval, nightPause)
			}
			if err = s.advance(ctx, tx, out.Tick, at); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, "UPDATE world SET tick=$1,next_tick_at=$2", out.Tick, next)
		case "backup":
			out.Backup, err = s.backup(ctx, tx, out.Tick)
		case "adjust", "delete":
			if cmd.CountryID <= 0 || utf8.RuneCountInString(cmd.Reason) < 3 || utf8.RuneCountInString(cmd.Reason) > 200 {
				return invalid
			}
			var name string
			err = tx.QueryRow(ctx, "SELECT name FROM countries WHERE id=$1 AND archived_at IS NULL FOR UPDATE", cmd.CountryID).Scan(&name)
			if errors.Is(err, pgx.ErrNoRows) {
				return problem{"not_found", "Страна не найдена.", 404}
			}
			if err != nil {
				return err
			}
			if cmd.Action == "adjust" {
				if cmd.Gold == 0 && cmd.Food == 0 && cmd.Industry == 0 {
					return invalid
				}
				for _, v := range []int64{cmd.Gold, cmd.Food, cmd.Industry} {
					if v < -100000000 || v > 100000000 {
						return invalid
					}
				}
				if _, err = tx.Exec(ctx, "SELECT set_config('game.reason','admin_adjust',true)"); err != nil {
					return err
				}
				err = change(ctx, tx, cmd.CountryID, cmd.Gold, cmd.Food, cmd.Industry)
			} else {
				if cmd.Confirm != name {
					return problem{"confirmation", "Введите точное название страны.", 409}
				}
				out.Backup, err = s.backup(ctx, tx, out.Tick)
				if err == nil {
					err = removeCountry(ctx, tx, cmd.CountryID)
				}
			}
		default:
			return invalid
		}
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO admin_actions(actor,request_key,fingerprint,tick,action,country_id,details,backup)
   VALUES($1,$2,$3,$4,$5,NULLIF($6::bigint,0),$7,NULLIF($8,'')) RETURNING id`, actor, key, hash[:], out.Tick, cmd.Action, cmd.CountryID, cmd, out.Backup).Scan(&out.ID); err != nil {
			return err
		}
		if rm != nil {
			var curTick int64
			var curPaused, nowFinished bool
			var curNext time.Time
			if err := tx.QueryRow(ctx, "SELECT tick,paused,next_tick_at,revision,final_ranking IS NOT NULL FROM world").Scan(&curTick, &curPaused, &curNext, &newRev, &nowFinished); err != nil {
				return err
			}
			newStatus := "running"
			if nowFinished {
				newStatus = "finished"
			}
			_, err = tx.Exec(ctx, `UPDATE public.rooms SET tick=$2, paused=$3, next_tick_at=$4, revision=$5, status=$6,
				finished_at=CASE WHEN $6='finished' AND finished_at IS NULL THEN now() ELSE finished_at END
				WHERE id=$1`, rm.ID, curTick, curPaused, curNext, newRev, newStatus)
			return err
		}
		return nil
	})
	if err == nil && rm != nil && newRev > 0 && s.Hub != nil {
		s.Hub.broadcastRoom(rm.ID, newRev)
	}
	return out, err
}

func removeCountry(ctx context.Context, tx pgx.Tx, id int64) error {
	var tick int64
	if err := tx.QueryRow(ctx, "SELECT tick FROM world").Scan(&tick); err != nil {
		return err
	}
	g := turn{ctx: ctx, tx: tx, out: &receipt{Tick: tick}}
	return g.archiveCountry(id, "")
}
func (g turn) archiveCountry(id int64, cause string) error {
	if err := g.detach(id); err != nil {
		return err
	}
	reason := "admin_delete"
	if cause != "" {
		reason = "collapse"
	}
	if err := g.exec("SELECT set_config('game.reason',$1,true)", reason); err != nil {
		return err
	}
	for _, sql := range []string{
		"DELETE FROM members WHERE country_id=$1",
		"UPDATE provinces SET country_id=NULL,population=0,soldiers=0,tanks=0,cruisers=0,moved='{0,0,0}',growth=0,radiation=0,buildings='{}' WHERE country_id=$1",
	} {
		if err := g.exec(sql, id); err != nil {
			return err
		}
	}
	return g.exec("UPDATE countries SET archived_at=now(),capital_id=NULL,gold=0,food=0,industry=0,collapse_reason=nullif($2,'') WHERE id=$1", id, cause)
}
