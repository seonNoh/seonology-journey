.PHONY: help proto proto-lint proto-breaking proto-format clean-proto \
        back-build back-test api-build api-test web-install web-build web-dev \
        deploy-render

help:
	@echo "Targets:"
	@echo "  proto            - generate Go/TS code from proto via buf"
	@echo "  proto-lint       - lint .proto files"
	@echo "  proto-breaking   - check breaking changes vs main"
	@echo "  proto-format     - format .proto files"
	@echo "  back-test        - go test apps/back"
	@echo "  api-test         - go test apps/api"
	@echo "  web-build        - pnpm build apps/web"

proto:
	cd proto && buf generate

proto-lint:
	cd proto && buf lint

proto-format:
	cd proto && buf format -w

proto-breaking:
	cd proto && buf breaking --against '.git#branch=main,subdir=proto'

clean-proto:
	rm -rf proto/gen

back-build:
	cd apps/back && go build ./...
back-test:
	cd apps/back && go test -race ./...

api-build:
	cd apps/api && go build ./...
api-test:
	cd apps/api && go test -race ./...

web-install:
	pnpm install
web-build:
	pnpm --filter @seonology/journey-web build
web-dev:
	pnpm --filter @seonology/journey-web dev

deploy-render:
	kubectl kustomize deploy/overlays/production

.PHONY: gen gen-check server-build server-test server-lint migrate-check

gen:
	cd apps/server && go tool oapi-codegen -config oapi-codegen.yaml ../../packages/api-schema/openapi.yaml
	pnpm --filter @seonology/journey-web exec openapi-typescript ../../packages/api-schema/openapi.yaml -o src/api/schema.d.ts
	pnpm exec prettier --write apps/web/src/api/schema.d.ts

gen-check: gen
	git diff --exit-code -- apps/server/internal/adapters/inbound/http/gen/openapi.gen.go apps/web/src/api/schema.d.ts

server-build:
	cd apps/server && go build ./...

server-test:
	cd apps/server && go test -race ./...

server-lint:
	cd apps/server && go tool golangci-lint run ./...

migrate-check:
	sh scripts/check-migration.sh
