# NodeHive Sprint-1 tooling. Windows local dev: use demo.ps1 instead of `make demo`.
GO ?= go

.PHONY: build test te0 golive demo fmt vet hostapp nodehived-win hostcheck-win engine-win

build:
	$(GO) build ./...

# M4A host-compatibility desktop app (pure Go, no cgo). Ships as one .exe a
# prospective GPU host runs to see READY/NEEDS_SETUP/REJECT + how to fix gaps.
# -H windowsgui = no console window flashes on double-click (the app opens a
# browser window; --json still prints via AttachConsole). Icon + asInvoker
# manifest come from agent/cmd/nodehive-hostapp/resource_windows_amd64.syso.
hostapp:
	GOOS=windows GOARCH=amd64 $(GO) build -ldflags "-H windowsgui -s -w" \
		-o bin/nodehive-hostapp.exe ./agent/cmd/nodehive-hostapp
	cd bin && sha256sum nodehive-hostapp.exe > nodehive-hostapp.exe.sha256
	@echo "published checksum:" && cat bin/nodehive-hostapp.exe.sha256

# Windows engine binaries the desktop app (desktop/nodehive-host) bundles. The
# app's `npm run build:engine` does the same; these are the make-native aliases.
nodehived-win:
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "-s -w" \
		-o bin/nodehived.exe ./agent/cmd/nodehived

hostcheck-win:
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "-s -w" \
		-o bin/nodehive-hostcheck.exe ./agent/cmd/nodehive-hostcheck

engine-win: nodehived-win hostcheck-win
	@echo "engine built: bin/nodehived.exe + bin/nodehive-hostcheck.exe"

fmt:
	gofmt -l .

vet:
	$(GO) vet ./...

test:
	$(GO) test ./controlplane/... ./mockhived/...

# TE-0 suite incl. the mockhived-to-RUNNING merge gate. Needs DATABASE_URL.
te0:
	$(GO) test ./qa/e2e -v -timeout 10m

# Non-GPU Go-Live Gate (WS-6, R-31): enroll -> VM -> SSH -> billing -> power-cycle.
golive:
	$(GO) test ./qa/e2e -run TestGoLiveGate -v -timeout 10m

# S1.9 demo: postgres in docker -> full journey -> teardown. < 5 min.
demo:
	docker run -d --rm --name nodehive-demo-pg -p 5499:5432 \
		-e POSTGRES_PASSWORD=nodehive -e POSTGRES_DB=nodehive postgres:16
	until docker exec nodehive-demo-pg pg_isready -U postgres >/dev/null 2>&1; do sleep 1; done
	DATABASE_URL=postgres://postgres:nodehive@localhost:5499/nodehive \
		$(GO) test ./qa/e2e -v -timeout 10m; \
	rc=$$?; docker stop nodehive-demo-pg >/dev/null; exit $$rc
