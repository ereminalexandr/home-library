# Один Dockerfile на все сервисы: какой собрать — задаёт аргумент SERVICE.
#   docker build --build-arg SERVICE=catalog -t library/catalog:0.1.0 .

# ---- этап сборки ----
FROM golang:1.24-alpine AS build
WORKDIR /src
# Сначала только go.mod/go.sum: слой с зависимостями кэшируется и не пересобирается при правке кода.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG SERVICE
RUN test -n "$SERVICE" || (echo "укажите --build-arg SERVICE=..." && exit 1)
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/${SERVICE}

# ---- итоговый образ: ~10 МБ, без shell и пакетного менеджера ----
# distroless/static уже содержит корневые сертификаты (для HTTPS к Google/Open Library) и tzdata.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/app /app
# Числовой UID: Kubernetes с runAsNonRoot не может проверить пользователя, заданного именем.
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/app"]
