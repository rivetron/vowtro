import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";
import { COMPANY, expect, signIn, test } from "./helpers.ts";

const inside = (page: Page) => page.frameLocator("vowtro-panel iframe");
const title = (page: Page) => inside(page).getByRole("heading", { level: 1 });
const styleOf = (page: Page, name: "backgroundColor" | "fontFamily" | "color") =>
	inside(page)
		.locator("body")
		.evaluate((el, n) => getComputedStyle(el)[n], name);

async function fine(page: Page, shot: string, project: string) {
	const wide = await inside(page)
		.locator("html")
		.evaluate((el) => el.scrollWidth - el.clientWidth);
	expect(wide, "sideways scroll").toBeLessThanOrEqual(0);
	const { violations } = await new AxeBuilder({ page }).analyze();
	expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(" | ")}`)).toEqual([]);
	await page.screenshot({ path: `test-results/shots/${project}-panel-${shot}.png` });
}

test("the panel wears the look of the platform around it", async ({ page }, info) => {
	await page.goto(`${COMPANY}/crm?as=vani`);
	await expect(title(page)).toHaveText("What needs you today");
	expect(await styleOf(page, "fontFamily")).toContain("Avenir Next");
	expect(await styleOf(page, "backgroundColor")).toBe("rgb(255, 255, 255)");
	await fine(page, "light", info.project.name);

	// Its own icons, in the colour of the text beside them.
	const link = inside(page).getByRole("link", { name: /^Requests/ });
	expect(
		await link
			.locator("[aria-hidden]")
			.first()
			.evaluate((el) => getComputedStyle(el).maskImage)
	).toContain("svg");

	await page.getByRole("button", { name: "Orange" }).click();
	const active = inside(page).getByRole("link", { name: "Overview" });
	await expect(active).toHaveCSS("color", /^rgb\(1\d\d, \d\d, /);
	await page.getByRole("button", { name: "Dark" }).click();
	await expect.poll(() => styleOf(page, "backgroundColor")).toBe("rgb(16, 25, 29)");
	await fine(page, "dark", info.project.name);

	// The platform can use its own menu, and Vowtro's tabs go.
	await page.getByRole("button", { name: "The CRM’s own" }).click();
	await expect(title(page)).toHaveText("Requests");
	await page.getByRole("button", { name: "Evidence", exact: true }).click();
	await expect(title(page)).toHaveText("Evidence");
	await expect(inside(page).getByRole("navigation", { name: "Vowtro" })).toHaveCount(0);

	// A file arrives too, though a plain link could not carry the token.
	const file = page.waitForEvent("download");
	await inside(page).getByRole("link", { name: "Download all" }).click();
	expect((await file).suggestedFilename()).toBe("vowtro-evidence.ndjson");
});

test("an approver looks first, and acts after a code of their own", async ({ page }, info) => {
	test.skip(info.project.name === "phone", "each code works once");
	// It waits for a second code.
	test.slow();
	await page.goto(`${COMPANY}/crm?as=meera`);
	const panel = inside(page);
	await panel.getByRole("link", { name: /^Requests/ }).click();
	await expect(title(page)).toHaveText("Requests");
	await expect(panel.getByText("You can look for now, Meera Iyer.")).toBeVisible();
	await expect(panel.getByRole("button", { name: "New request" })).toHaveCount(0);
	await fine(page, "looking", info.project.name);

	const app = page.locator("#phone b");
	await expect(app).toHaveText(/\d{3} \d{3}/);
	const code = panel.getByLabel("Code from your authenticator app");
	await panel.getByRole("button", { name: "Confirm" }).click();
	await expect(code).toHaveAttribute("aria-invalid", "true");
	await expect(code).toHaveAccessibleDescription(/fill/i);
	await fine(page, "code-missing", info.project.name);
	await code.fill((await app.textContent()) ?? "");
	await panel.getByRole("button", { name: "Confirm" }).click();
	await expect(panel.getByRole("status").getByText("Can approve")).toBeVisible();
	await panel.getByRole("button", { name: "New request" }).click();
	const dialog = panel.getByRole("dialog");
	await dialog.getByLabel("Email address").fill(`panel.${Date.now().toString(36)}@example.net`);
	await dialog.getByLabel(/How did you check/).fill("Rang the number on the account");
	await fine(page, "acting", info.project.name);
	await dialog.getByRole("button", { name: "Open request" }).click();
	await expect(panel.getByText(/^Meera Iyer in Harbour CRM/).first()).toBeVisible();

	// Her account at work gets her to the door of Vowtro itself, and the next code opens it.
	const used = await app.textContent();
	const door = await page.context().newPage();
	await door.goto("/evidence");
	await door.getByRole("button", { name: "Continue with Harbour ID" }).click();
	await door.getByRole("button", { name: /Meera Iyer/ }).click();
	await expect(door.getByRole("heading", { level: 1 })).toHaveText("One more step");
	await door.screenshot({ path: "test-results/shots/desktop-signon-code.png" });
	await expect(app).not.toHaveText(used ?? "", { timeout: 40_000 });
	await door
		.getByLabel("Code from your authenticator app")
		.fill((await app.textContent())?.replace(" ", "") ?? "");
	await door.getByRole("button", { name: "Sign in" }).click();
	await expect(door.getByRole("heading", { level: 1 })).toHaveText("Evidence");
	expect(new URL(door.url()).search).toBe("");
});

test("the panel turns away people and sites that are not on the list", async ({ page, errors }) => {
	await page.goto(`${COMPANY}/crm?as=karan`);
	await expect(inside(page).getByRole("alert")).toContainText("not on the Vowtro team");

	// The same page under a name that nobody put on the list.
	await page.goto(`${COMPANY.replace("localhost", "127.0.0.1")}/crm`);
	await expect(page.getByRole("alert")).toContainText("Is this site on its list?");
	// The browser reports both refusals.
	expect(errors.join()).toMatch(/403.*frame-ancestors/s);
	errors.length = 0;
});

test("Vowtro says how to add the panel, and shows nothing at its own address", async ({
	page,
}, info) => {
	await signIn(page);
	await page.goto("/settings?tab=platform");
	await expect(page.getByLabel("Addresses of your platform")).toHaveValue(COMPANY);
	await expect(page.getByText("/panel.js")).toBeVisible();
	const { violations } = await new AxeBuilder({ page }).analyze();
	expect(violations).toEqual([]);
	await page.screenshot({
		path: `test-results/shots/${info.project.name}-settings-platform.png`,
		fullPage: true,
	});
	await page.goto("/panel");
	await expect(page.getByText("This page lives inside your own platform")).toBeVisible();
});

test("the panel gets a new token when the old one ends, and the platform's web font", async ({
	page,
	errors,
}) => {
	await page.route(`${COMPANY}/own.woff2`, (r) =>
		r.fulfill({ path: "src/fonts/GeistPixel-Square.woff2" })
	);
	let tokens = 0;
	page.on("request", (r) => {
		if (r.url().endsWith("/crm/token")) tokens++;
	});
	await page.goto(`${COMPANY}/crm?as=vani`);
	await expect(title(page)).toHaveText("What needs you today");
	expect(tokens).toBe(1);
	// Taken out and put back, as a platform that draws its own pages does.
	await page.locator("vowtro-panel").evaluate((el: HTMLElement) => {
		const home = el.parentElement;
		el.remove();
		el.style.fontFamily = "'Own Font', serif";
		el.setAttribute("font-file", "/own.woff2");
		home?.append(el);
	});
	await expect(title(page)).toHaveText("What needs you today");
	const loaded = () =>
		inside(page)
			.locator("body")
			.evaluate(() => [...document.fonts].some((f) => f.family.includes("Own Font")));
	await expect.poll(loaded).toBe(true);
	expect(tokens).toBe(2);

	// A token the server no longer knows, as after an hour.
	const used: string[] = [];
	await page.route("**/api/v1/evidence*", async (r) => {
		const token = r.request().headers().authorization ?? "";
		used.push(token);
		const headers = r.request().headers();
		if (used.length === 1) headers.authorization = "Bearer vtp_ended";
		await r.continue({ headers });
	});
	await inside(page).getByRole("link", { name: "Evidence", exact: true }).click();
	await expect(
		inside(page)
			.getByText(/Vowtro turned on|added|received/)
			.first()
	).toBeVisible();
	expect(tokens).toBe(3);
	expect(new Set(used).size).toBeGreaterThan(1);
	// The browser reports the refusal, though the person never sees it.
	expect(errors.every((e) => e.includes("401"))).toBe(true);
	errors.length = 0;
});

test("a contact in the platform shows how things stand for that person", async ({ page }, info) => {
	await signIn(page);
	const asked = await page.request.post("/api/v1/requests", {
		data: {
			kind: "correction",
			subject: { email: "asha@example.com" },
			verified_note: "Called back",
			message: `Card ${info.project.name}`,
		},
	});
	expect(asked.ok()).toBe(true);
	await page.goto(`${COMPANY}/crm?as=vani`);
	await expect(title(page)).toHaveText("What needs you today");
	await page.getByRole("button", { name: "Contacts" }).click();
	await page.getByRole("button", { name: "Asha Rao" }).click();
	const card = page.locator("#contact vowtro-panel");
	const inner = page.frameLocator("#contact vowtro-panel iframe");
	await expect(inner.getByRole("link", { name: /^Correction/ }).first()).toBeVisible();
	await expect(inner.getByText("Marketing")).toBeVisible();
	// It is as tall as what it says, and no more.
	await expect
		.poll(async () => {
			const main = await inner.locator("#root > div").boundingBox();
			const box = await card.boundingBox();
			return Math.abs((main?.height ?? 0) - (box?.height ?? 999));
		})
		.toBeLessThan(3);
	const { violations } = await new AxeBuilder({ page }).analyze();
	expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(" | ")}`)).toEqual([]);
	await page.screenshot({ path: `test-results/shots/${info.project.name}-panel-card.png` });
	await page.getByRole("button", { name: "All contacts" }).click();
	await expect(card).toHaveCount(0);
});
