# If you update this file, please follow
# https://suva.sh/posts/well-documented-makefiles

## --------------------------------------
## General
## --------------------------------------

.DEFAULT_GOAL:=help

# Go ignores v2 release tags because the module path has no /v2 suffix.
RELEASE_TAG := $(shell git describe --tags --exact-match --match 'v[0-9]*' 2>/dev/null)

# Set DEBUGGER=1 to build debug symbols
ifeq ($(strip $(LDFLAGS)),)
BUILD_DATE := $(shell python3 -c 'import datetime, os, time; \
	print(datetime.datetime.fromtimestamp(int(os.getenv("SOURCE_DATE_EPOCH") or time.time()), \
	datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"))')
ifeq ($(BUILD_DATE),)
$(error Failed to compute BUILD_DATE)
endif
LDFLAGS := $(if $(DEBUGGER),,-s -w) \
	-X github.com/chaos-mesh/chaos-mesh/pkg/version.buildDate=$(BUILD_DATE) \
	$(if $(RELEASE_TAG),-X github.com/chaos-mesh/chaos-mesh/pkg/version.gitVersion=$(RELEASE_TAG))
endif
export LDFLAGS

export IMAGE_TAG ?= latest
export IMAGE_BUILD ?= 1

ROOT=$(shell pwd)

export IMAGE_BUILD_ENV_BUILD ?= 0
export IMAGE_DEV_ENV_BUILD ?= 0

export GOPROXY := $(if $(GOPROXY),$(GOPROXY),https://proxy.golang.org,direct)
GOENV  := CGO_ENABLED=0
CGOENV := CGO_ENABLED=1
GO     := $(GOENV) go
CGO    := $(CGOENV) go
GOTEST := USE_EXISTING_CLUSTER=false NO_PROXY="$(NO_PROXY),testhost" go test
SHELL  := bash

PACKAGE_LIST := echo $$(go list -buildvcs=false ./... | grep -vE "chaos-mesh/test|pkg/ptrace|zz_generated|vendor") $$(cd api && go list -buildvcs=false ./...)

export GO_BUILD_CACHE ?= $(ROOT)/.cache/chaos-mesh

BUILD_TAGS ?=

ifeq ($(UI),1)
	BUILD_TAGS += ui_server
endif

# See https://github.com/chaos-mesh/chaos-mesh/pull/4004 for more details.
ifeq (,$(findstring local/,$(MAKECMDGOALS)))

# Each branch should have its own image tag for build-env and dev-env
# Use := with ifeq instead of = for performance issues (simply expanded)
ifeq ($(IMAGE_BUILD_ENV_TAG),)
export IMAGE_BUILD_ENV_TAG := $(shell ./hack/env-image-tag.sh build-env)
endif
ifeq ($(IMAGE_DEV_ENV_TAG),)
export IMAGE_DEV_ENV_TAG := $(shell ./hack/env-image-tag.sh dev-env)
endif

endif

BASIC_IMAGE_ENV=IMAGE_DEV_ENV_TAG=$(IMAGE_DEV_ENV_TAG) \
	IMAGE_BUILD_ENV_TAG=$(IMAGE_BUILD_ENV_TAG) \
	IMAGE_TAG=$(IMAGE_TAG) TARGET_PLATFORM=$(TARGET_PLATFORM) \
	GO_BUILD_CACHE=$(GO_BUILD_CACHE)

RUN_IN_DEV_SHELL:=$(shell $(BASIC_IMAGE_ENV)\
	$(ROOT)/build/get_env_shell.py dev-env)
RUN_IN_BUILD_SHELL:=$(shell $(BASIC_IMAGE_ENV)\
	$(ROOT)/build/get_env_shell.py build-env)

# See https://github.com/chaos-mesh/chaos-mesh/pull/4004 for more details.
ifeq (,$(findstring local/,$(MAKECMDGOALS)))

# Include generated makefiles.
# These sub makefiles depend on RUN_IN_DEV_SHELL and RUN_IN_BUILD_SHELL, so it should be included after them.
include binary.generated.mk container-image.generated.mk

endif

include local-binary.generated.mk

export CLEAN_TARGETS :=

# The help will print out all targets with their descriptions organized bellow their categories. The categories are represented by `##@` and the target descriptions by `##`.
# The awk commands is responsible to read the entire set of makefiles included in this invocation, looking for lines of the file as xyz: ## something, and then pretty-format the target and help. Then, if there's a line with ##@ something, that gets pretty-printed as a category.
# More info over the usage of ANSI control characters for terminal formatting: https://en.wikipedia.org/wiki/ANSI_escape_code#SGR_parameters
# More info over awk command: http://linuxcommand.org/lc3_adv_awk.php
#
# Notice that we have a little modification on the awk command to support slash in the recipe name:
# origin: /^[a-zA-Z_0-9-]+:.*?##/
# modified /^[a-zA-Z_0-9\/\.-]+:.*?##/
.PHONY: help
help: ## Display this help
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make \033[36m<target>\033[0m\n"} /^[a-zA-Z_0-9\/\.-]+:.*?##/ { printf "  \033[36m%-21s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) } ' $(MAKEFILE_LIST)

##@ Code generation

.PHONY: config
config: SHELL:=$(RUN_IN_DEV_SHELL)
config: images/dev-env/.dockerbuilt ## Generate CRD manifests with controller-gen
	cd ./api ;\
		controller-gen crd:ignoreUnexportedFields=true,crdVersions=v1 rbac:roleName=manager-role paths="./..." output:crd:artifacts:config=../config/crd/bases ;\
		rm ../helm/chaos-mesh/files/crds/* ../helm/chaos-mesh-crds/files/crds/* ;\
		cp ../config/crd/bases/* ../helm/chaos-mesh/files/crds/ ;\
		cp ../config/crd/bases/* ../helm/chaos-mesh-crds/files/crds/ ;\
		for f in ../helm/chaos-mesh/files/crds/*.yaml ../helm/chaos-mesh-crds/files/crds/*.yaml; do awk '/^  annotations:$$/{print; print "    helm.sh/resource-policy: \"keep\""; next}1' "$$f" > "$$f.tmp" && mv "$$f.tmp" "$$f"; done

chaos-build: SHELL:=$(RUN_IN_DEV_SHELL)
chaos-build: bin/chaos-builder ## Generate codes for CustomResource Kinds under api/v1alpha1
	bin/chaos-builder

.PHONY: generate
generate: manifests/crd.yaml generate-deepcopy generate-client swagger_spec ## Generate codes for codebase, including CRD manifests, deepcopy files, chaos mesh controller code generation, swager spec.

.PHONY: generate-makefile
generate-makefile: ## Generate makefile (binary.generated.mk, container-image.generated.mk)
	@$(GO) run ./cmd/generate-makefile

.PHONY: generate-deepcopy
generate-deepcopy: SHELL:=$(RUN_IN_DEV_SHELL)
generate-deepcopy: chaos-build ## Generate deepcopy files for CRD Kind with controller-gen
	cd ./api ;\
		controller-gen object:headerFile=../hack/boilerplate/boilerplate.generatego.txt paths="./..." ;

CLIENT_GEN_PLURAL_EXCEPTIONS := PodChaos:podchaos,HTTPChaos:httpchaos,IOChaos:iochaos,AWSChaos:awschaos,JVMChaos:jvmchaos,StressChaos:stresschaos,AzureChaos:azurechaos,PodHttpChaos:podhttpchaos,GCPChaos:gcpchaos,NetworkChaos:networkchaos,KernelChaos:kernelchaos,TimeChaos:timechaos,BlockChaos:blockchaos,PodIOChaos:podiochaos,PodNetworkChaos:podnetworkchaos

generate-client: generate-clientset generate-informer generate-lister

generate-clientset: SHELL:=$(RUN_IN_DEV_SHELL)
generate-clientset:
	@$(GO) tool client-gen --input=github.com/chaos-mesh/chaos-mesh/api/v1alpha1 \
		--input-base= --output-dir=./pkg/client \
		--output-pkg=github.com/chaos-mesh/chaos-mesh/pkg/client/ \
		--clientset-name=versioned --go-header-file=./hack/boilerplate/boilerplate.generatego.txt \
		--fake-clientset=true \
		--plural-exceptions=$(CLIENT_GEN_PLURAL_EXCEPTIONS)

generate-lister: SHELL:=$(RUN_IN_DEV_SHELL)
generate-lister:
	@$(GO) tool lister-gen \
		github.com/chaos-mesh/chaos-mesh/api/v1alpha1 \
		--output-dir=./pkg/client/listers \
		--output-pkg=github.com/chaos-mesh/chaos-mesh/pkg/client/listers \
		--go-header-file=./hack/boilerplate/boilerplate.generatego.txt \
		--plural-exceptions=$(CLIENT_GEN_PLURAL_EXCEPTIONS)


generate-informer: SHELL:=$(RUN_IN_DEV_SHELL)
generate-informer:
	@$(GO) tool informer-gen \
		github.com/chaos-mesh/chaos-mesh/api/v1alpha1 \
		--output-dir=./pkg/client/informers \
		--output-pkg=github.com/chaos-mesh/chaos-mesh/pkg/client/informers \
		--go-header-file=./hack/boilerplate/boilerplate.generatego.txt \
		--versioned-clientset-package=github.com/chaos-mesh/chaos-mesh/pkg/client/versioned \
		--listers-package=github.com/chaos-mesh/chaos-mesh/pkg/client/listers \
		--plural-exceptions=$(CLIENT_GEN_PLURAL_EXCEPTIONS)

.PHONY: manifests/crd.yaml
manifests/crd.yaml: SHELL:=$(RUN_IN_DEV_SHELL)
manifests/crd.yaml: config ## Generate the combined CRD manifests
	kustomize build config/default > manifests/crd.yaml

.PHONY: proto
proto: SHELL:=$(RUN_IN_DEV_SHELL)
proto: images/dev-env/.dockerbuilt ## Generate .go files from .proto files
	for dir in pkg/chaosdaemon pkg/chaoskernel ; do\
		protoc -I $$dir/pb $$dir/pb/*.proto -I /usr/local/include --go_out=plugins=grpc,paths=source_relative:$$dir/pb ;\
	done

.PHONY: swagger_spec
swagger_spec: SHELL:=$(RUN_IN_DEV_SHELL)
swagger_spec: images/dev-env/.dockerbuilt ## Generate OpenAPI/Swagger spec for frontend
	swag init -g cmd/chaos-dashboard/main.go --output pkg/dashboard/swaggerdocs --pd

##@ Linters, formatters and others

check: generate vet lint fmt tidy helm-values-schema ## Run prerequisite checks for PR

.PHONY: fmt
fmt: SHELL:=$(RUN_IN_DEV_SHELL)
fmt: images/dev-env/.dockerbuilt ## Reformat go files with goimports
	find . -type f -name '*.go' \
    -not -path './.cache/**' -not -path '**/zz_generated.*.go' \
    -not -path './pkg/client/**' -not -path '**/*.pb.go' \
    -exec goimports -w -l -local github.com/chaos-mesh/chaos-mesh {} +

.PHONY: gosec-scan
gosec-scan: SHELL:=$(RUN_IN_DEV_SHELL)
gosec-scan: images/dev-env/.dockerbuilt
	gosec ./api/... ./controllers/... ./pkg/... || echo "** gosec-scan found issues (non-blocking): please check the report above; this does NOT fail the build **"

.PHONY: lint
lint: SHELL:=$(RUN_IN_DEV_SHELL)
lint: images/dev-env/.dockerbuilt ## Lint go files with revive
	revive -formatter friendly -config revive.toml $$($(PACKAGE_LIST))

.PHONY: tidy
tidy: SHELL:=$(RUN_IN_DEV_SHELL)
tidy: images/dev-env/.dockerbuilt ## Run go mod tidy in all submodules
	go mod tidy
	git diff -U --exit-code go.mod go.sum
	cd api; go mod tidy; git diff -U --exit-code go.mod go.sum
	cd e2e-test; go mod tidy; git diff -U --exit-code go.mod go.sum
	cd e2e-test/cmd/e2e_helper; go mod tidy; git diff -U --exit-code go.mod go.sum

.PHONY: vet
vet: SHELL:=$(RUN_IN_DEV_SHELL)
vet: images/dev-env/.dockerbuilt ## Lint go files with go vet in all modules
	$(CGOENV) go vet ./...
	cd api && $(CGOENV) go vet ./...
	cd e2e-test && $(CGOENV) go vet ./...
	cd e2e-test/cmd/e2e_helper && $(CGOENV) go vet ./...

helm-values-schema: SHELL:=$(RUN_IN_DEV_SHELL)
helm-values-schema: images/dev-env/.dockerbuilt
	helm schema -f helm/chaos-mesh/values.yaml --output helm/chaos-mesh/values.schema.json

helm-check: SHELL:=$(RUN_IN_DEV_SHELL)
helm-check: helm-values-schema
	helm lint helm/chaos-mesh
	helm lint helm/chaos-mesh-crds
	helm template chaos-mesh helm/chaos-mesh --namespace chaos-mesh > /dev/null
	helm template chaos-mesh helm/chaos-mesh --namespace chaos-mesh --set crds.create=false > /dev/null
	helm template chaos-mesh-crds helm/chaos-mesh-crds --namespace chaos-mesh > /dev/null

##@ Common used building targets

.PHONY: all
all: manifests/crd.yaml image ## Build all CRD yaml manifests and components container images

.PHONY: image
image: image-chaos-daemon image-chaos-mesh image-chaos-dashboard $(if $(DEBUGGER), image-chaos-dlv) ## Build container images for Chaos Mesh components (chaos-controller-manager, chaos-daemon, chaos-dashboard)

ui: pnpm_install_dependencies ## Build the frontend UI of Chaos Dashboard
ifeq (${UI},1)
	cd ui &&\
	pnpm build
	hack/embed_ui_assets.sh
endif

##@ Cleanup

.PHONY: clean
clean: clean-binary clean-image-built ## Cleanup artifacts
	rm -rf $(CLEAN_TARGETS)

##@ Tests

CLEAN_TARGETS += cover.out cover.out.tmp

coverage: SHELL:=$(RUN_IN_DEV_SHELL)
coverage: images/dev-env/.dockerbuilt ## Generate coverage report
ifeq ("$(CI)", "1")
	@bash <(curl -s https://codecov.io/bash) -f cover.out -t $(CODECOV_TOKEN)
else
	mkdir -p cover
# failpoint-disable removes generated binding sources referenced by cover.out.
	grep -v '__failpoint_binding__\.go:' cover.out | go tool cover -html=/dev/stdin -o cover/index.html
endif

GINKGO_FLAGS ?=
PAUSE_IMAGE ?= gcr.io/google-containers/pause:latest
e2e: e2e-build ## Run e2e tests in current kubernetes cluster
	./e2e-test/image/e2e/bin/ginkgo ${GINKGO_FLAGS} ./e2e-test/image/e2e/bin/e2e.test -- --e2e-image ghcr.io/chaos-mesh/e2e-helper:${IMAGE_TAG} --pause-image ${PAUSE_IMAGE}

define failpoint-ctl
	find $(ROOT)/* -type d | grep -vE "(\.git|bin|\.cache|ui)" | xargs failpoint-ctl $1
endef

.PHONY: failpoint-enable
failpoint-enable: SHELL:=$(RUN_IN_DEV_SHELL)
failpoint-enable: images/dev-env/.dockerbuilt ## Enable failpoint stub for testing
	$(call failpoint-ctl,enable)

.PHONY: failpoint-disable
failpoint-disable: SHELL:=$(RUN_IN_DEV_SHELL)
failpoint-disable: images/dev-env/.dockerbuilt ## Disable failpoint stub for testing
	$(call failpoint-ctl,disable)

.PHONY: test test-pr
test-pr: go_test_scope = pr
test-pr: test ## Run Go tests affected by the checked-out PR merge

# With -coverpkg, multiple test binaries can report the same source block.
test: SHELL:=$(RUN_IN_DEV_SHELL)
test: generate test-utils ## Run unit tests
	set -e; \
	trap '$(call failpoint-ctl,disable) || exit 1' EXIT; \
	$(call failpoint-ctl,enable); \
	packages=($$($(PACKAGE_LIST))); \
	if [[ "$(go_test_scope)" == pr ]] && \
		affected=$$(CGO_ENABLED=1 bash hack/affected-go-test-packages.sh "$${packages[@]}") && [[ -n "$$affected" ]]; then \
		mapfile -t selected <<< "$$affected"; \
		printf 'Running affected Go packages:\n%s\n' "$$affected"; \
		CGO_ENABLED=1 $(GOTEST) -p 1 "$${selected[@]}"; \
	else \
		cover_packages=$$(IFS=,; echo "$${packages[*]}"); \
		(set -o pipefail; \
			CGO_ENABLED=1 $(GOTEST) -p 1 -coverpkg "$$cover_packages" -coverprofile cover.out.tmp -covermode=atomic "$${packages[@]}" | \
			sed -u -E '/^ok[[:space:]]/s/(coverage: [0-9.]+% of statements) in [^[:space:]]+(, [^[:space:]]+)*/\1/'); \
		awk 'NR == 1 { print; next } \
			$$1 !~ /_generated\.deepcopy\.go:/ { \
				block = $$1 " " $$2; \
				if (!(block in hits)) blocks[++n] = block; \
				hits[block] += $$3; \
			} \
			END { for (i = 1; i <= n; i++) printf "%s %.0f\n", blocks[i], hits[blocks[i]] }' cover.out.tmp > cover.out; \
	fi

##@ Advanced building targets

test-utils: timer multithread_tracee pkg/time/fakeclock/fake_clock_gettime.o pkg/time/fakeclock/fake_gettimeofday.o

timer:
	$(GO) build -ldflags '$(LDFLAGS)' -o bin/test/timer ./test/cmd/timer/*.go

multithread_tracee: test/cmd/multithread_tracee/main.c
	cc test/cmd/multithread_tracee/main.c -lpthread -O2 -o ./bin/test/multithread_tracee

pnpm_install_dependencies:
ifeq (${UI},1)
	cd ui &&\
	pnpm install --frozen-lockfile
endif

watchmaker: pkg/time/fakeclock/fake_clock_gettime.o pkg/time/fakeclock/fake_gettimeofday.o
	$(CGO) build -ldflags '$(LDFLAGS)' -o bin/watchmaker ./cmd/watchmaker/...

e2e-image: image-e2e-helper ## Build e2e test helper image

enter-buildenv: SHELL:=$(shell $(BASIC_IMAGE_ENV) $(ROOT)/build/get_env_shell.py --interactive build-env)
enter-buildenv: image-build-env
	@bash

enter-devenv: SHELL:=$(shell $(BASIC_IMAGE_ENV) $(ROOT)/build/get_env_shell.py --interactive dev-env)
enter-devenv: images/dev-env/.dockerbuilt
	@bash

images/chaos-daemon/bin/pause: SHELL:=$(RUN_IN_BUILD_SHELL)
images/chaos-daemon/bin/pause: hack/pause.c images/build-env/.dockerbuilt ## Build binary pause
	cc ./hack/pause.c -o images/chaos-daemon/bin/pause

.PHONY: pkg/time/fakeclock/fake_clock_gettime.o
pkg/time/fakeclock/fake_clock_gettime.o: SHELL:=$(RUN_IN_BUILD_SHELL)
pkg/time/fakeclock/fake_clock_gettime.o: pkg/time/fakeclock/fake_clock_gettime.c images/build-env/.dockerbuilt
	[[ "$$TARGET_PLATFORM" == "arm64" ]] && CFLAGS="-mcmodel=tiny" ;\
	cc -c ./pkg/time/fakeclock/fake_clock_gettime.c -fPIE -O2 -o pkg/time/fakeclock/fake_clock_gettime.o $$CFLAGS
pkg/time/fakeclock/fake_gettimeofday.o: SHELL:=$(RUN_IN_BUILD_SHELL)
pkg/time/fakeclock/fake_gettimeofday.o: pkg/time/fakeclock/fake_gettimeofday.c images/build-env/.dockerbuilt
	[[ "$$TARGET_PLATFORM" == "arm64" ]] && CFLAGS="-mcmodel=tiny" ;\
	cc -c ./pkg/time/fakeclock/fake_gettimeofday.c -fPIE -O2 -o pkg/time/fakeclock/fake_gettimeofday.o $$CFLAGS

CLEAN_TARGETS += e2e-test/image/e2e/manifests e2e-test/image/e2e/chaos-mesh

.PHONY: e2e-test/image/e2e/manifests
e2e-test/image/e2e/manifests: ## Copy CRD manifests to e2e image build directory
	rm -rf e2e-test/image/e2e/manifests
	cp -r manifests e2e-test/image/e2e

e2e-test/image/e2e/chaos-mesh: helm/chaos-mesh ## Copy helm chart to e2e image build directory
	rm -rf e2e-test/image/e2e/chaos-mesh
	cp -r helm/chaos-mesh e2e-test/image/e2e

CLEAN_TARGETS+=e2e-test/image/e2e/bin/ginkgo
e2e-test/image/e2e/bin/ginkgo: SHELL:=$(RUN_IN_DEV_SHELL)
e2e-test/image/e2e/bin/ginkgo: images/dev-env/.dockerbuilt
	mkdir -p e2e-test/image/e2e/bin
	cp /go/bin/ginkgo e2e-test/image/e2e/bin/ginkgo

CLEAN_TARGETS+=e2e-test/image/e2e/bin/e2e.test
e2e-test/image/e2e/bin/e2e.test: SHELL:=$(RUN_IN_DEV_SHELL)
e2e-test/image/e2e/bin/e2e.test: images/dev-env/.dockerbuilt
	cd e2e-test && $(GO) test -c  -o ./image/e2e/bin/e2e.test ./e2e

CLEAN_TARGETS+=e2e-test/image/e2e/bin/e2e-gherkin.test
e2e-test/image/e2e/bin/e2e-gherkin.test: SHELL:=$(RUN_IN_DEV_SHELL)
e2e-test/image/e2e/bin/e2e-gherkin.test: images/dev-env/.dockerbuilt
	mkdir -p e2e-test/image/e2e/bin
	cd e2e-test && $(GO) test -c  -o ./image/e2e/bin/e2e-gherkin.test ./e2e-gherkin

e2e-build: e2e-test/image/e2e/bin/ginkgo e2e-test/image/e2e/bin/e2e.test e2e-test/image/e2e/bin/e2e-gherkin.test ## Build e2e test binary

.PHONY: bin/chaos-builder
bin/chaos-builder: SHELL:=$(RUN_IN_DEV_SHELL)
bin/chaos-builder: images/dev-env/.dockerbuilt
	$(CGOENV) go build -ldflags '$(LDFLAGS)' -buildvcs=false -o bin/chaos-builder ./cmd/chaos-builder/...
