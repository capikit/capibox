WEB     := internal/ui/web
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/capikit/capibox/internal/app.Version=$(VERSION)

.PHONY: build web runc backend release new-key sign-release templates sign-templates dev dev-web test cover cover-init limits race e2e check

build: web backend ## the panel, then the single binary in dist/capibox

web:
	cd $(WEB) && bun install --frozen-lockfile && bun run build
	go run github.com/capikit/release/cmd/pack $(WEB)/build

# The official runc binaries the build embeds (internal/runc), checked against
# the sums in the repository.
runc:
	scripts/fetch-runc.sh

backend: runc
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/capibox .

# Release binaries for Linux (amd64, arm64), named as the installer and the
# updater expect (capibox_linux_<arch>), plus SHA256SUMS. Run `make web` first.
# -buildvcs=false: the version's tag is made after GitHub builds it, and Go
# would write in the binary whether the tag is there (make sign-release compares).
# Other targets build too: make release PLATFORMS="darwin/arm64 windows/amd64".
PLATFORMS ?= linux/amd64 linux/arm64
release: runc
	mkdir -p dist/release
	: > dist/release/SHA256SUMS
	for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		name=capibox_$${os}_$${arch}$$ext; echo "building $$name"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -buildvcs=false -ldflags "$(LDFLAGS)" -o dist/release/$$name . || exit 1; \
		(cd dist/release && sha256sum $$name >> SHA256SUMS); \
	done

# Makes the key that signs the releases, only once.
new-key:
	@go run ./tools/release new-key

# Signs a published release after building the same files here (only who has the
# release key): make sign-release VERSION=v1.2.3. The version is said by who
# signs, and is never the one that git describes.
sign-release:
ifeq ($(origin VERSION),file)
	@echo 'Say which version to sign: make sign-release VERSION=v1.2.3' >&2; exit 1
else
	@go run ./tools/release sign '$(VERSION)'
endif

# After changing a template: gives their list its next number.
templates:
	go run ./scripts/templates note

# Signs and publishes the list of templates of main (only who has the release key).
sign-templates:
	@go run ./tools/release templates

dev: ## the server on :7171 (`make dev-web` in another terminal reloads the panel as it changes, on :5173)
	@test -n "$$CAPIBOX_MASTER_KEY$$CAPIBOX_MASTER_KEY_FILE" || { echo "Set CAPIBOX_MASTER_KEY first (generate one with: go run . local keygen)"; exit 1; }
	go run . local run

dev-web:
	cd $(WEB) && bun run dev

test: runc
	go test ./...

# The coverage rule (AGENTS.md): 85% of what this branch changes against
# origin/main, and a total not below .coverage-baseline.
cover: runc
	go test -coverpkg=./... -coverprofile=cover.out ./...
	$(MAKE) cover-init
	go run github.com/capikit/checks/cmd/covercheck -profile cover.out,cover-init.out -base origin/main

# What a container's init runs is counted in a second pass (cover-init.out): it
# has processes of its own, which the first does not see.
cover-init: runc
	scripts/cover-init.sh

# The container tests that need cgroups (memory, CPU and process limits, pause):
# they run here for real, and fail where a machine cannot run them.
limits: runc
	CAPIBOX_TEST_REQUIRE="engine limits" go test -count=1 -exec $(CURDIR)/scripts/with-cgroup.sh ./internal/container ./internal/orchestrator -run '^(TestLimitsHoldEachContainer|TestControls|TestLiveLimitsAndPause|TestPackVolumeInUse)$$'

# The race detector, on the packages that do several things at a time.
race: runc
	go test -race ./internal/app ./internal/autodeploy ./internal/backup ./internal/drain ./internal/events ./internal/firewall \
		./internal/jobs ./internal/orchestrator ./internal/routing ./internal/templates

# Browser tests on a throwaway server built from this tree.
e2e: build
	cd $(WEB) && CAPIBOX_BIN=$(CURDIR)/dist/capibox bun run e2e

# The quick checks. scripts/battery.sh runs all that CI runs.
check: test
	go vet ./...
	cd $(WEB) && bun run check
