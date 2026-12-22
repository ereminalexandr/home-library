// Package platform содержит общий код для всех сервисов:
// чтение настроек, подключение к БД, миграции, HTTP-сервер.
package platform

import (
	"log/slog"
	"os"
	"strconv"
	"time"
)

// Env возвращает переменную окружения или значение по умолчанию.
func Env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

// EnvDuration читает длительность вида "5s", "2m".
func EnvDuration(key string, def time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		slog.Warn("неверная длительность в переменной, беру значение по умолчанию", "key", key, "value", v)
		return def
	}
	return d
}

// EnvBool читает true/false/1/0.
func EnvBool(key string, def bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

// SetupLogger включает JSON-логи: их удобно читать через kubectl logs и собирать в Loki.
func SetupLogger(service string) *slog.Logger {
	level := slog.LevelInfo
	if EnvBool("DEBUG", false) {
		level = slog.LevelDebug
	}
	l := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})).With("service", service)
	slog.SetDefault(l)
	return l
}
