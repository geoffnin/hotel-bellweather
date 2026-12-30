import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// `npm run dev` serves the UI with hot reload and sends API calls to the
// editor's server (go run ./cmd/editor) on :4000.
export default defineConfig({
  plugins: [react()],
  build: { outDir: "dist" },
  // Keep the browser's Host header (changeOrigin: false; a string target
  // turns it on): the server checks a write's Origin against its Host.
  server: { proxy: { "/api": { target: "http://127.0.0.1:4000", changeOrigin: false } } },
});
