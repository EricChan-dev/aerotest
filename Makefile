.PHONY: test test-go test-ts typecheck clean

test: test-go test-ts typecheck

test-go:
	go test -race -v ./packages/protocol/go/...

test-ts:
	pnpm --filter @aerotest/protocol test

typecheck:
	pnpm --filter @aerotest/protocol typecheck

clean:
	rm -rf bin dist packages/protocol/ts/dist apps/web/dist
