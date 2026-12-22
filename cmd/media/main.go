// media-service: фотографии обложек и корешков.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/home/library/internal/media"
	"github.com/home/library/internal/platform"
)

func main() {
	platform.SetupLogger("media")

	store := &media.S3{
		BaseURL:   platform.Env("S3_URL", "http://localhost:7070"),
		Bucket:    platform.Env("S3_BUCKET", "photos"),
		Region:    platform.Env("S3_REGION", "us-east-1"),
		AccessKey: platform.Env("S3_ACCESS_KEY", ""),
		SecretKey: platform.Env("S3_SECRET_KEY", ""),
		HTTP:      &http.Client{Timeout: 30 * time.Second},
	}
	if err := store.WaitReady(context.Background(), platform.EnvDuration("S3_WAIT", 60*time.Second)); err != nil {
		slog.Error("хранилище", "err", err)
		os.Exit(1)
	}

	mux := http.NewServeMux()
	platform.AddHealth(mux, store.Ping)
	media.New(store).Routes(mux)
	if err := platform.Run(platform.Env("ADDR", ":8080"), mux); err != nil && err != http.ErrServerClosed {
		slog.Error("сервер", "err", err)
		os.Exit(1)
	}
}
