LDFLAGS ?= -ldflags "-s -w"

ARGS = $(filter-out $@,$(MAKECMDGOALS))

%:
	@:

all: run

run:
	go run $(LDFLAGS) ./cmd/tbdsh $(ARGS)

build:
	CGO_ENABLED=0 go build -trimpath $(LDFLAGS) -o tbdsh ./cmd/tbdsh

fmt:
	@go fmt ./...

test:
	@go test -race -count=1 ./...

lint:
	@golangci-lint run

clean:
	@rm -f tbdsh

install: build
	@mv tbdsh $(GOPATH)/bin/ || mv tbdsh /usr/local/bin/

.PHONY: all run build fmt test lint clean install
