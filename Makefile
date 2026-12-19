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
	# !!! GNU Sed
	find docs -type f -exec sed -i -E '/^.*__[[:alpha:]_]+__/d' {} \;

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
#   make testenv-up [CHANNEL=stable | VERSION=7.25.3] [ARCH=x86_64|arm64] [NAME=...] [PACKAGES=container|none]
#   make testenv-env [NAME=...]          eval "$(make -s testenv-env)"
#   make testenv-list
#   make testacc [NAME=...] [RUN=regex] [TESTACC_TIMEOUT=120m]
#   make testenv-down [NAME=...]
#   make check [SHARDS=4] [CHANNEL=... | VERSION=...] [RUN=regex]
#       build, vet, unit tests, then the acceptance suite on SHARDS fresh
#       routers in parallel (tools/testenv/shards.sh); the routers are
#       removed afterwards
#
# VERSION above also names the release of this repository, so it reaches the
# tool only when given on the make command line.

TESTENV := go run ./tools/testenv
TESTENV_VARS = $(if $(CHANNEL),CHANNEL='$(CHANNEL)') \
	$(if $(filter command line,$(origin VERSION)),VERSION='$(VERSION)') \
	$(if $(ARCH),ARCH='$(ARCH)') $(if $(NAME),NAME='$(NAME)') \
	$(if $(ACCEL),ACCEL='$(ACCEL)') \
	$(if $(filter command line environment,$(origin PACKAGES)),PACKAGES='$(PACKAGES)')
TESTACC_TIMEOUT ?= 120m
SHARDS ?= 4

.PHONY: testenv-versions testenv-up testenv-env testenv-list testenv-down testacc check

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
	echo "TF_ACC=1 go test ./routeros -v -count=1 -timeout $(TESTACC_TIMEOUT)$(if $(RUN), -run '$(RUN)')"; \
	TF_ACC=1 go test ./routeros -v -count=1 -timeout $(TESTACC_TIMEOUT)$(if $(RUN), -run '$(RUN)')

check:
	go build ./...
	go vet ./...
	go test -count=1 ./tools/...
	env -u TF_ACC go test -count=1 ./routeros
	@$(TESTENV_VARS) SHARDS='$(SHARDS)' TESTACC_TIMEOUT='$(TESTACC_TIMEOUT)' $(if $(RUN),RUN='$(RUN)') tools/testenv/shards.sh
