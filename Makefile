.PHONY: test build build-all build-linux build-darwin build-darwin-arm64 build-windows package clean

APP_VERSION ?= dev
BIN_DIR ?= bin
DIST_DIR ?= dist

test:
	go test ./...

build:
	mkdir -p $(BIN_DIR)
	go build -ldflags "-X main.version=$(APP_VERSION)" -o $(BIN_DIR)/wowsync ./cmd/wowsync
	go build -ldflags "-X main.version=$(APP_VERSION)" -o $(BIN_DIR)/wowsync-server ./cmd/wowsync-server
	go build -ldflags "-X main.version=$(APP_VERSION)" -o $(BIN_DIR)/wowsync-gui ./cmd/wowsync-gui

build-linux:
	mkdir -p $(BIN_DIR)/linux-amd64
	GOOS=linux GOARCH=amd64 go build -ldflags "-X main.version=$(APP_VERSION)" -o $(BIN_DIR)/linux-amd64/wowsync ./cmd/wowsync
	GOOS=linux GOARCH=amd64 go build -ldflags "-X main.version=$(APP_VERSION)" -o $(BIN_DIR)/linux-amd64/wowsync-server ./cmd/wowsync-server
	GOOS=linux GOARCH=amd64 go build -ldflags "-X main.version=$(APP_VERSION)" -o $(BIN_DIR)/linux-amd64/wowsync-gui ./cmd/wowsync-gui

build-darwin:
	mkdir -p $(BIN_DIR)/darwin-amd64
	GOOS=darwin GOARCH=amd64 go build -ldflags "-X main.version=$(APP_VERSION)" -o $(BIN_DIR)/darwin-amd64/wowsync ./cmd/wowsync
	GOOS=darwin GOARCH=amd64 go build -ldflags "-X main.version=$(APP_VERSION)" -o $(BIN_DIR)/darwin-amd64/wowsync-server ./cmd/wowsync-server
	GOOS=darwin GOARCH=amd64 go build -ldflags "-X main.version=$(APP_VERSION)" -o $(BIN_DIR)/darwin-amd64/wowsync-gui ./cmd/wowsync-gui

build-darwin-arm64:
	mkdir -p $(BIN_DIR)/darwin-arm64
	GOOS=darwin GOARCH=arm64 go build -ldflags "-X main.version=$(APP_VERSION)" -o $(BIN_DIR)/darwin-arm64/wowsync ./cmd/wowsync
	GOOS=darwin GOARCH=arm64 go build -ldflags "-X main.version=$(APP_VERSION)" -o $(BIN_DIR)/darwin-arm64/wowsync-server ./cmd/wowsync-server
	GOOS=darwin GOARCH=arm64 go build -ldflags "-X main.version=$(APP_VERSION)" -o $(BIN_DIR)/darwin-arm64/wowsync-gui ./cmd/wowsync-gui

build-windows:
	mkdir -p $(BIN_DIR)/windows-amd64
	GOOS=windows GOARCH=amd64 go build -ldflags "-X main.version=$(APP_VERSION)" -o $(BIN_DIR)/windows-amd64/wowsync.exe ./cmd/wowsync
	GOOS=windows GOARCH=amd64 go build -ldflags "-X main.version=$(APP_VERSION)" -o $(BIN_DIR)/windows-amd64/wowsync-server.exe ./cmd/wowsync-server
	GOOS=windows GOARCH=amd64 go build -ldflags "-X main.version=$(APP_VERSION)" -o $(BIN_DIR)/windows-amd64/wowsync-gui.exe ./cmd/wowsync-gui

build-all: build-linux build-darwin build-darwin-arm64 build-windows

package: build-all
	./scripts/package.sh $(APP_VERSION) $(BIN_DIR) $(DIST_DIR)

clean:
	rm -rf $(BIN_DIR) $(DIST_DIR)
