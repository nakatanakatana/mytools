.PHONY: build build-nostr-client-frontend build-nostr-client build-otel test lint clean gen-sqlc check-sqlc gen-sqletch check-sqletch generate manifests check-litestream-manifests

BINARY_NAME=mytools
BUILD_DIR=dist

CONTROLLER_GEN_VERSION ?= v0.21.0
SQLETCH_VERSION ?= v0.0.9
CONTROLLER_GEN ?= go run sigs.k8s.io/controller-tools/cmd/controller-gen@$(CONTROLLER_GEN_VERSION)
SQLETCH ?= go run github.com/moznion/go-sqletch/cmd/sqletch@$(SQLETCH_VERSION)

build-nostr-client-frontend:
	rm -rf internal/nostrclient/web/dist/assets
	npm --prefix internal/nostrclient/web/frontend run build

build-nostr-client: build-nostr-client-frontend
	mkdir -p $(BUILD_DIR)
	go build -o ./$(BUILD_DIR)/nostr-client ./cmd/nostr-client

build: build-nostr-client-frontend
	mkdir -p $(BUILD_DIR)
	go build -o ./$(BUILD_DIR)/ ./cmd/...

build-otel:
	mkdir -p $(BUILD_DIR)
	otelc go build -o ./$(BUILD_DIR)/ ./cmd/nostr-relay ./cmd/nostr-bridge

test:
	go test -v ./...

lint:
	golangci-lint run ./...

clean:
	rm -rf $(BUILD_DIR)

gen-sqlc:
	sqlc generate

check-sqlc: gen-sqlc
	@untracked="$$(git ls-files --others --exclude-standard -- cmd/nostr-bridge/store/sqlc cmd/nostr-relay/store/sqlc internal/sandboxcontrol/automation/sqlc)"; \
	if [ -n "$$untracked" ]; then \
		echo "Untracked sqlc generated files:" >&2; \
		printf '%s\n' "$$untracked" >&2; \
		exit 1; \
	fi
	git diff --exit-code -- cmd/nostr-bridge/store/sqlc cmd/nostr-relay/store/sqlc internal/sandboxcontrol/automation/sqlc

gen-sqletch:
	$(SQLETCH) generate

check-sqletch: gen-sqletch
	$(SQLETCH) check
	@untracked="$$(git ls-files --others --exclude-standard -- cmd/nostr-relay/store/sqletch .sqletch/cache)"; \
	if [ -n "$$untracked" ]; then \
		echo "Untracked sqletch generated files:" >&2; \
		printf '%s\n' "$$untracked" >&2; \
		exit 1; \
	fi
	git diff --exit-code -- cmd/nostr-relay/store/sqletch .sqletch/cache

generate:
	$(CONTROLLER_GEN) object paths=./api/litestream/...

manifests:
	$(CONTROLLER_GEN) rbac:roleName=litestream-controller crd webhook paths="./api/litestream/...;./internal/litestream/controller/...;./internal/litestream/webhook/..." output:crd:artifacts:config=config/litestream-controller/crd/bases output:rbac:artifacts:config=config/litestream-controller/rbac output:webhook:artifacts:config=config/litestream-controller/webhook

check-litestream-manifests:
	bash scripts/check-litestream-manifests.sh
