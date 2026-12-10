.PHONY: test test-go test-ts typecheck build build-web build-server build-agent build-desktop pack-desktop clean

test: test-go test-ts typecheck

test-go:
	go test -race ./packages/protocol/go/... ./apps/agent/... ./apps/server/...

test-ts:
	pnpm -r test

typecheck:
	pnpm -r typecheck

build: build-server build-agent build-desktop

build-web:
	pnpm --filter @aerotest/web build
	mkdir -p apps/server/internal/webdist/dist
	find apps/server/internal/webdist/dist -mindepth 1 -maxdepth 1 ! -name '.keep' -exec rm -rf {} +
	cp -R apps/web/dist/. apps/server/internal/webdist/dist/

build-server: build-web
	mkdir -p bin
	CGO_ENABLED=0 go build -ldflags="-s -w" -o bin/aerotest-server ./apps/server/cmd/server

build-agent:
	mkdir -p bin
	CGO_ENABLED=0 go build -ldflags="-s -w" -o bin/aerotest-agent ./apps/agent/cmd/agent

build-desktop:
	pnpm --filter @aerotest/desktop build

pack-desktop: build
	pnpm --filter @aerotest/desktop run pack

clean:
	rm -rf bin dist packages/protocol/ts/dist apps/web/dist apps/desktop/dist apps/desktop/resources/bin apps/desktop/release
	find apps/server/internal/webdist/dist -mindepth 1 -maxdepth 1 ! -name '.keep' -exec rm -rf {} +
