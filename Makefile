.PHONY: test test-go test-ts typecheck build build-agent build-server clean

test: test-go test-ts typecheck

test-go:
	go test -race ./packages/protocol/go/... ./apps/agent/... ./apps/server/...

test-ts:
	pnpm --filter @aerotest/protocol test

typecheck:
	pnpm --filter @aerotest/protocol typecheck

build: build-agent build-server

build-agent:
	mkdir -p bin
	go build -ldflags="-s -w" -o bin/aerotest-agent ./apps/agent/cmd/agent

build-server:
	mkdir -p bin
	go build -ldflags="-s -w" -o bin/aerotest-server ./apps/server/cmd/server

clean:
	rm -rf bin dist packages/protocol/ts/dist apps/web/dist
