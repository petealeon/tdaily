VERSION ?= $(shell git describe --tags --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/petealeon/tdaily/internal/version.Version=$(VERSION)

.PHONY: build test vet race tidy clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o tdaily ./cmd/tdaily

test:
	go test ./...

vet:
	go vet ./...

race:
	go test -race ./...

tidy:
	go mod tidy

clean:
	rm -f tdaily
