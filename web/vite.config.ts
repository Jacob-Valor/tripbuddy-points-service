import babel from "@rolldown/plugin-babel";
import tailwindcss from "@tailwindcss/vite";
import { tanstackRouter } from "@tanstack/router-plugin/vite";
import react, { reactCompilerPreset } from "@vitejs/plugin-react";
import { type Connect, defineConfig, type Plugin } from "vite";
import { compression } from "vite-plugin-compression2";

// In production cmd/dashboard serves /config.json from env; dev and preview serve it here.
function devRuntimeConfig(): Plugin {
  const body = JSON.stringify({
    backend_url: process.env.BACKEND_URL ?? "http://localhost:8000",
    environment: "dev",
    runbook_url: process.env.RUNBOOK_URL ?? "https://github.com/paperplanehq/tripbuddy-points-service/blob/main/ops/monitor.md",
    identity_invite_url: process.env.IDENTITY_INVITE_URL ?? "",
  });
  // Returns nothing: a function returned from these hooks would run as a post-middleware.
  const serve = (server: { middlewares: Connect.Server }): void => {
    server.middlewares.use("/config.json", (_req, res) => {
      res.setHeader("Content-Type", "application/json");
      res.end(body);
    });
  };
  return { name: "dev-runtime-config", configureServer: serve, configurePreviewServer: serve };
}

// The staff API is same-origin in production (ingress path); locally it is cmd/admin on :8081.
// Identity's staff session paths are forwarded by cmd/dashboard in production; locally they go to
// IDENTITY_URL. The e2e run answers them, and the backend sign-in, in the browser (web/e2e/fixtures).
const proxy = {
  "/api/v1/admin": process.env.ADMIN_URL ?? "http://localhost:8081",
  "/api/v1/auth/staff": process.env.IDENTITY_URL ?? "http://localhost:8080",
};

export default defineConfig({
  plugins: [
    tanstackRouter({ target: "react", autoCodeSplitting: true }),
    react(),
    babel({ presets: [reactCompilerPreset()] }),
    tailwindcss(),
    compression({ algorithms: ["brotliCompress", "gzip"], exclude: [/\.(png|jpe?g|webp|woff2)$/] }),
    devRuntimeConfig(),
  ],
  build: { target: "es2024", sourcemap: false, assetsDir: "assets" },
  server: { port: 5173, proxy },
  preview: { proxy },
});
