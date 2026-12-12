VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build web web-dev run test release docker clean

# frontend (Vite + React) -> web/dist, embedded into the binary
web:
	cd web && npm ci && npm run build

# frontend dev server with hot reload; proxies /api to a running tossr on :8080
web-dev:
	cd web && npm run dev

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o tossr ./cmd/tossr

run: build
	./tossr

test:
	go vet ./...
	go test ./...
	cd web && npm run typecheck

# static binaries for common self-hosting targets (no CGO needed)
release: web
	@mkdir -p dist
	for t in linux/amd64 linux/arm64 linux/arm/7 darwin/arm64 windows/amd64 freebsd/amd64; do \
		os=$${t%%/*}; rest=$${t#*/}; arch=$${rest%%/*}; arm=$${rest#*/}; [ "$$arm" = "$$rest" ] && arm=; \
		ext=; [ $$os = windows ] && ext=.exe; \
		out=dist/tossr-$$os-$$arch$${arm:+v$$arm}$$ext; \
		echo "-> $$out"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch GOARM=$$arm go build -trimpath -ldflags="$(LDFLAGS)" -o $$out ./cmd/tossr || exit 1; \
	done

docker:
	docker build --build-arg VERSION=$(VERSION) -t tossr:$(VERSION) -t tossr:latest .

clean:
	rm -rf tossr dist web/node_modules
	find web/dist -mindepth 1 ! -name .gitkeep -delete
