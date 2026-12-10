.PHONY: test test-race test-verbose lint hooks prepush ci ci-test

# Run tests
test:
	go test ./...

# Run tests with race detector (primary verification target)
test-race:
	go test -race -count=5 -timeout 150s ./...

# Run tests with verbose output and race detector
test-verbose:
	go test -race -count=5 -timeout 150s -v ./...

# Run go vet
lint:
	go vet ./...

# local-ci's pre-push hook (scripts/local-ci). It runs make prepush, or make ci when the repo's
# CI_MODE is local.
hooks:
	scripts/local-ci install-hook

prepush: test

# CI lives in scripts/ci.sh. Each GitHub job runs one make ci-<group>.
ci:
	scripts/ci.sh all
ci-test:
	scripts/ci.sh $(@:ci-%=%)
