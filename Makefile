# Common tasks. Each target is a plain command you can also run by hand.
.PHONY: build test demo

build: ## build ./trysquare from this checkout
	go build -o trysquare ./cmd/trysquare

test: ## everything CI runs: vet, race tests, action script tests
	go vet ./...
	go test -race ./...
	bash scripts/action_test.sh

demo: ## the demo, in a temporary directory (under a minute)
	bash examples/demo/run.sh
