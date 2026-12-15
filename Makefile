# Image refs: segregated bundle/catalog repos by default (override if needed).
QUAY_ORG ?= mfagotto
VERSION ?= 0.2.1
QUAY_BASE ?= quay.io/$(QUAY_ORG)
IMG ?= $(QUAY_BASE)/ip-rewrite-operator:$(VERSION)
INIT_IMG ?= $(QUAY_BASE)/ip-rewrite-operator:init-$(VERSION)
BUNDLE_IMG ?= $(QUAY_BASE)/ip-rewrite-operator-bundle:$(VERSION)
CATALOG_IMG ?= $(QUAY_BASE)/ip-rewrite-operator-catalog:$(VERSION)
OPERATOR_SDK ?= ./bin/operator-sdk
OPERATOR_SDK_VERSION ?= v1.41.1

.PHONY: all
all: test build

.PHONY: build
build:
	go build -o bin/manager ./cmd/

.PHONY: test
test:
	go test ./... -count=1
	./images/init/test/test-parse-env.sh

.PHONY: fmt
fmt:
	go fmt ./...

.PHONY: vet
vet:
	go vet ./...

.PHONY: docker-build
docker-build:
	podman build -t $(IMG) -f Dockerfile .

.PHONY: docker-build-init
docker-build-init:
	podman build -t $(INIT_IMG) -f images/init/Containerfile images/init/

.PHONY: deploy
deploy:
	kubectl apply -k config/

.PHONY: undeploy
undeploy:
	kubectl delete -k config/ --ignore-not-found

.PHONY: operator-sdk
operator-sdk:
	@if [ ! -x "$(OPERATOR_SDK)" ]; then \
	  mkdir -p bin; \
	  curl -sL "https://github.com/operator-framework/operator-sdk/releases/download/$(OPERATOR_SDK_VERSION)/operator-sdk_linux_amd64" -o "$(OPERATOR_SDK)"; \
	  chmod +x "$(OPERATOR_SDK)"; \
	fi
	@$(OPERATOR_SDK) version

.PHONY: bundle
bundle:
	@echo "OLM bundle is maintained under bundle/ (CSV + CRD + webhook Service/MWC + SCC)"
	@ls -la bundle/manifests bundle/metadata

.PHONY: bundle-validate
bundle-validate: operator-sdk
	./hack/bundle-validate.sh

.PHONY: bundle-build
bundle-build:
	podman build -t $(BUNDLE_IMG) -f bundle.Dockerfile .

.PHONY: print-images
print-images:
	@echo "IMG=$(IMG)"
	@echo "INIT_IMG=$(INIT_IMG)"
	@echo "BUNDLE_IMG=$(BUNDLE_IMG)"
	@echo "CATALOG_IMG=$(CATALOG_IMG)"

.PHONY: cluster-validate
cluster-validate:
	./hack/cluster-validate.sh
