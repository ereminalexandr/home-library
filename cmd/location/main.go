// location-service: места хранения (комнаты, шкафы, полки).
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/home/library/internal/location"
	"github.com/home/library/internal/platform"
)

func main() {
	platform.SetupLogger("location")
	ctx := context.Background()

	db, err := platform.OpenDB(ctx, platform.Env("DATABASE_URL", "postgres://library:library@localhost:5432/library_location?sslmode=disable"))
	if err != nil {
		slog.Error("БД", "err", err)
		os.Exit(1)
	}
	defer db.Close()
	if err := platform.Migrate(ctx, db, location.Migrations, "migrations"); err != nil {
		slog.Error("миграции", "err", err)
		os.Exit(1)
	}

	var books location.BookCounter
	if u := platform.Env("CATALOG_URL", ""); u != "" {
		books = &location.CatalogClient{BaseURL: u, HTTP: &http.Client{Timeout: 3 * time.Second}}
	}

	mux := http.NewServeMux()
	platform.AddHealth(mux, db.PingContext)
	location.New(db, books).Routes(mux)
	if err := platform.Run(platform.Env("ADDR", ":8080"), mux); err != nil && err != http.ErrServerClosed {
		slog.Error("сервер", "err", err)
		os.Exit(1)
	}
}
