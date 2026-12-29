PORT ?= 8080

.PHONY: dev build web image images import volume secret deploy password open check test clean

# The web app is embedded in the binary, so it is built first.
VERSION ?= dev
GO_BUILD = CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$(VERSION)"
build: web
	$(GO_BUILD) -o bin/portal ./cmd/portal

# Runs the portal here, on http://127.0.0.1:8080, against the current context
# of kt and as its identity. Its users and log are kept in .dev.
dev: build
	@config="$${KONTINER_CONFIG:-$$HOME/.kontiner/config.json}"; \
	context=$$(node -e 'const c = JSON.parse(fs.readFileSync(process.argv[1])), x = c.contexts?.[c.current]; \
		if (!x) { console.error("kt has no current context: see kt context list"); process.exit(1); } \
		console.log(x.server + "\n" + path.resolve(path.dirname(process.argv[1]), x.credentials));' "$$config") || exit 1; \
	server=$$(echo "$$context" | sed -n 1p); credentials=$$(echo "$$context" | sed -n 2p); \
	if [ ! -e .dev/portal.db ] || [ -e .dev/first-admin-password ]; then echo "Sign in as admin; the first password is in .dev/first-admin-password"; fi; \
	echo "Portal for $$server"; \
	exec bin/portal --listen "127.0.0.1:$(PORT)" --server "$$server" --credentials "$$credentials" --data .dev

# The image as a file for kt image import, so no registry is needed.
image: build
	cp bin/portal "bin/portal-$$(go env GOARCH)"
	docker build --build-arg "TARGETARCH=$$(go env GOARCH)" -t kontiner-portal:local .
	docker save -o bin/portal.tar kontiner-portal:local

# What the image needs for each architecture; the release workflow packs them.
images: web
	GOARCH=amd64 $(GO_BUILD) -o bin/portal-amd64 ./cmd/portal
	GOARCH=arm64 $(GO_BUILD) -o bin/portal-arm64 ./cmd/portal

# To run the portal in a Box, as README.md explains. These use the current
# context of kt.
KT ?= kt
need = $(if $($(1)),,$(error $@ needs $(1)=$(2)))

# On the worker that will run the portal.
import: image
	sudo $(KT) image import bin/portal.tar > bin/digest
	cat bin/digest

volume:
	$(call need,WORKER,NAME)
	$(KT) volume create portal-data --node "$(WORKER)" --wait

secret:
	$(call need,IDENTITY,DIR)
	$(KT) secret set portal identity --from-file ca.crt="$(IDENTITY)/ca.crt" \
		--from-file client.crt="$(IDENTITY)/client.crt" --from-file client.key="$(IDENTITY)/client.key"

# DIGEST is what make import printed, by default the last one here.
deploy: DIGEST ?= $(shell cat bin/digest 2>/dev/null)
deploy:
	$(call need,MASTER,HOST:PORT)
	$(call need,DIGEST,sha256:... or make import first)
	mkdir -p bin
	sed -e 's|DIGEST|$(DIGEST)|' -e 's|MASTER|$(MASTER)|' box.yaml > bin/box.yaml
	$(KT) apply -f bin/box.yaml --wait

password:
	$(call need,INSTANCE,ID from kt get instances --box portal)
	$(KT) exec "$(INSTANCE)" -- /portal reset-password admin

open:
	@echo "Open http://127.0.0.1:$(PORT); Ctrl-C ends it."
	$(KT) port-forward --box portal workload/portal $(PORT):8080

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
