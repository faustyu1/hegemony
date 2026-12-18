package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"github.com/jackc/pgx/v5"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// Export the same snapshot held by the administrative transaction. The world
// lock keeps player commands out until the archive has been checked and saved.
func (s *Server) backup(ctx context.Context, tx pgx.Tx, tick int64) (string, error) {
	var snapshot string
	if err := tx.QueryRow(ctx, "SELECT pg_export_snapshot()").Scan(&snapshot); err != nil {
		return "", err
	}
	if s.Admin.BackupDir == "" {
		return "", fmt.Errorf("backup directory missing")
	}
	if err := os.MkdirAll(s.Admin.BackupDir, 0700); err != nil {
		return "", err
	}
	var suffix [6]byte
	rand.Read(suffix[:])
	name := fmt.Sprintf("world-%d-%s-%s.dump", tick, time.Now().UTC().Format("20060102T150405Z"), hex.EncodeToString(suffix[:]))
	path := filepath.Join(s.Admin.BackupDir, name)
	tmp := path + ".part"
	defer os.Remove(tmp)
	dump := s.Dump
	if dump == nil {
		dump = s.pgDump
	}
	if err := dump(ctx, tmp, snapshot); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	return name, nil
}

func (s *Server) pgDump(ctx context.Context, path, snapshot string) error {
	cfg := s.Pool.Config().ConnConfig
	file, err := os.OpenFile(path, os.O_EXCL|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	args := []string{"--format=custom", "--no-owner", "--no-privileges", "--no-password", "--snapshot=" + snapshot}
	if rm := roomFrom(ctx); rm != nil && rm.SchemaName != "" {
		args = append(args, "--schema="+rm.SchemaName)
	} else if schema := cfg.RuntimeParams["search_path"]; schema != "" {
		args = append(args, "--schema="+schema)
	}
	dump := exec.CommandContext(ctx, "pg_dump", args...)
	dump.Env = []string{"PGHOST=" + cfg.Host, "PGPORT=" + strconv.Itoa(int(cfg.Port)), "PGUSER=" + cfg.User, "PGPASSWORD=" + cfg.Password, "PGDATABASE=" + cfg.Database}
	dump.Stdout = file
	if err = dump.Run(); err != nil {
		return fmt.Errorf("pg_dump: %w", err)
	}
	if err = file.Sync(); err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return exec.CommandContext(ctx, "pg_restore", "--list", path).Run()
}
