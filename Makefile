TAGS := sqlite_fts5

.PHONY: build install test vet fmt

build:
	go build -tags $(TAGS) -o ./bin/htf .

install:
	go install -tags $(TAGS) .

test:
	go test -tags $(TAGS) ./...

vet:
	go vet -tags $(TAGS) ./...

fmt:
	gofmt -w .
