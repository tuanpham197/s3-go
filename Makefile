BINARY=s3video

.PHONY: run test build lint generate

run:
	go run ./main.go

build:
	go build -o $(BINARY) ./main.go

test:
	go test ./...

lint:
	go vet ./...

generate:
	sqlc generate
