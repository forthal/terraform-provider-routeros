VERSION=$(shell git describe --tags --abbrev=0)

EXT :=
ifeq ($(OS),Windows_NT)
	EXT := .exe
endif

.PHONY: docs debug

all: docs tfformat compile checksum clean

test:
	go test -timeout 30s github.com/terraform-routeros/terraform-provider-routeros

docs:
	go generate ./...
	find docs -type f -name '*.md' -exec sed -i.bak -E '/^.*__[[:alpha:]_]+__/d' {} +
	find docs -type f -name '*.md.bak' -delete

tfformat:
	terraform fmt -recursive examples/

debug:
	go generate routeros/provider.go
	go build -gcflags="all=-N -l" -o terraform-provider-routeros_${VERSION}$(EXT) main.go

compile:
	mkdir -p pkg
	echo "Removing previously built packages"
	rm -rf pkg/*
	go generate routeros/provider.go
	echo "Compiling for every OS and Platform"
	GOOS=linux GOARCH=arm go build -o terraform-provider-routeros_${VERSION} main.go
	zip pkg/terraform-provider-routeros_${VERSION}_linux_arm.zip terraform-provider-routeros_${VERSION}
	
	GOOS=linux GOARCH=arm64 go build -o terraform-provider-routeros_${VERSION} main.go
	zip pkg/terraform-provider-routeros_${VERSION}_linux_arm64.zip terraform-provider-routeros_${VERSION}

	GOOS=linux GOARCH=386 go build -o terraform-provider-routeros_${VERSION} main.go
	zip pkg/terraform-provider-routeros_${VERSION}_linux_386.zip terraform-provider-routeros_${VERSION}

	GOOS=linux GOARCH=amd64 go build -o terraform-provider-routeros_${VERSION} main.go
	zip pkg/terraform-provider-routeros_${VERSION}_linux_amd64.zip terraform-provider-routeros_${VERSION}

	GOOS=windows GOARCH=amd64 go build -o terraform-provider-routeros_${VERSION}.exe main.go
	zip pkg/terraform-provider-routeros_${VERSION}_windows_amd64.zip terraform-provider-routeros_${VERSION}.exe

	GOOS=windows GOARCH=386 go build -o terraform-provider-routeros_${VERSION}.exe main.go
	zip pkg/terraform-provider-routeros_${VERSION}_windows_386.zip terraform-provider-routeros_${VERSION}.exe

	GOOS=darwin GOARCH=amd64 go build -o terraform-provider-routeros_${VERSION} main.go
	zip pkg/terraform-provider-routeros_${VERSION}_darwin_amd64.zip terraform-provider-routeros_${VERSION}

	GOOS=darwin GOARCH=arm64 go build -o terraform-provider-routeros_${VERSION} main.go
	zip pkg/terraform-provider-routeros_${VERSION}_darwin_arm64.zip terraform-provider-routeros_${VERSION}

checksum:
	cd pkg && sha256sum *.zip > terraform-provider-routeros_${VERSION}_SHA256SUMS

clean:
	rm terraform-provider-routeros_${VERSION}

# --- Local RouterOS test environment (adr/0001-test-environment.md) ---------
#
#   make testenv-versions
#   make testenv-up [CHANNEL=stable | VERSION=7.25.3] [ARCH=x86_64|arm64] [NAME=...] [PACKAGES=all|none|a,b,...]
#                   [DEVICE_MODE=container]
#   make testenv-env [NAME=...]          eval "$(make -s testenv-env)"
#   make testenv-list
#   make testacc [NAME=...] [RUN=regex] [TESTACC_TIMEOUT=120m]
#   make testenv-down [NAME=...]
#   make examples                        terraform validate of examples/ (no router)
#   make smoke [NAME=...]                terraform apply/plan/destroy on a test router
#   make schema-check                    provider attributes against the RouterOS schema
#                                        of every channel, names and types (tools/schema_changes)
#   make schema-dump [NAME=...]          syntax of every add and set argument of a test router
#                                        into tools/schema_changes/syntax/<version>.json
#   make schema-probe [NAME=...] [MENU=/a,/b]
#                                        which arguments take a list, tried on a test router
#                                        (it changes the router) into tools/schema_changes/lists; of
#                                        a MENU, also without a resource, everything the generator asks;
#                                        MENU=existing: the resources whose clearing values nobody knows;
#                                        MENU=existing-again: all resources, after a change of the probe
#   make generate                        the resources with an own part in tools/schema_changes/resources,
#                                        and the tables made from the schemas (adr/0007)
#   make own-part RESOURCE=routeros_ip_address
#                                        the own part of a resource written by hand, with the proof that the
#                                        generator makes the same schema from it (RESOURCE=all: a report)
#   make routeros-news [RELEASE=testing | RELEASE=7.25.3:7.26rc4] [ONLY="/menu argument"]
#                                        what a new RouterOS release changes for the provider, as tasks (no router)
#   make check [CHANNEL=... | VERSION=...] [SHARDS=n] [PART=1/2] [RUN=regex] [TOOL_TESTS=0] [OFFLINE=0]
#       build, vet, unit tests, examples, schema-check, then the acceptance suite and the
#       smoke test on fresh routers: without CHANNEL/VERSION on every channel
#       at once (2 routers each; only long-term and stable must pass),
#       otherwise on that version (4 routers). TOOL_TESTS=0 skips the unit
#       tests of tools/, which CI runs in tool_testing.yml. PART=1/2 runs one half of the
#       acceptance tests, OFFLINE=0 skips what needs no router. See TESTING.md.
#   make check-offline [TOOL_TESTS=0]    the part of make check that needs no router:
#   make check-static [TOOL_TESTS=0]     build, vet, tests of tools/, examples and schema-check, and
#   make check-unit [PART=1/2]           the unit tests of the provider, or one part of them
#   make check-plan [SHARDS=n] [PARTS=n] [RUN=regex]
#       which router of make check runs each test, without starting one
#   make check-arm64 [CHANNEL=... | VERSION=...]
#       the tests of arm64-only features (names ending in _arm64) and the
#       smoke test on one arm64 router, under TCG
#   make check-container [CHANNEL=... | VERSION=...]
#       the container tests on one router with device-mode container=yes
#   make ci-test RUN=regex [RELEASES=stable,7.24.8]
#       the tests that match, in CI, on the pushed commit of this branch: on long-term,
#       stable and testing, or on these channels and versions. See TESTING.md.
#
# VERSION above also names the release of this repository, so it reaches the
# tool only when given on the make command line.

TESTENV := go run ./tools/testenv
TESTENV_VARS = $(if $(CHANNEL),CHANNEL='$(CHANNEL)') \
	$(if $(filter command line,$(origin VERSION)),VERSION='$(VERSION)') \
	$(if $(ARCH),ARCH='$(ARCH)') $(if $(NAME),NAME='$(NAME)') \
	$(if $(ACCEL),ACCEL='$(ACCEL)') \
	$(if $(filter command line environment,$(origin PACKAGES)),PACKAGES='$(PACKAGES)') \
	$(if $(DEVICE_MODE),DEVICE_MODE='$(DEVICE_MODE)')
TESTACC_TIMEOUT ?= 120m
TOOL_TESTS ?= 1
OFFLINE ?= 1
RELEASES ?= long-term,stable,testing
CI_REPO := forthal/terraform-provider-routeros

# RUN is a regular expression, so the targets take it with $(value). Expanded,
# '^A$|^B$' would lose its first $ and the | (a variable of make), and make 3.81
# of macOS also drops a $ at the end: '^TestAccX$' then matches TestAccXY too.
# make would also expand what is given on its command line for the environment of
# the recipes, hence unexport; the targets name RUN in their commands. unexport
# defines a variable that is not set, so it comes after the default of RELEASES.
unexport RUN RELEASES

.PHONY: testenv-versions testenv-up testenv-env testenv-list testenv-down testacc examples smoke schema-check routeros-news \
	schema-dump schema-probe generate own-part check check-offline check-static check-unit check-plan check-arm64 check-container ci-test

testenv-versions:
	@$(TESTENV) versions

testenv-up:
	@$(TESTENV_VARS) $(TESTENV) up

testenv-env:
	@$(TESTENV_VARS) $(TESTENV) env

testenv-list:
	@$(TESTENV) list

testenv-down:
	@$(TESTENV_VARS) $(TESTENV) down

testacc:
	@set -e; envs="$$($(TESTENV_VARS) $(TESTENV) env)" || exit 1; eval "$$envs"; \
	if [ -z "$$ROS_TEST_REST_PORT" ]; then echo "testacc: no test router, run make testenv-up first" >&2; exit 1; fi; \
	echo "RouterOS $$ROS_VERSION at $$ROS_HOSTURL (api $$ROS_TEST_API_PORT, api-ssl $$ROS_TEST_APIS_PORT)"; \
	echo "TF_ACC=1 go test ./routeros -v -count=1 -timeout $(TESTACC_TIMEOUT)$(if $(value RUN), -run '$(value RUN)')"; \
	TF_ACC=1 go test ./routeros -v -count=1 -timeout $(TESTACC_TIMEOUT)$(if $(value RUN), -run '$(value RUN)')

examples:
	@$(TESTENV) examples

smoke:
	@$(TESTENV_VARS) $(TESTENV) smoke

# Tests of arm64-only features (names ending in _arm64) on arm64 CHR, under
# TCG: ZeroTier and Back to Home, which x86 CHR lacks.
check-arm64:
	@$(TESTENV_VARS) $(if $(NAME),,NAME=check-arm64) ARCH=arm64 SHARDS=1 RUN='_arm64$$' SMOKE=1 TESTACC_TIMEOUT='$(TESTACC_TIMEOUT)' $(TESTENV) check

# The container tests on a router with device-mode container=yes, which the
# routers of check do not have. A skip, as without the image, is a failure.
check-container:
	@$(TESTENV_VARS) $(if $(NAME),,NAME=check-container) DEVICE_MODE=container SHARDS=1 MUST_RUN=1 RUN='^TestAcc(ContainerTest_(basic|forms)|ContainerConfigTest_(directories|writeOnly)|UnsettableContainerFields|AppTest_basic|AppContainer(CreatedAgain|ClearFields|NewText|Catalog|Hidden|Environment(Replaced|BeforeOn)?))$$' TESTACC_TIMEOUT='$(TESTACC_TIMEOUT)' $(TESTENV) check

schema-check:
	go run ./tools/schema_changes -check long-term,stable,testing,development

# RELEASE is a version or a channel, which is compared with the release before it, or old:new.
routeros-news:
	@go run ./tools/schema_changes -news '$(subst ','\'',$(or $(value RELEASE),testing))' -f '$(subst ','\'',$(value ONLY))'

# The generator first: the others read the schemas of the provider that it writes.
generate:
	go run ./tools/schema_changes -generate all
	go run ./tools/schema_changes -keywords >/dev/null
	go run ./tools/schema_changes -write-only >/dev/null
	go run ./tools/schema_changes -list-tests

own-part:
	@test -n "$(RESOURCE)" || { echo "own-part: RESOURCE=routeros_..., or all" >&2; exit 1; }
	@if [ "$(RESOURCE)" = all ]; then dir="$$(mktemp -d)"; echo "own parts: $$dir" >&2; \
		go run ./tools/schema_changes -own-part all -own-part-out "$$dir"; \
	else go run ./tools/schema_changes -own-part '$(RESOURCE)'; fi

schema-dump schema-probe:
	@set -e; envs="$$($(TESTENV_VARS) $(TESTENV) env)" || exit 1; eval "$$envs"; \
	if [ -z "$$ROS_TEST_API_PORT" ]; then echo "$@: no test router, run make testenv-up first" >&2; exit 1; fi; \
	go run ./tools/schema_changes $(if $(filter schema-dump,$@),-syntax-dump,-list-probe$(if $(value MENU), -menu '$(subst ','\'',$(value MENU))'))

check-plan:
	@$(if $(SHARDS),SHARDS='$(SHARDS)') $(if $(PARTS),PARTS='$(PARTS)') $(if $(value RUN),RUN='$(value RUN)') $(TESTENV) plan

# CI tests what is on GitHub, so the branch has to be pushed. The quotes pass RUN
# on as it is.
ci-test:
	@set -e; run='$(subst ','\'',$(value RUN))'; branch="$$(git branch --show-current)"; \
	if [ -z "$$run" ]; then echo "ci-test: name the tests, for example RUN='^TestAccIpPoolTest'" >&2; exit 2; fi; \
	pushed="$$(git ls-remote origin "refs/heads/$$branch" | cut -f1)"; \
	if [ -z "$$branch" ] || [ "$$pushed" != "$$(git rev-parse HEAD)" ]; then \
		echo "ci-test: the last commit of this branch is not on origin, push it first" >&2; exit 1; fi; \
	if [ -n "$$(git status --porcelain)" ]; then echo "ci-test: uncommitted changes are not tested" >&2; fi; \
	gh workflow run selected_testing.yml -R $(CI_REPO) --ref "$$branch" -f run="$$run" -f releases='$(subst ','\'',$(value RELEASES))'

# All unit tests: the PART of make check is one of the acceptance tests.
check-offline: check-static
	PART= $(TESTENV) unit

check-static:
	go build ./...
	go vet ./...
	$(if $(filter 0,$(TOOL_TESTS)),@echo "TOOL_TESTS=0: skipping go test ./tools/...",go test -count=1 -timeout=20m ./tools/...)
	$(TESTENV) examples
	go run ./tools/schema_changes -check long-term,stable,testing,development

check-unit:
	$(if $(PART),PART='$(PART)') $(TESTENV) unit

check: $(if $(filter 0,$(OFFLINE)),,check-offline)
	@$(TESTENV_VARS) $(if $(PART),PART='$(PART)') TESTACC_TIMEOUT='$(TESTACC_TIMEOUT)' $(if $(SHARDS),SHARDS='$(SHARDS)') $(if $(value RUN),RUN='$(value RUN)') \
		$(TESTENV) check

# --- Static analysis (TESTING.md, "Static analysis") -------------------------
#
#   make lint [LINT_BASE=origin/main]    gofmt, the use of the shared helpers (tools/helpers)
#                                        and golangci-lint, only issues that are new since the
#                                        merge base with LINT_BASE, and a build for a 32-bit system;
#                                        CI runs this one
#   make lint-all                        golangci-lint, every issue
#   make vulncheck                       known vulnerabilities in the dependencies and in Go
#
# go run builds the tools from source and checks them against the Go checksum
# database. GOMAXPROCS=4 in front of make limits the CPUs they use.

GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
GOVULNCHECK := go run golang.org/x/vuln/cmd/govulncheck@v1.11.0
LINT_BASE ?= origin/main

.PHONY: lint lint-all vulncheck

# golangci-lint reports only on changed lines, and gofmt may want to change the
# lines next to them (alignment), so whole changed files are checked first. A
# release has programs for 32-bit systems, where an int is shorter: a number
# such as 4294967295 stops their build, and no other check builds for them.
lint:
	@files="$$(git diff --name-only --diff-filter=d --merge-base '$(LINT_BASE)' -- '*.go')" || exit 1; \
	if [ -n "$$files" ]; then unformatted="$$(gofmt -l $$files)" || exit 1; fi; \
	if [ -n "$$unformatted" ]; then echo "Not formatted, run gofmt -w on:"; echo "$$unformatted"; exit 1; fi
	go run ./tools/helpers -base '$(LINT_BASE)'
	$(GOLANGCI_LINT) run --new-from-merge-base='$(LINT_BASE)'
	GOOS=linux GOARCH=386 go build ./...

lint-all:
	$(GOLANGCI_LINT) run

vulncheck:
	$(GOVULNCHECK) ./...
