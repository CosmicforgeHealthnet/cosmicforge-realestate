# Artisan & Property Service Provider

Primary product surface for the **Artisan & Property Service Provider** domain.

Backend authority: `artisan-service`.

The responsive Provider app is in `web/`. Run `npm ci` and `npm run dev` from that directory. The dev server proxies API requests to `http://127.0.0.1:8080` by default. Set `COSMICFORGE_GATEWAY_URL` to use another local gateway. Use `npm run build` for static output, and serve `/api` from the same origin through the gateway.

The app supports email code sign-in, saving and resuming legal workspace drafts, and viewing existing Artisan assignments and quote requests when the account holds the legacy Artisan role.

Shared capabilities are consumed through the API Gateway/shared platform services; human messaging/calling/video uses CF Meet.
