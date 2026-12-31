import { defineConfig, devices } from "@playwright/test";

const baseURL = "http://127.0.0.1:3106";

export default defineConfig({
  testDir: "./e2e",
  fullyParallel: false,
  use: { baseURL, trace: "retain-on-failure" },
  projects: [
    { name: "desktop-chromium", use: { ...devices["Desktop Chrome"] } },
    { name: "mobile-chromium", use: { ...devices["Pixel 7"] } },
  ],
  webServer: [
    { command: "node e2e/fixture-gateway.mjs", url: "http://127.0.0.1:3107/ready", reuseExistingServer: false },
    {
      command: "npm run dev -- --port 3106",
      url: baseURL,
      reuseExistingServer: false,
      env: { PO_GATEWAY_URL: "http://127.0.0.1:3107", OWNESTO_WEB_ORIGIN: baseURL, NEXT_TELEMETRY_DISABLED: "1", OWNESTO_BROWSER_TEST: "1", OWNESTO_PRIVACY_NOTICE: "Synthetic consent test only. No data will leave this fixture.", OWNESTO_PRIVACY_VERSION: "fixture-v1" },
    },
  ],
});
