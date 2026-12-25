# Product Context: Seonology Journey (seonology-journey)

## Product Goal
- Travel planning and trip-record monorepo serving Web at `https://journey.seonology.com`, REST/WebSocket API at `https://journey-api.seonology.com`, Go gRPC back service, Go v3 server, and Android app (`apps/android`).
- Stack: React 19 + Vite 8 + TypeScript + Tailwind CSS v4 + TanStack Query + React Router 8 + i18next + Keycloak JS (`apps/web`), Go 1.25 REST/WS API (`apps/api`), Go gRPC backend (`apps/back`), Go v3 server (`apps/server`), shared Protobuf (`proto/`), DynamoDB, and Cloudflare R2 media storage.
- Primary metrics: `seonology-journey-api-availability` Sloth SLO (`>= 99.0%`), external Blackbox probe availability on `https://journey.seonology.com/` (`>= 99.5%`, avg duration `<= 500ms`), Traefik HTTP 5xx rate at 0%, fast API/web p95 latency, WCAG AA accessibility, and zero high-risk source or dependency vulnerabilities.

## Infrastructure & Deployment Constraints
- Runtime: k3s cluster (`seonology-journey` namespace; Deployments `seonology-journey-web`, `seonology-journey-api`, `seonology-journey-back`, `seonology-journey-server`, each 2 replicas) with Kyverno Enforce policies (require `app.kubernetes.io/name`, CPU/memory requests, immutable image digest; no `default` namespace).
- Deployment: Gitea SSOT (`https://git.seonology.com/seonology/seonology-journey`) -> GitHub push mirror (`seonNoh/seonology-journey`) -> Gitea Actions (Gitea Container Registry `git.seonology.com/seonology/seonology-journey-*`) -> ArgoCD Image Updater -> `seonology-k3s` (`workloads/seonology-journey/overlays/production`) -> ArgoCD (`seonology-journey-monorepo`) -> k3s. `deploy/` in this repository is standalone/reference.
- Never merge pull requests directly on GitHub; all approved PRs are reviewed and ported through Gitea SSOT.
- Never modify DynamoDB table schemas (`seonology-journey-*` prefix), Protobuf wire contracts (`proto/`), Keycloak realm/OIDC/JWT auth flows (`seonology-journey` / `journey-web`), Vault secret paths, Cloudflare R2 credentials/session-token flow, or Kyverno policies without explicit human design approval.
- Telemetry source: `mcp-gateway-stitch` (`obs__prom_query`, `obs__loki_query`, `obs__tempo_search`, `obs__slo_summary`, `obs__blackbox_summary`) plus read-only `k3s__*` tools scoped to namespace `seonology-journey`, Sloth SLO `seonology-journey-api`, Traefik services matching `seonology-journey-seonology-journey-(web|api)-https-*`, and Blackbox target `https://journey.seonology.com/`.

## Strict Application Constraints
- Never modify any file under `.github/workflows/**`: `tests/test_repository_contract.py` and `verify.py` enforce exact SHA-256 byte identity against the migration baseline.
- Preserve all 12 deterministic SVG diagrams under `assets/diagrams/` (`tools/generate_phase_b_svgs.py --check`) and `README.md` / `README.ko.md` / `README.ja.md` structural parity.
- Follow `.commitlintrc.json` Conventional Commits with a mandatory explicit scope (`web`, `api`, `back`, `server`, `android`, `proto`, `deploy`, `docs`, `ci`, `deps`, `all`).
- Preserve CORS origin (`https://journey.seonology.com`), WebSocket route (`/ws/v1/`), health/readiness/metrics endpoints (`/healthz`, `/readyz`, `/metrics`), and `EXTERNAL_API_DAILY_LIMIT` guard for Google Maps API calls.
- Security scope boundary: `trivy-operator` and `vulnerability-review` cover container image and cluster manifest CVEs; Stitch Loop focuses on application source code, input/error handling, performance, accessibility, and dependency patches (`apps/web/package.json`, `apps/*/go.mod`).
- Never add emojis, credentials, internal IPs, or AI attribution signatures (`Co-Authored-By`, tool/model names) to code, docs, or commits.
- Keep pull requests small, single-purpose, and passing:
  - `python3 verify.py --skip-components`
  - `cd apps/api && go vet ./... && go test ./... -race -count=1 && go build ./...`
  - `cd apps/back && go vet ./... && go test ./... -race -count=1 && go build ./...`
  - `pnpm --filter @seonology/journey-web typecheck && pnpm --filter @seonology/journey-web test && VITE_MAP_PROVIDER=mock pnpm --filter @seonology/journey-web build`
