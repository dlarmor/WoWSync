.PHONY: test build build-all build-linux build-darwin build-windows clean

APP_VERSION ?= dev
BIN_DIR ?= bin

 test:
	go test ./...

build:
	mkdir -p $(BIN_DIR)
	go build -ldflags "-X main.version=$(APP_VERSION)" -o $(BIN_DIR)/wowsync ./cmd/wowsync
	go build -ldflags "-X main.version=$(APP_VERSION)" -o $(BIN_DIR)/wowsync-server ./cmd/wowsync-server

build-linux:
	mkdir -p $(BIN_DIR)/linux-amd64
	GOOS=linux GOARCH=amd64 go build -o $(BIN_DIR)/linux-amd64/wowsync ./cmd/wowsync
	GOOS=linux GOARCH=amd64 go build -o $(BIN_DIR)/linux-amd64/wowsync-server ./cmd/wowsync-server

build-darwin:
	mkdir -p $(BIN_DIR)/darwin-amd64
	GOOS=darwin GOARCH=amd64 go build -o $(BIN_DIR)/darwin-amd64/wowsync ./cmd/wowsync
	GOOS=darwin GOARCH=amd64 go build -o $(BIN_DIR)/darwin-amd64/wowsync-server ./cmd/wowsync-server

build-windows:
	mkdir -p $(BIN_DIR)/windows-amd64
	GOOS=windows GOARCH=amd64 go build -o $(BIN_DIR)/windows-amd64/wowsync.exe ./cmd/wowsync
	GOOS=windows GOARCH=amd64 go build -o $(BIN_DIR)/windows-amd64/wowsync-server.exe ./cmd/wowsync-server

build-all: build-linux build-darwin build-windows

clean:
	rm -rf $(BIN_DIR)
