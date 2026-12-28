.PHONY: build run test bench docker-up

build:
	mkdir -p bin
	go build -trimpath -o bin/terminal ./cmd/terminal

run: build
	./bin/terminal

test:
	go vet ./...
	go test -race -cover -v ./...

bench:
	go test -bench=. -benchmem ./internal/desk/...

docker-up:
	docker compose up --build
