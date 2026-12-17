import { defineConfig } from "vite";

export default defineConfig({
  server: {
    host: "127.0.0.1",
    port: 5174,
    proxy: { "/api": process.env.COSMICFORGE_GATEWAY_URL || "http://127.0.0.1:8080" },
  },
});
