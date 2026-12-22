# Короткие команды для повседневной работы. Запускать на виртуалке с k3s и Docker.
VERSION     ?= 0.2.0
WEB_VERSION ?= 0.3.0
SERVICES    := access catalog location isbn media

.PHONY: test build images web import deploy secrets status logs

test:            ## unit-тесты
	go test ./...

build:           ## собрать бинарники локально в ./bin
	CGO_ENABLED=0 go build -o bin/ ./cmd/...

images: web     ## собрать Docker-образы всех сервисов
	@for s in $(SERVICES); do \
		echo "==> $$s"; \
		docker build --provenance=false --build-arg SERVICE=$$s -t library/$$s:$(VERSION) . || exit 1; \
	done

web:             ## собрать образ интерфейса
	docker build --provenance=false -t library/web:$(WEB_VERSION) web/

import:          ## загрузить образы в containerd внутри k3s (без registry)
	@for s in $(SERVICES); do \
		echo "==> import $$s"; \
		docker save library/$$s:$(VERSION) | sudo k3s ctr images import - || exit 1; \
	done
	@echo "==> import web"
	docker save library/web:$(WEB_VERSION) | sudo k3s ctr images import -

deploy: secrets  ## применить манифесты
	kubectl apply -k deploy/k8s

# Ключи хранилища фотографий придумываем один раз прямо на виртуалке: в git они не попадают,
# запоминать их не нужно. Если Secret уже есть, ничего не меняем.
secrets:         ## создать Secret с ключами хранилища, если его ещё нет
	@kubectl apply -f deploy/k8s/namespace.yaml
	@kubectl -n library get secret storage-credentials >/dev/null 2>&1 || \
	kubectl -n library create secret generic storage-credentials \
		--from-literal=ACCESS_KEY=library \
		--from-literal=SECRET_KEY=$$(openssl rand -hex 24)

status:
	kubectl -n library get pods,svc,ingress -o wide

logs:            ## make logs S=catalog
	kubectl -n library logs -l app=$(S) --tail=100 -f
