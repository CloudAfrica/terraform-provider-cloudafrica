default: fmt lint install generate

build:
	go build -v ./...

install: build
	go install -v ./...

lint:
	golangci-lint run

generate:
	cd tools; go generate ./...

fmt:
	gofmt -s -w -e .

test:
	go test -v -cover -timeout=120s -parallel=10 ./...

testacc:
	TF_ACC=1 go test -v -cover -timeout 120m ./...

# Acceptance tests against a real, non-production endpoint. They create billable
# resources. RUN narrows the tests, e.g. RUN='^TestAcc(VM|FirewallRule)_'.
RUN = ^TestAcc
testacc-staging:
	@for v in CLOUDAFRICA_ENDPOINT CLOUDAFRICA_TOKEN CLOUDAFRICA_TEST_OS_IMAGE_ID \
		CLOUDAFRICA_TEST_DATACENTER CLOUDAFRICA_TEST_VPC_ID CLOUDAFRICA_TEST_SSH_KEY_ID; do \
		printenv "$$v" | grep -q . || { echo "$$v is not set" >&2; exit 1; }; \
	done
	@go test -list '$(RUN)' ./internal/provider/ | grep '^TestAcc' >/dev/null || \
		{ echo "RUN='$(RUN)' selects no acceptance test" >&2; exit 1; }
	TF_ACC=1 go test -v -count=1 -timeout 120m -run '$(RUN)' ./internal/provider/

.PHONY: fmt lint test testacc testacc-staging build install generate
