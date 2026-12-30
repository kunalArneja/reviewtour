.PHONY: build test demo fmt vet
build:
	go build -ldflags "-X main.version=$$(git describe --tags --always --dirty)" -o bin/reviewtour ./cmd/reviewtour
test:
	go test -count=1 ./...
fmt:
	gofmt -l . && test -z "$$(gofmt -l .)"
vet:
	go vet ./...
demo: build
	./bin/reviewtour build --fixture testdata/pr_rate_limit.json --out out/demo
	./bin/reviewtour build --fixture testdata/pr_hostile.json --out out/hostile
	@echo "open out/demo/index.html and out/hostile/index.html"
