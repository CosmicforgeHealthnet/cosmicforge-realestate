# Unified Property Marketplace

Primary product surface for the **Unified Property Marketplace** domain.

Backend authority: `marketplace-service`.

The customer web app is in `web/`. Run `npm ci` and `npm run dev` from that directory. It serves the Artisan directory on port 5174 and proxies `/api` to the local gateway. Set `COSMICFORGE_GATEWAY_URL` for a different gateway. Use `npm run build` for static output with `/api` routed through the gateway on the same origin.

Set `VENDOR_ARTISAN_SERVICE_URL` in the Marketplace API environment to point to the Provider service. The Artisan directory reads verified, listed public profiles and supports trade, region and availability filters.

Shared capabilities are consumed through the API Gateway/shared platform services; human messaging/calling/video uses CF Meet.
