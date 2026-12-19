EXISTING_VERSION := $(shell git describe --abbrev=0 --tags)
NEW_VERSION := $(shell echo $(EXISTING_VERSION) | awk -F. '{print ""$$1"."$$2"."$$3 + 1}')

.PHONY: tag_and_push test test-verbose test-coverage test-coverage-html test-all integration integration-up integration-down

tag_and_push:
	git tag $(NEW_VERSION)
	git push origin $(NEW_VERSION)

# Test commands
test:
	go test ./... -v

test-verbose:
	go test ./... -v -cover

test-coverage:
	go test ./... -cover -coverprofile=coverage.out
	go tool cover -func=coverage.out

test-coverage-html:
	go test ./... -cover -coverprofile=coverage.out
	go tool cover -html=coverage.out

test-all: test-verbose test-coverage
	@echo "All tests completed successfully!"

integration-up:
	rm -rf integration/data
	mkdir -p integration/data
	cp integration/testdata/* integration/data/
	docker compose up --build -d --wait

integration-down:
	docker compose down --remove-orphans

integration: integration-up
	go test -tags=integration ./integration -count=1 -timeout 120s -v; \
	status=$$?; \
	$(MAKE) integration-down; \
	exit $$status
