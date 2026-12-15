GOPROXY := https://goproxy.cn,direct

.PHONY: build test

build:
	GOPROXY=$(GOPROXY) go build -o aisuan ./cmd/aisuan

test:
	go test ./...
