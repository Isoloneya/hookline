.PHONY: fmt vet test run-api run-worker

fmt:
	gofmt -l -w .

vet:
	go vet ./...

test:
	go test -race ./...
	python -m unittest discover -s tools/hooklinectl -v

run-api:
	go run ./cmd/api

run-worker:
	go run ./cmd/worker
