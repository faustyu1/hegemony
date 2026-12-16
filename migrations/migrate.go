package migrations

import (
	"context"
	_ "embed"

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
		for index, script := range []string{admin, revision, clock, campaign, rules, decline, gameplayV2} {
			tag, err = tx.Exec(ctx, "INSERT INTO schema_versions VALUES($1) ON CONFLICT DO NOTHING", index+5)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 1 {
				if _, err = tx.Exec(ctx, script); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return m, err
}
