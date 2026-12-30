import { defineConfig } from "@playwright/test";
export default defineConfig({
  timeout: 180000,
  workers: 1,
  use: { baseURL: "http://127.0.0.1:4189" },
  testDir: "./tests",
  projects: ["chromium", "firefox", "webkit"].map((browserName) => ({
    name: browserName,
    use: { browserName: browserName as "chromium" | "firefox" | "webkit" },
  })),
  webServer: {
    command: "node server.mjs",
    env: { PORT: "4189", PM_GATEWAY: "http://127.0.0.1:43719" },
    port: 4189,
    timeout: 60000,
  },
});
