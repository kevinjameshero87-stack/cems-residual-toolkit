VERSION ?= 1.0.0

.PHONY: all test build package clean

all: package

test:
	bash -n packaging/launcher.sh packaging/fallback-bash.sh packaging/双击运行.sh scripts/package.sh
	go test -v ./...

build:
	mkdir -p bin
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o bin/cems-doctor-linux-arm64 ./cmd/cems-doctor
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/cems-doctor-linux-amd64 ./cmd/cems-doctor

package:
	VERSION=$(VERSION) bash scripts/package.sh

clean:
	rm -rf bin dist .build-stage
