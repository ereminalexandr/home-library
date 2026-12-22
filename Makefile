# Короткие команды для повседневной работы. Запускать на виртуалке с k3s и Docker.
VERSION  ?= 0.1.0
SERVICES := access catalog location isbn

.PHONY: test build images import deploy status logs

test:            ## unit-тесты
	go test ./...

build:           ## собрать бинарники локально в ./bin
	CGO_ENABLED=0 go build -o bin/ ./cmd/...

images:          ## собрать Docker-образы всех сервисов
	@for s in $(SERVICES); do \
		echo "==> $$s"; \
		docker build --build-arg SERVICE=$$s -t library/$$s:$(VERSION) . || exit 1; \
	done

import:          ## загрузить образы в containerd внутри k3s (без registry)
	@for s in $(SERVICES); do \
		echo "==> import $$s"; \
		docker save library/$$s:$(VERSION) | sudo k3s ctr images import - || exit 1; \
	done

deploy:          ## применить манифесты
	kubectl apply -k deploy/k8s

status:
	kubectl -n library get pods,svc,ingress -o wide

logs:            ## make logs S=catalog
	kubectl -n library logs -l app=$(S) --tail=100 -f
