all: build

SHELL :=/bin/bash -euEo pipefail -O inherit_errexit

comma :=,

MAKE_REQUIRED_MIN_VERSION:=4.2 # for SHELLSTATUS
GO_REQUIRED_MIN_VERSION ?=1.19

GIT_TAG ?=$(shell git describe --long --tags --abbrev=7 --match 'v[0-9]*')$(if $(filter $(.SHELLSTATUS),0),,$(error git describe failed))
GIT_TAG_SHORT ?=$(shell git describe --tags --abbrev=7 --match 'v[0-9]*')$(if $(filter $(.SHELLSTATUS),0),,$(error git describe failed))
GIT_COMMIT ?=$(shell git rev-parse --short "HEAD^{commit}" 2>/dev/null)$(if $(filter $(.SHELLSTATUS),0),,$(error git rev-parse failed))
GIT_TREE_STATE ?=$(shell ( ( [ ! -d ".git/" ] || git diff --quiet ) && echo 'clean' ) || echo 'dirty')

GO ?=go
GO_MODULE ?=$(shell $(GO) list -m)$(if $(filter $(.SHELLSTATUS),0),,$(error failed to list go module name))
GOPATH ?=$(shell $(GO) env GOPATH)
GOOS ?=$(shell $(GO) env GOOS)
GOEXE ?=$(shell $(GO) env GOEXE)
GOLANGCI_LINT ?=golangci-lint

GO_VERSION :=$(shell $(GO) version | sed -E -e 's/.*go([0-9]+.[0-9]+.[0-9]+).*/\1/')
GO_PACKAGE ?=$(shell $(GO) list -m -f '{{ .Path }}' || echo 'no_package_detected')
GO_PACKAGES ?=./...

GO_TEST_PACKAGES ?=$(GO_PACKAGES)
GO_BUILD_PACKAGES ?=./cmd/...
GO_BUILD_PACKAGES_EXPANDED ?=$(shell $(GO) list $(GO_BUILD_PACKAGES))
go_build_binaries =$(notdir $(GO_BUILD_PACKAGES_EXPANDED))
GO_BUILD_FLAGS ?=-trimpath
GO_BUILD_BINDIR ?=
GO_LD_EXTRA_FLAGS ?=
GO_TEST_PACKAGES :=./pkg/... ./cmd/...
GO_TEST_FLAGS ?=-race
GO_TEST_COUNT ?=
GO_TEST_EXTRA_FLAGS ?=
GO_TEST_ARGS ?=
GO_TEST_EXTRA_ARGS ?=
GO_TEST_E2E_EXTRA_ARGS ?=

GINKGO ?=$(GO) run ./vendor/github.com/onsi/ginkgo/v2/ginkgo
GINKGO_TEST_COUNT ?=
GINKGO_TEST_FLAGS ?=-race
GINKGO_TEST_PACKAGES ?=./test/sanity/...

define version-ldflags
-X $(1).versionFromGit="$(GIT_TAG)" \
-X $(1).commitFromGit="$(GIT_COMMIT)" \
-X $(1).gitTreeState="$(GIT_TREE_STATE)" \
-X $(1).buildDate="$(shell date -u +'%Y-%m-%dT%H:%M:%SZ')"
endef
GO_LD_FLAGS ?=-ldflags '$(strip $(call version-ldflags,$(GO_PACKAGE)/pkg/version) $(GO_LD_EXTRA_FLAGS))'

RENOVATE_CONFIG ?=./renovate.json

# $1 - required version
# $2 - current version
define is_equal_or_higher_version
$(strip $(filter $(2),$(firstword $(shell printf '%s\n%s' '$(1)' '$(2)' | sort -V -r -b))))
endef

# $1 - program name
# $2 - required version variable name
# $3 - current version string
define require_minimal_version
$(if $($(2)),\
$(if $(strip $(call is_equal_or_higher_version,$($(2)),$(3))),,$(error `$(1)` is required with minimal version "$($(2))", detected version "$(3)". You can override this check by using `make $(2):=`)),\
)
endef

ifneq "$(MAKE_REQUIRED_MIN_VERSION)" ""
$(call require_minimal_version,make,MAKE_REQUIRED_MIN_VERSION,$(MAKE_VERSION))
endif

ifneq "$(GO_REQUIRED_MIN_VERSION)" ""
$(call require_minimal_version,$(GO),GO_REQUIRED_MIN_VERSION,$(GO_VERSION))
endif

# $1 - package name
define build-package
	$(if $(GO_BUILD_BINDIR),mkdir -p '$(GO_BUILD_BINDIR)',)
	$(strip CGO_ENABLED=0 $(GO) build $(GO_BUILD_FLAGS) $(GO_LD_FLAGS) \
		$(if $(GO_BUILD_BINDIR),-o '$(GO_BUILD_BINDIR)/$(notdir $(1))$(GOEXE)',) \
	$(1))

endef

# We need to build each package separately so go build creates appropriate binaries
build:
	$(if $(strip $(GO_BUILD_PACKAGES_EXPANDED)),,$(error no packages to build: GO_BUILD_PACKAGES_EXPANDED var is empty))
	$(foreach package,$(GO_BUILD_PACKAGES_EXPANDED),$(call build-package,$(package)))
.PHONY: build

clean:
	$(RM) $(go_build_binaries)
.PHONY: clean

verify-lint:
	@$(GOLANGCI_LINT) run || \
		(echo "$(GOLANGCI_LINT) run failed. You can run \`make lint\` to automatically apply fixes for some of the issues (e.g., formatting)." && \
		exit 1)
.PHONY: verify-lint

lint:
	$(GOLANGCI_LINT) run --fix
.PHONY: lint

verify-gofmt:
	$(info Running $(GOLANGCI_LINT) fmt --diff)
	@output=$$( $(GOLANGCI_LINT) fmt --diff ); \
	if [ -n "$${output}" ]; then \
		echo "$@ failed - please run \`make update-gofmt\` to fix following files:"; \
		echo "$${output}"; \
		exit 1; \
	fi;
.PHONY: verify-gofmt

update-gofmt:
	$(info Running $(GOLANGCI_LINT) fmt)
	@$(GOLANGCI_LINT) fmt
.PHONY: update-gofmt

update-k8sio-gomod-replace:
	./hack/update-k8sio-gomod-replace.sh
.PHONY: update-k8sio-gomod-replace

update-renovate-config:
	./hack/sync-renovate-config-with-go-mod-replace.sh $(RENOVATE_CONFIG)
.PHONY: update-renovate-config

# We need to force locale so different envs sort files the same way for recursive traversals
diff :=LC_COLLATE=C diff --no-dereference -N

# setup-deps-verification sets up two copies of the project for dependency verification:
# 1. A symbolic link to the current directory (as-is)
# 2. A copy with freshly processed dependencies (updated go.mod replace directives, tidied go.mod and go.sum, and recreated vendor/)
# This allows comparing go.mod, go.sum, and vendor/ contents to ensure they are correct.
# $1 - temporary directory
define setup-deps-verification
	ln -s $(abspath ./) "$(1)"/current
	cp -R -H ./ "$(1)"/updated
	$(RM) -r "$(1)"/updated/vendor
	cd "$(1)"/updated && \
		./hack/update-k8sio-gomod-replace.sh && \
		$(GO) mod tidy && \
		$(GO) mod vendor && \
		$(GO) mod verify
endef

verify-deps: tmp_dir:=$(shell mktemp -d)
verify-deps:
	$(call setup-deps-verification,$(tmp_dir))
	@echo $(diff) "$(tmp_dir)"/{current,updated}/go.mod
	@     $(diff) "$(tmp_dir)"/{current,updated}/go.mod || ( echo '`go.mod` content is incorrect - did you run `make update-k8sio-gomod-replace` and `go mod tidy`?' && false )
	@echo $(diff) "$(tmp_dir)"/{current,updated}/go.sum
	@     $(diff) "$(tmp_dir)"/{current,updated}/go.sum || ( echo '`go.sum` content is incorrect - did you run `go mod tidy`?' && false )
	@echo $(diff) -r "$(tmp_dir)"/{current,updated}/vendor
	@     $(diff) -r "$(tmp_dir)"/{current,updated}/vendor || ( echo '`vendor/` content is incorrect - did you run `go mod vendor`?' && false )
	$(RM) -r "$(tmp_dir)"
.PHONY: verify-deps

verify-links:
	@set -euEo pipefail; broken_links=( $$( find . -type l ! -exec test -e {} \; -print ) ); \
	if [[ -n "$${broken_links[@]}" ]]; then \
		echo "The following links are broken:" > /dev/stderr; \
		ls -l --color=auto $${broken_links[@]}; \
		exit 1; \
	fi;
.PHONY: verify-links

verify-renovate-config: tmp_dir :=$(shell mktemp -d)
verify-renovate-config:
	cp $(RENOVATE_CONFIG) "$(tmp_dir)/renovate.json"
	./hack/sync-renovate-config-with-go-mod-replace.sh "$(tmp_dir)/renovate.json"
	$(diff) "$(tmp_dir)/renovate.json" $(RENOVATE_CONFIG) || (echo 'Renovate config is not up-to date. Please run `make update-renovate-config` to update it.' && false)
.PHONY: verify-renovate-config

verify: verify-gofmt verify-lint verify-links verify-renovate-config
.PHONY: verify

update: update-gofmt update-renovate-config
.PHONY: update

test-sanity:
	$(GINKGO) $(GINKGO_TEST_COUNT) $(GINKGO_TEST_FLAGS) $(GINKGO_TEST_PACKAGES)
.PHONY: test-sanity

test-unit:
	$(GO) test $(GO_TEST_COUNT) $(GO_TEST_FLAGS) $(GO_TEST_EXTRA_FLAGS) $(GO_TEST_PACKAGES) $(if $(GO_TEST_ARGS)$(GO_TEST_EXTRA_ARGS),-args $(GO_TEST_ARGS) $(GO_TEST_EXTRA_ARGS))
.PHONY: test-unit

test-e2e:
	$(GO) run ./cmd/local-csi-driver-tests run $(GO_TEST_E2E_EXTRA_ARGS)
.PHONY: test-e2e

test: test-unit test-sanity
.PHONY: test

help:
	$(info The following make targets are available:)
	@$(MAKE) -f $(firstword $(MAKEFILE_LIST)) --print-data-base --question no-such-target 2>&1 | grep -v 'no-such-target' | \
	grep -v -e '^no-such-target' -e '^makefile' | \
	awk '/^[^.%][-A-Za-z0-9_]*:/	{ print substr($$1, 1, length($$1)-1) }' | sort -u
.PHONY: help

images:
	podman build --squash --format=docker -f=./images/local-csi-driver/Dockerfile -t=docker.io/scylladb/docker.io/scylladb/local-csi-driver .
	podman build --squash --format=docker -f=./images/local-csi-driver-tests/Dockerfile -t=docker.io/scylladb/docker.io/scylladb/local-csi-driver-tests .
.PHONY: images
