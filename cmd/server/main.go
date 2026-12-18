package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"hegemony/internal/server"
	"hegemony/migrations"
)

func listen(addr string, api http.Handler, operator bool, publicHost string) {
	mux := http.NewServeMux()
	mux.Handle("/api/", api)
	mux.HandleFunc("GET /admin", func(w http.ResponseWriter, r *http.Request) {
		index, err := os.ReadFile("web/dist/index.html")
		if err != nil {
			http.Error(w, "Build web/dist first", 503)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(strings.Replace(string(index), "<html ", "<html data-operator ", 1)))
	})
	mux.Handle("/", http.FileServer(http.Dir("web/dist")))
	if operator {
		mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
			index, err := os.ReadFile("web/dist/index.html")
			if err != nil {
				http.Error(w, "Build web/dist first", 503)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write([]byte(strings.Replace(string(index), "<html ", "<html data-operator ", 1)))
		})
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		public := publicHost != "" && strings.EqualFold(r.Host, publicHost)
		if !public && !strings.HasPrefix(r.Host, "127.0.0.1:") && !strings.HasPrefix(r.Host, "localhost:") {
			http.Error(w, "Local only", 403)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self' ws: wss:; style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; frame-ancestors 'none'; base-uri 'none'")
		if public {
			w.Header().Del("X-Frame-Options")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self' ws: wss:; style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; frame-ancestors https://web.telegram.org https://*.web.telegram.org; base-uri 'none'")
			w.Header().Set("Referrer-Policy", "no-referrer")
		}
		mux.ServeHTTP(w, r)
	})
	srv := http.Server{Addr: addr, Handler: http.NewCrossOriginProtection().Handler(handler), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 2 * time.Minute, IdleTimeout: 60 * time.Second}
	log.Printf("http://%s", addr)
	log.Fatal(srv.ListenAndServe())
}

func main() {
	addr := flag.String("addr", "127.0.0.1:18087", "local game server")
	operator := flag.String("operator", "", "optional local administrator address")
	container := flag.Bool("container", false, "use isolated Podman network and published loopback ports")
	flag.Parse()
	if !strings.HasPrefix(*addr, "127.0.0.1:") || (*operator != "" && !strings.HasPrefix(*operator, "127.0.0.1:")) {
		log.Fatal("only local profiles supported")
	}
	host := "127.0.0.1"
	if *container {
		*addr = "0.0.0.0:18087"
		*operator = "0.0.0.0:18088"
		host = "db"
	}
	db := os.Getenv("DATABASE_URL")
	if db == "" {
		password := os.Getenv("POSTGRES_PASSWORD")
		port := os.Getenv("HEGEMONY_DB_PORT")
		if *container {
			port = "5432"
		} else if port == "" {
			port = "55441"
		}
		if password == "" {
			log.Fatal("set POSTGRES_PASSWORD or DATABASE_URL")
		}
		db = "postgres://" + url.UserPassword("hegemony", password).String() + "@" + host + ":" + port + "/hegemony?sslmode=disable"
	}
	ctx := context.Background()
	poolCfg, err := pgxpool.ParseConfig(db)
	if err != nil {
		log.Fatal(err)
	}
	poolCfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeDescribeExec
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	m, err := migrations.Init(ctx, pool)
	if err != nil {
		log.Fatal(err)
	}
	adminID, _ := strconv.ParseInt(os.Getenv("ADMIN_TELEGRAM_ID"), 10, 64)
	botID, _ := strconv.ParseInt(os.Getenv("TELEGRAM_BOT_ID"), 10, 64)
	config := server.AdminConfig{Mode: os.Getenv("ADMIN_MODE"), TelegramID: adminID, BotID: botID, BackupDir: ".backups"}
	if *container {
		config.BackupDir = "/backups"
	}
	app := server.Server{Pool: pool, Map: m, Admin: config}
	if err := app.InitClock(ctx); err != nil {
		log.Fatal(err)
	}
	if address := os.Getenv("VALKEY_ADDR"); address != "" {
		app.Cache = redis.NewClient(&redis.Options{Addr: address, MaxRetries: -1, DialTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second})
		defer app.Cache.Close()
	}
	app.BotToken = os.Getenv("TELEGRAM_BOT_TOKEN")
	app.TelegramPlayers = os.Getenv("PLAYER_MODE") == "telegram"
	if app.TelegramPlayers && app.BotToken == "" {
		log.Fatal("Telegram player mode needs a bot token")
	}
	var publicHost string
	if secret := os.Getenv("TELEGRAM_CLIENT_SECRET"); secret != "" {
		if err := app.ConfigureWebsite(os.Getenv("MINI_APP_URL"), secret); err != nil {
			log.Fatal(err)
		}
	}
	if app.BotToken != "" {
		if err := app.StartBot(ctx, os.Getenv("MINI_APP_URL"), os.Getenv("TELEGRAM_CHAT_ID")); err != nil {
			log.Fatal("Check Telegram configuration")
		}
	}
	if app.TelegramPlayers {
		base, _ := url.Parse(os.Getenv("MINI_APP_URL"))
		publicHost = base.Host
	}
	app.StartServices(ctx)
	if *operator != "" {
		go listen(*operator, app.Operator(), true, "")
	}
	listen(*addr, app.Handler(), false, publicHost)
}
