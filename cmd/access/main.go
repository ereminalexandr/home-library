// access-service: регистрация устройств и проверка доступа (forwardAuth для Traefik).
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	"github.com/home/library/internal/access"
	"github.com/home/library/internal/platform"
)

func main() {
	platform.SetupLogger("access")
	ctx := context.Background()

	mode := platform.Env("ACCESS_MODE", access.ModeOpen)
	if mode != access.ModeOpen && mode != access.ModeWhitelist {
		slog.Error("ACCESS_MODE должен быть open или whitelist", "value", mode)
		os.Exit(1)
	}

	db, err := platform.OpenDB(ctx, platform.Env("DATABASE_URL", "postgres://library:library@localhost:5432/library_access?sslmode=disable"))
	if err != nil {
		slog.Error("БД", "err", err)
		os.Exit(1)
	}
	defer db.Close()
	if err := platform.Migrate(ctx, db, access.Migrations, "migrations"); err != nil {
		slog.Error("миграции", "err", err)
		os.Exit(1)
	}

	svc := access.New(db, access.Config{
		Mode:         mode,
		CookieName:   platform.Env("COOKIE_NAME", "lib_device"),
		CookieSecure: platform.EnvBool("COOKIE_SECURE", false),
	})
	slog.Info("режим доступа", "mode", mode)

	mux := http.NewServeMux()
	platform.AddHealth(mux, db.PingContext)
	svc.Routes(mux)
	if err := platform.Run(platform.Env("ADDR", ":8080"), mux); err != nil && err != http.ErrServerClosed {
		slog.Error("сервер", "err", err)
		os.Exit(1)
	}
}
