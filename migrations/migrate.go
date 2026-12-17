package migrations

import (
	"context"
	_ "embed"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hegemony/internal/world"
)

//go:embed 001_world.sql
var schema string

//go:embed 002_integrity.sql
var integrity string

//go:embed 003_accounting.sql
var accounting string

//go:embed 005_admin.sql
var admin string

//go:embed 006_revision.sql
var revision string

//go:embed 007_clock.sql
var clock string

//go:embed 008_campaign.sql
var campaign string

//go:embed 009_campaign_rules.sql
var rules string

//go:embed 010_decline.sql
var decline string

//go:embed 011_gameplay_v2.sql
var gameplayV2 string

//go:embed 012_rooms.sql
var roomsSchema string

//go:embed 013_v3_features.sql
var v3Features string

//go:embed 014_chat_bans_antispam.sql
var chatBansAntispam string

//go:embed 015_avatar_url.sql
var avatarURLSchema string

//go:embed 016_profile_privacy.sql
var profilePrivacySchema string

//go:embed room_schema.sql
var roomTemplate string

var validSchemaName = regexp.MustCompile(`^room_[0-9]+$`)

func Init(ctx context.Context, p *pgxpool.Pool) (world.Map, error) {
	var m world.Map
	err := pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(7040521)"); err != nil {
			return err
		}
		var ready bool
		if err := tx.QueryRow(ctx, "SELECT to_regclass('world') IS NOT NULL").Scan(&ready); err != nil {
			return err
		}
		if !ready {
			if _, err := tx.Exec(ctx, schema); err != nil {
				return err
			}
			m = world.Generate(42)
			if _, err := tx.Exec(ctx, "INSERT INTO world(geography) VALUES ($1)", m); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "INSERT INTO provinces(id) SELECT generate_series(1,$1::integer)", len(m.Provinces)); err != nil {
				return err
			}
		} else if err := tx.QueryRow(ctx, "SELECT geography FROM world").Scan(&m); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "CREATE TABLE IF NOT EXISTS schema_versions(version integer PRIMARY KEY)"); err != nil {
			return err
		}
		for index, script := range []string{integrity, accounting} {
			tag, err := tx.Exec(ctx, "INSERT INTO schema_versions VALUES($1) ON CONFLICT DO NOTHING", index+2)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 1 {
				if _, err = tx.Exec(ctx, script); err != nil {
					return err
				}
			}
		}
		tag, err := tx.Exec(ctx, "INSERT INTO schema_versions VALUES(4) ON CONFLICT DO NOTHING")
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 1 && len(m.Provinces) == 100 {
			m = world.Expand(m)
			if _, err = tx.Exec(ctx, "INSERT INTO provinces(id) SELECT generate_series(101,$1::integer)", len(m.Provinces)); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "UPDATE world SET geography=$1", m); err != nil {
				return err
			}
		}
		for index, script := range []string{admin, revision, clock, campaign, rules, decline, gameplayV2, roomsSchema, v3Features, chatBansAntispam, avatarURLSchema, profilePrivacySchema} {
			tag, err = tx.Exec(ctx, "INSERT INTO schema_versions VALUES($1) ON CONFLICT DO NOTHING", index+5)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 1 {
				if _, err = tx.Exec(ctx, script); err != nil {
					return err
				}
				// Apply per-room upgrades to any existing room schemas when migration 13 runs in public.
				if index+5 == 13 {
					var curSchema string
					if err = tx.QueryRow(ctx, "SELECT current_schema()").Scan(&curSchema); err != nil {
						return err
					}
					if curSchema == "public" {
						rows, qerr := tx.Query(ctx, "SELECT schema_name FROM rooms WHERE schema_name IS NOT NULL")
						if qerr != nil {
							return qerr
						}
						var schemas []string
						for rows.Next() {
							var sn string
							if rows.Scan(&sn) == nil && validSchemaName.MatchString(sn) {
								schemas = append(schemas, sn)
							}
						}
						rows.Close()
						for _, sn := range schemas {
							if _, err = tx.Exec(ctx, "SET LOCAL search_path TO "+sn+", public"); err != nil {
								return err
							}
							if _, err = tx.Exec(ctx, v3Features); err != nil {
								return err
							}
						}
						if _, err = tx.Exec(ctx, "SET LOCAL search_path TO public"); err != nil {
							return err
						}
					}
				}
			}
		}
		return nil
	})
	return m, err
}

// CreateRoomSchema provisions an isolated PostgreSQL schema for a started room.
func CreateRoomSchema(ctx context.Context, tx pgx.Tx, schemaName string, m world.Map, seasonDays, tickIntervalMinutes int, nightPause bool, nextTickAt time.Time) error {
	if !validSchemaName.MatchString(schemaName) {
		return errors.New("invalid room schema name")
	}
	if _, err := tx.Exec(ctx, "CREATE SCHEMA "+schemaName); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "SET LOCAL search_path TO "+schemaName+", public"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, roomTemplate); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO world(geography, season_end_tick, tick_interval_minutes, night_pause, next_tick_at) VALUES($1,$2,$3,$4,$5)`,
		m, seasonDays, tickIntervalMinutes, nightPause, nextTickAt); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO provinces(id) SELECT generate_series(1,$1::integer)", len(m.Provinces)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE provinces p SET is_hub = true
		FROM world, jsonb_array_elements(geography->'provinces') g
		WHERE p.id = (g->>'id')::int AND g->>'modifier' = 'grand_hub'`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO frontiers(a,b,river)
		SELECT (edge->>'a')::int, (edge->>'b')::int, (edge->>'river')::boolean
		FROM world, jsonb_array_elements(geography->'borders') edge`); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "SET LOCAL search_path TO public")
	return err
}

// DropRoomSchema removes a room's isolated PostgreSQL schema if present.
func DropRoomSchema(ctx context.Context, tx pgx.Tx, schemaName string) error {
	if schemaName == "" {
		return nil
	}
	if !validSchemaName.MatchString(schemaName) {
		return errors.New("invalid room schema name")
	}
	_, err := tx.Exec(ctx, "DROP SCHEMA IF EXISTS "+schemaName+" CASCADE")
	return err
}
