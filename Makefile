# modesdev-matcher — build helpers (Unix/macOS; on Windows use the
# commands in README.md directly)

GO ?= go
NPM ?= npm
BIN ?= modesdev-matcher
ADDR ?= 127.0.0.1:8080

.PHONY: all frontend backend build run dev test check clean

all: build

frontend:
	$(NPM) install --prefix frontend
	$(NPM) run build --prefix frontend

backend:
	CGO_ENABLED=0 $(GO) build -trimpath -o $(BIN) .

build: frontend backend

run: build
	./$(BIN) --addr $(ADDR)

# Vite dev server (port 5173, /api proxied to :8080).
# Start the backend separately first: go run . --no-open
dev:
	$(NPM) run dev --prefix frontend

test:
	$(GO) test ./...
	$(GO) run . --self-test

check: test
	$(NPM) run check --prefix frontend

clean:
	rm -f $(BIN)
	rm -rf frontend/dist/assets frontend/dist/index.html
