import { defineConfig } from "@playwright/test";
const port = Number(process.env.PM_TEST_PORT || 4189);
export default defineConfig({
  timeout: 180000,
  workers: 1,
  use: { baseURL: "http://127.0.0.1:" + port },
  testDir: "./tests",
  projects: ["chromium", "firefox", "webkit"].map((browserName) => ({
    name: browserName,
    use: { browserName: browserName as "chromium" | "firefox" | "webkit" },
  })),
  webServer: {
    command: "node server.mjs",
    env: { PORT: String(port), PM_GATEWAY: "http://127.0.0.1:" + (port + 1) },
    port,
    timeout: 60000,
  },
});
