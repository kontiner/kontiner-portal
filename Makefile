.PHONY: build web check test clean

# The web app is embedded in the binary, so it is built first.
build: web
	CGO_ENABLED=0 go build -o bin/portal ./cmd/portal

web: web/node_modules
	cd web && npm run build

web/node_modules: web/package-lock.json
	cd web && npm ci
	touch web/node_modules

# At most two test packages at a time: hashing passwords takes much memory.
check: web/node_modules
	test -z "$$(gofmt -l cmd internal web/*.go)"
	go vet ./...
	go test -p 2 ./...
	cd web && npm run check && npm test -- --maxWorkers=2

clean:
	rm -rf bin
