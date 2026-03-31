.PHONY: build test fix lint cross clean

build:
	go build ./...

test:
	go test -v ./...

fix:
	go fix ./...
	go fix -newexpr ./...

lint:
	golangci-lint run

cross:
	GOOS=linux GOARCH=arm64 go build -o glowcontrol-arm64 ./cmd/glowcontrol

clean:
	rm -f glowcontrol glowcontrol-arm64
