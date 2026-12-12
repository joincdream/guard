---
type: log
title: Guard OKF Knowledge Bundle Log
description: Chronological changelog of updates to the doc/okf knowledge bundle.
status: active
last_updated: 2026-12-12
---

# Guard OKF Knowledge Bundle Log

## 2026-12-12

- **Updated**: Added `AG-7` Obsidian Vault architecture contracts (`internal/hub/vault/{model,contract}.go`, `internal/adapters/web/contract/schema/vault.go`), `~/.guard/workspaces.json` storage layout, and multi-vault backend/frontend routing entries to `architecture.md`, `routing-map.md`, and `contracts-and-design.md`.

## 2026-12-04

- **Fixed**: Addressed REVIEW feedback (`hnd-20261204-f256c622`) — hardened `web/scripts/contract-check.mjs` and `Makefile` (`clean-threads`, `review-web`), locked `web/scripts/contract-check.mjs` in `guard-policy.yaml`, and synchronized OKF/plan/AGENTS docs.
- **Updated**: Added frontend component contract (`web/src/contract/components.ts`), locked `web/src/styles/tokens.css` in `guard-policy.yaml`, and documented `make contract-check-frontend` in `contracts-and-design.md` and `workflows.md`.
- **Created**: Initial OKF v0.3 knowledge bundle under `doc/okf/` (`index.md`, `routing-map.md`, `ignore-and-boundaries.md`, `architecture.md`, `contracts-and-design.md`, `workflows.md`, `log.md`).
- **Scope**: Mapped Go CLI/Core/Hub/Adapters, Vue 3 + Tailwind v4 frontend (`web/src`), Contract-First boundaries (`guard-policy.yaml`), and noise/ignore directories.
- **Integration**: Added `.agents/rules/okf-context.md` so AI agents consult `doc/okf/index.md` before broad repository scans.
