import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
// `npm run dev` serves the UI with hot reload and sends API calls to a
// world-editor already running on :4000.
export default defineConfig({
    plugins: [react()],
    build: { outDir: "../internal/editor/dist", emptyOutDir: false },
    server: { proxy: { "/api": "http://127.0.0.1:4000" } },
});
