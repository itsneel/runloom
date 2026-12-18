import { defineConfig } from "@playwright/test";
import { existsSync } from "node:fs";
const browserName = process.env.E2E_BROWSER as
  "chromium" | "firefox" | "webkit";
if (
  !process.env.E2E_DIR ||
  !["chromium", "firefox", "webkit"].includes(browserName)
)
  throw Error("Use make e2e-ui");
const chrome = "/usr/bin/google-chrome-stable";
export default defineConfig({
  testDir: ".",
  testMatch: "live.spec.ts",
  outputDir: process.env.E2E_DIR + "/browser",
  workers: 2,
  fullyParallel: true,
  forbidOnly: true,
  retries: 0,
  timeout: 45000,
  expect: { timeout: 10000 },
  use: {
    browserName,
    baseURL: "http://localhost:4200",
    viewport: { width: 1560, height: 1000 },
    actionTimeout: 10000,
    launchOptions:
      browserName === "chromium" && existsSync(chrome)
        ? { executablePath: chrome }
        : {},
  },
});
