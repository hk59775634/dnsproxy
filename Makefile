.PHONY: all test build tidy data

all: tidy build

tidy:
	go mod tidy

build:
	./scripts/build.sh

test:
	go test ./...

data:
	./scripts/download-data.sh
