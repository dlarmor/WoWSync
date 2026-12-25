.PHONY: test build clean

test:
	go test ./...

build:
	mkdir -p bin
	go build -o bin/wowsync ./cmd/wowsync
	go build -o bin/wowsync-server ./cmd/wowsync-server

clean:
	rm -rf bin
