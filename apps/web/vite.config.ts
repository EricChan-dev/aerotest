import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";

export default defineConfig({
  plugins: [react()],
  build: {
    target: ["es2020", "chrome90", "edge90", "firefox91", "safari15.4"],
    rollupOptions: {
      output: {
        manualChunks(id) {
          const norm = id.replace(/\\/g, "/");
          if (norm.includes("/node_modules/")) {
            if (
              norm.includes("/react-dom/") ||
              norm.includes("/react/") ||
              norm.includes("/scheduler/") ||
              norm.includes("/zustand/")
            ) {
              return "react-vendor";
            }
            if (norm.includes("/lucide-react/")) {
              return "ui-icons";
            }
            if (norm.includes("/jmuxer/")) {
              return "media-jmuxer";
            }
          }
          return undefined;
        },
      },
    },
  },
  server: {
    host: "127.0.0.1",
    port: 5173,
    proxy: {
      "/api": {
        target: "http://127.0.0.1:8080",
        changeOrigin: true,
        ws: true,
      },
    },
  },
  test: {
    environment: "jsdom",
  },
});
