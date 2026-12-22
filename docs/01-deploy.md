# Этап 1. Сборка и деплой

Всё выполняется на виртуалке (`ssh admin@192.168.1.50`).

## 1. Код на виртуалку

Удобнее всего завести приватный репозиторий на GitHub/GitLab и клонировать:

```bash
git clone https://github.com/<вы>/home-library.git && cd home-library
```

Или скопировать архив через WinSCP и распаковать: `unzip home-library.zip && cd home-library`.

## 2. Пароли

Откройте `deploy/k8s/config.yaml` и замените `change-me-…` на свои пароли
(**только латинские буквы и цифры** — пароль подставляется в строку подключения).

> Пароли задаются при **первом** запуске PostgreSQL. Если поменять их позже,
> нужно поменять и в самой базе: `ALTER ROLE library PASSWORD '...'`.

Для учёбы пароль в файле — нормально. В «боевом» варианте секреты не хранят в git:
используют Sealed Secrets, SOPS или External Secrets — хорошая тема на потом.

## 3. Сборка образов

```bash
make images     # образы library/<сервис>:0.1.0 (~10 МБ каждый) и интерфейс library/web:0.2.0
make import     # передать образы из Docker в containerd внутри k3s
```

Почему `import`: k3s не видит образы Docker — у него свой containerd. Для одного узла
проще всего передать образ напрямую. Когда узлов станет три, заведём свой registry.

## 4. Деплой

```bash
make deploy                       # = kubectl apply -k deploy/k8s
kubectl -n library get pods -w    # ждём, пока все станут Running и READY 1/1 (Ctrl+C — выйти)
```

`make deploy` заодно один раз создаёт Secret `storage-credentials` со случайными ключами
хранилища фотографий. Придумывать и запоминать их не нужно, в git они не попадают.

Первым поднимается PostgreSQL. Сервисы, стартовавшие раньше, ждут базу до 60 секунд,
затем применяют миграции. Если под ушёл в `CrashLoopBackOff` — смотрите логи (ниже).

## 5. Проверка

```bash
./scripts/smoke.sh http://192.168.1.50
```

Скрипт проходит всю цепочку: без регистрации API отвечает 401, затем регистрирует
устройство, создаёт полку, ищет ISBN, загружает фото, добавляет книгу, выдаёт и возвращает её, убирает за собой.

С телефона, пока нет интерфейса: `http://192.168.1.50/auth/me` должен вернуть JSON
`{"mode":"open","registered":false}`.

## 6. Обновление после правки кода

```bash
# 1) поднять версию в Makefile (VERSION) и в deploy/k8s/kustomization.yaml (newTag)
make images import deploy
kubectl -n library rollout status deployment/catalog
```

Почему версию нужно менять: с тем же тегом Kubernetes решит, что образ не изменился,
и поды не перезапустятся. Новая версия запускает **rolling update** — новые поды
поднимаются, проходят readinessProbe, и только потом удаляются старые.

## Шпаргалка kubectl

```bash
kubectl -n library get pods,svc,ingress            # что запущено
kubectl -n library describe pod <имя>              # события пода: почему не стартует
kubectl -n library logs deploy/catalog -f          # логи одного из подов
kubectl -n library logs -l app=catalog --prefix    # логи всех подов сервиса
kubectl -n library exec -it postgres-0 -- psql -U postgres   # консоль базы
kubectl -n library rollout restart deployment/access         # перезапуск (например, после смены ConfigMap)
kubectl -n library port-forward svc/catalog 8080:8080        # сервис напрямую, в обход Ingress
kubectl top pods -n library                        # потребление ресурсов
kubectl -n library get events --sort-by=.lastTimestamp
```

Полезные эксперименты:

- `kubectl -n library delete pod -l app=catalog` — второй под продолжает отвечать, пока первый пересоздаётся.
- `kubectl -n library scale deployment/location --replicas=0` — попробуйте добавить книгу с полкой: catalog вернёт 502 «сервис мест хранения недоступен». Так выглядит зависимость между сервисами.
- `kubectl -n library delete pod postgres-0` — после перезапуска данные на месте (постоянный диск).

## Типичные проблемы

| Симптом | Причина |
|---|---|
| `ErrImageNeverPull` / `ImagePullBackOff` для `library/...` | не выполнен `make import` или тег в `kustomization.yaml` не совпадает с собранным |
| сервис в `CrashLoopBackOff`, в логах `password authentication failed` | пароль в Secret поменяли после первого запуска базы |
| `404 page not found` от Traefik | неверный путь; API живёт под `/api/...`, регистрация — под `/auth/...` |
| `media` в `CrashLoopBackOff`, в логах «жду хранилище» | не запустился под `storage-0`: `kubectl -n library describe pod storage-0` |
| `CreateContainerConfigError` у `media` или `storage-0` | нет Secret с ключами: выполните `make secrets` |
| ISBN всегда 502 | у виртуалки нет выхода в интернет или DNS: `curl -I https://openlibrary.org` |

## Бэкап базы

```bash
kubectl -n library exec postgres-0 -- pg_dumpall -U postgres > backup-$(date +%F).sql
```

Фотографии лежат отдельно, обычными файлами на диске хранилища:

```bash
kubectl -n library exec storage-0 -- tar czf - -C /data photos > photos-$(date +%F).tar.gz
```

Позже оформим это как Kubernetes CronJob.
