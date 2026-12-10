module github.com/EricChan-dev/aerotest/apps/agent

go 1.24.0

require github.com/EricChan-dev/aerotest/packages/protocol v0.0.0

require github.com/coder/websocket v1.8.14

replace github.com/EricChan-dev/aerotest/packages/protocol => ../../packages/protocol/go
