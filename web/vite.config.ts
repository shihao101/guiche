import { defineConfig } from "vite";

export default defineConfig({
  server: {
    host: "127.0.0.1",
    port: 5173,
    strictPort: true,
    proxy: {
      "/api": { target: "http://127.0.0.1:8080", changeOrigin: false },
      "/__e2e_activity_proxy": {
        target: "http://127.0.0.1:11435",
        changeOrigin: true,
        rewrite: (path) => path.replace(/^\/__e2e_activity_proxy/, "")
      }
    }
  },
  preview: {
    host: "127.0.0.1",
    port: 4173,
    strictPort: true
  },
  build: {
    sourcemap: false,
    target: "es2022"
  }
});
