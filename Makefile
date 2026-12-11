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

# devci runs this after a green run on main, in a worktree detached at that commit. It tags
# the next patch version without a GitHub release; `dagbump publish` makes the release later.
# The flags are in dagbump's README, "Staged releases".
tag-next:
	go run github.com/panyam/devloop/cmd/dagbump@v0.8.4 release --next-patch --no-github-release --allow-lagging --branch $(LOCAL_CI_BRANCH)
