# Ownesto web

This is the gateway-backed web app for personal and company workspaces. Run from this directory using Node.js 22.12 or newer.

```sh
npm ci
npm run dev -- --port 3105
```

Production workers require the dedicated session database and secret described in the deployment runbook below. Local development can use a process-local store. Set `PO_GATEWAY_URL` to an approved gateway origin to sign in. The Playwright suite launches a separate loopback fixture gateway for automated tests. It uses no external services.

```sh
npm run typecheck
npm run lint
npm run build
npx playwright install chromium
npm run test:e2e
```

See the [startup and deployment runbook](../../../front-end/docs/property-operations/20-FRONTEND-DEPLOYMENT-RUNBOOK.md) for staging dependencies and the [acceptance status](../../../front-end/docs/property-operations/22-FINAL-ACCEPTANCE.md) for verified scope.
