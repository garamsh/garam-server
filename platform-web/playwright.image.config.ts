import { defineConfig } from "@playwright/test";

// The checks of a built web image (e2e-image/web.spec.ts). They drive no
// browser and build no app, so none of playwright.config.ts applies.
export default defineConfig({
  testDir: "./e2e-image",
  forbidOnly: !!process.env.CI,
  workers: 1,
  reporter: process.env.CI ? "github" : "list",
});
