// catalog-service: книги и их выдача.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/home/library/internal/catalog"
	"github.com/home/library/internal/platform"
)

func main() {
	platform.SetupLogger("catalog")
	ctx := context.Background()

	db, err := platform.OpenDB(ctx, platform.Env("DATABASE_URL", "postgres://library:library@localhost:5432/library_catalog?sslmode=disable"))
	if err != nil {
		slog.Error("БД", "err", err)
		os.Exit(1)
	}
	defer db.Close()
	if err := platform.Migrate(ctx, db, catalog.Migrations, "migrations"); err != nil {
		slog.Error("миграции", "err", err)
		os.Exit(1)
	}

	var locations catalog.LocationChecker
	if u := platform.Env("LOCATION_URL", ""); u != "" {
		locations = &catalog.LocationClient{BaseURL: u, HTTP: &http.Client{Timeout: 3 * time.Second}}
	}

	var photos catalog.PhotoStore
	if u := platform.Env("MEDIA_URL", ""); u != "" {
		photos = &catalog.MediaClient{BaseURL: u, HTTP: &http.Client{Timeout: 3 * time.Second}}
	}

	mux := http.NewServeMux()
	platform.AddHealth(mux, db.PingContext)
	catalog.New(db, locations, photos).Routes(mux)
	if err := platform.Run(platform.Env("ADDR", ":8080"), mux); err != nil && err != http.ErrServerClosed {
		slog.Error("сервер", "err", err)
		os.Exit(1)
	}
}
