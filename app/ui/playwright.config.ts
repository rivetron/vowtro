import { defineConfig } from "@playwright/test";

// Runs against the demo stack: see `make e2e` in app/Makefile.
export default defineConfig({
	testDir: "tests",
	globalSetup: "./tests/helpers.ts",
	fullyParallel: true,
	workers: 4,
	timeout: 60_000,
	expect: { timeout: 20_000 },
	use: {
		baseURL: process.env.VOWTRO_URL ?? "http://localhost:8090",
		channel: "chrome",
		// Contrast is measured on what stays on screen, not halfway through a fade.
		contextOptions: { reducedMotion: "reduce" },
		trace: "retain-on-failure",
	},
	projects: [
		{
			name: "desktop",
			testIgnore: "admin.spec.ts",
			use: { viewport: { width: 1360, height: 900 } },
		},
		{
			name: "phone",
			testIgnore: "admin.spec.ts",
			use: { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true },
		},
		// Changes settings everyone shares, so it runs after the others.
		{
			name: "admin",
			testMatch: "admin.spec.ts",
			dependencies: ["desktop", "phone"],
			use: { viewport: { width: 1360, height: 900 } },
		},
	],
});
