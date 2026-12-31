// Photographs the running demo for the website: `npm run shots`, with the demo up (see README.md).
// Our logo only shows while the company is called Vowtro, so set that name under Settings, Appearance first.
// Browser and image tools come from the app's and Next's own packages, so the site needs none.
import { mkdir } from "node:fs/promises";
import { createRequire } from "node:module";

const { chromium } = createRequire(new URL("../../app/ui/", import.meta.url))("@playwright/test");
const sharp = createRequire(import.meta.url)("sharp");

const DEMO = process.env.VOWTRO_URL ?? "http://localhost:8090";
const OUT = new URL("../public/product/", import.meta.url);

await mkdir(OUT, { recursive: true });
const browser = await chromium.launch({ channel: "chrome" });
const signedIn = await browser.newContext({ baseURL: DEMO });
const login = await signedIn.request.post("/api/v1/login", {
	data: { email: "admin@demo.example", password: "vowtro-demo-password" },
});
if (!login.ok()) throw new Error(`the demo refused the sign-in: ${login.status()}`);
const storageState = await signedIn.storageState();
const requests = await (await signedIn.request.get("/api/v1/requests")).json();
const withdrawal = requests.find((r) => r.kind === "withdrawal").id;

const PAGES = {
	today: "/",
	request: `/requests/${withdrawal}`,
	map: "/map",
	controls: "/controls",
	theme: "/settings?tab=look",
};
const SIZES = [
	["", { width: 1360, height: 850 }],
	["-phone", { width: 390, height: 700 }],
];

await Promise.all(
	["light", "dark"].flatMap((look) =>
		SIZES.map(async ([suffix, viewport]) => {
			const context = await browser.newContext({
				baseURL: DEMO,
				storageState,
				viewport,
				deviceScaleFactor: 2,
				reducedMotion: "reduce",
			});
			await context.addInitScript((l) => localStorage.setItem("vowtro-look", l), look);
			for (const [name, path] of Object.entries(PAGES)) {
				const page = await context.newPage();
				await page.goto(path);
				await page.getByRole("heading", { level: 1 }).waitFor();
				await page.waitForLoadState("networkidle");
				const file = new URL(`${name}-${look}${suffix}.webp`, OUT);
				await sharp(await page.screenshot())
					.webp({ quality: 82 })
					.toFile(file.pathname);
				await page.close();
			}
		})
	)
);
await browser.close();
