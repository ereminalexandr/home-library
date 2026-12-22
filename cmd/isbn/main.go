// isbn-service: поиск сведений о книге по ISBN в открытых источниках.
package main

import (
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/home/library/internal/isbn"
	"github.com/home/library/internal/platform"
)

func main() {
	platform.SetupLogger("isbn")

	client := &http.Client{Timeout: 8 * time.Second}
	timeout := platform.EnvDuration("LOOKUP_TIMEOUT", 10*time.Second)
	all := map[string]isbn.Provider{
		// Каталог Российской государственной библиотеки — лучший источник для русских книг.
		"rsl": isbn.NewRSL(platform.Env("RSL_URL", "https://search.rsl.ru"), timeout),
		"google": &isbn.GoogleBooks{
			BaseURL: platform.Env("GOOGLE_BOOKS_URL", "https://www.googleapis.com"),
			APIKey:  platform.Env("GOOGLE_BOOKS_API_KEY", ""),
			Client:  client,
		},
		"openlibrary": &isbn.OpenLibrary{
			BaseURL: platform.Env("OPENLIBRARY_URL", "https://openlibrary.org"),
			Client:  client,
		},
	}
	// Порядок = приоритет при слиянии ответов.
	var providers []isbn.Provider
	for _, name := range strings.Split(platform.Env("ISBN_PROVIDERS", "rsl,google,openlibrary"), ",") {
		p, ok := all[strings.TrimSpace(name)]
		if !ok {
			slog.Error("неизвестный источник в ISBN_PROVIDERS", "name", name)
			os.Exit(1)
		}
		providers = append(providers, p)
	}

	svc := isbn.NewService(providers,
		timeout,
		platform.EnvDuration("CACHE_TTL", 7*24*time.Hour))

	mux := http.NewServeMux()
	platform.AddHealth(mux, nil)
	svc.Routes(mux)
	if err := platform.Run(platform.Env("ADDR", ":8080"), mux); err != nil && err != http.ErrServerClosed {
		slog.Error("сервер", "err", err)
		os.Exit(1)
	}
}
