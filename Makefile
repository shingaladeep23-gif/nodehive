# NodeHive Sprint-1 tooling. Windows local dev: use demo.ps1 instead of `make demo`.
GO ?= go

.PHONY: build test te0 demo fmt vet

build:
	$(GO) build ./...

fmt:
	gofmt -l .

vet:
	$(GO) vet ./...

test:
	$(GO) test ./controlplane/... ./mockhived/...

# TE-0 suite incl. the mockhived-to-RUNNING merge gate. Needs DATABASE_URL.
te0:
	$(GO) test ./qa/e2e -v -timeout 10m

# S1.9 demo: postgres in docker -> full journey -> teardown. < 5 min.
demo:
	docker run -d --rm --name nodehive-demo-pg -p 5499:5432 \
		-e POSTGRES_PASSWORD=nodehive -e POSTGRES_DB=nodehive postgres:16
	until docker exec nodehive-demo-pg pg_isready -U postgres >/dev/null 2>&1; do sleep 1; done
	DATABASE_URL=postgres://postgres:nodehive@localhost:5499/nodehive \
		$(GO) test ./qa/e2e -v -timeout 10m; \
	rc=$$?; docker stop nodehive-demo-pg >/dev/null; exit $$rc
