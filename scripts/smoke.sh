#!/usr/bin/env bash
# Сквозная проверка через Ingress: регистрация устройства → место хранения → книга → выдача.
# Запуск: ./scripts/smoke.sh http://192.168.1.50
# Нужны curl и jq (sudo apt install jq). Создаёт тестовые записи и удаляет их в конце.
set -euo pipefail
BASE=${1:-http://localhost}
JAR=$(mktemp)
trap 'rm -f "$JAR"' EXIT
c() { curl -sS -b "$JAR" -c "$JAR" -H 'Content-Type: application/json' "$@"; }
step() { echo; echo "==> $*"; }

step "Без регистрации API закрыт (ждём 401)"
code=$(curl -s -o /dev/null -w '%{http_code}' "$BASE/api/books")
echo "HTTP $code"; [ "$code" = 401 ]

step "Регистрирую устройство"
c -X POST "$BASE/auth/register" -d '{"name":"smoke-test"}' | jq -c .

step "Создаю комнату, шкаф, полку"
room=$(c -X POST "$BASE/api/locations" -d '{"kind":"room","name":"Smoke-комната"}' | jq -r .id)
cab=$(c -X POST "$BASE/api/locations" -d "{\"kind\":\"cabinet\",\"name\":\"Шкаф\",\"parent_id\":\"$room\"}" | jq -r .id)
shelf=$(c -X POST "$BASE/api/locations" -d "{\"kind\":\"shelf\",\"name\":\"Полка 1\",\"parent_id\":\"$cab\"}" | jq -r .id)
c "$BASE/api/locations/$shelf" | jq -r .path

step "Ищу книгу по ISBN в открытых источниках"
c "$BASE/api/isbn/9780306406157" | jq -c 'if .error then .error.message else {title, authors, sources} end'

step "Загружаю фото обложки (картинка 1×1)"
photo=$(echo 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==' | base64 -d \
  | curl -sS -b "$JAR" -H 'Content-Type: image/png' --data-binary @- "$BASE/api/media" | jq -r .id)
code=$(curl -s -b "$JAR" -o /dev/null -w '%{http_code} %{content_type}' "$BASE/api/media/$photo/thumb")
echo "фото $photo: $code"; [ "$code" = "200 image/jpeg" ]

step "Добавляю книгу"
book=$(c -X POST "$BASE/api/books" -d "{\"isbn\":\"978-0-306-40615-7\",\"title\":\"Smoke-книга\",\"authors\":[\"Тестов\"],\"location_id\":\"$shelf\",\"cover_photo_id\":\"$photo\"}")
echo "$book" | jq -c '{id, title, created_by, status}'
bid=$(echo "$book" | jq -r .id)

step "Выдаю и возвращаю"
loan=$(c -X POST "$BASE/api/books/$bid/loans" -d '{"borrower":"Петя"}' | jq -r .id)
c "$BASE/api/books/$bid" | jq -r .status
c -X POST "$BASE/api/loans/$loan/return" | jq -c '{borrower, returned_at}'

step "Убираю за собой"
c -X DELETE "$BASE/api/books/$bid" -o /dev/null -w 'книга: %{http_code}\n'
code=$(curl -s -b "$JAR" -o /dev/null -w '%{http_code}' "$BASE/api/media/$photo")
echo "фото удалено вместе с книгой: HTTP $code (ждём 404)"; [ "$code" = 404 ]
for id in $shelf $cab $room; do c -X DELETE "$BASE/api/locations/$id" -o /dev/null -w 'место: %{http_code}\n'; done

echo; echo "Всё работает ✔  (устройство smoke-test осталось в таблице devices — его можно удалить)"
