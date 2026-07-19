.PHONY: build install test race vet fmt fmt-check check

build:
	mkdir -p ./bin
	go build -o ./bin/htf .

install:
	go install .

test:
	go test ./...

race:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

fmt-check:
	test -z "$$(gofmt -l .)"

check: fmt-check vet test build
