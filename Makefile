.PHONY: build test vet run doctor baseline fmt clean

BIN := bin/freeroute-hub

build:
	go build -o $(BIN) ./cmd/freeroute-hub

test:
	go test ./... -count=1

vet:
	go vet ./...

fmt:
	gofmt -w cmd internal

run: build
	./$(BIN) serve

doctor: build
	./$(BIN) doctor --output json

baseline: build
	./$(BIN) baseline

clean:
	rm -f $(BIN)
