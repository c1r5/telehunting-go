.PHONY: build install deploy

build:
	mkdir -p bin
	go build -o ./bin/tghunt

install: build
	dest=$$(go env GOBIN); \
	if [ -z "$$dest" ]; then dest=$$(go env GOPATH)/bin; fi; \
	cp bin/tghunt "$$dest/"

deploy:
	docker compose up -d --force-recreate --build
