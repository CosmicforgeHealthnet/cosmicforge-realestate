import { defineConfig } from "vite";
export default defineConfig({
  root: "preview",
  publicDir: "../public",
  base: "./",
  build: { outDir: "../dist-preview", emptyOutDir: true },
  preview: { host: "127.0.0.1", port: 4366, strictPort: true },
});
