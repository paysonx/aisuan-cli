GOPROXY := https://goproxy.cn,direct

.PHONY: build test web-build

build:
	GOPROXY=$(GOPROXY) go build -o aisuan ./cmd/aisuan

test:
	go test ./...

web-build:
	cd web && npm ci && npm run build
