import { defineConfig, devices } from "@playwright/test";

// Runs against the compose stack (`make up`: cmd/admin on :8081 with the dev JWKS) and the built
// app served by `vite preview`, which proxies /api/v1/admin like the production ingress does.
export default defineConfig({
  testDir: "e2e",
  timeout: 30_000,
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? "github" : "list",
  use: { baseURL: "http://localhost:4173", trace: "retain-on-failure", locale: "en-GB" },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
  webServer: { command: "bun run preview", url: "http://localhost:4173/config.json", reuseExistingServer: !process.env.CI },
});
