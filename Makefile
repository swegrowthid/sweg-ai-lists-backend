.PHONY: run build build-linux migrate-up migrate-down migrate-status sync-tools vet test mailtest

mailtest:
	go run ./cmd/mailtest -to michaellapandio04@gmail.com

run:
	go run ./cmd/api

build:
	mkdir -p dist/bin
	go build -o dist/bin/api ./cmd/api
	go build -o dist/bin/migrate ./cmd/migrate
	go build -o dist/bin/synctools ./cmd/synctools

build-linux:
	mkdir -p dist/bin
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
		go build -trimpath -ldflags "-s -w" \
		-o dist/bin/api ./cmd/api
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
		go build -trimpath -ldflags "-s -w" \
		-o dist/bin/migrate ./cmd/migrate
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
		go build -trimpath -ldflags "-s -w" \
		-o dist/bin/synctools ./cmd/synctools

migrate-up:
	go run ./cmd/migrate up

migrate-down:
	go run ./cmd/migrate down

migrate-status:
	go run ./cmd/migrate status

sync-tools:
	go run ./cmd/synctools

vet:
	go vet ./...

test:
	go test ./...
