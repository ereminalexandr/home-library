# Короткие команды для повседневной работы. Запускать на виртуалке с k3s и Docker.
VERSION     ?= 0.1.1
WEB_VERSION ?= 0.2.1
SERVICES    := access catalog location isbn

.PHONY: test build images web import deploy status logs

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

deploy:          ## применить манифесты
	kubectl apply -k deploy/k8s

status:
	kubectl -n library get pods,svc,ingress -o wide

logs:            ## make logs S=catalog
	kubectl -n library logs -l app=$(S) --tail=100 -f
