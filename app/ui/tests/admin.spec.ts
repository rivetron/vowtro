import { createHmac } from "node:crypto";
import { COMPANY, expect, signIn, test } from "./helpers.ts";

test.describe.configure({ mode: "serial" });

test("add, edit and remove a system", async ({ page }) => {
	await signIn(page);
	await page.goto("/map");
	await page.getByRole("button", { name: "Add to the map" }).click();
	await page.getByRole("button", { name: /One system, step by step/ }).click();
	const dialog = page.getByRole("dialog");
	await dialog.getByRole("button", { name: "Your own code" }).click();
	await dialog.getByLabel("Name", { exact: true }).fill("Loyalty cards");
	await dialog.getByLabel("Address Vowtro calls").fill("http://company:9000/mailer");
	await dialog.getByLabel("Signing secret").fill("demo-webhook-secret");
	await dialog.getByRole("button", { name: "Add system" }).click();
	const node = page.getByRole("button", { name: /^Loyalty cards/ });
	await expect(node).toContainText("Connected");

	await node.click();
	await dialog.getByRole("button", { name: "Edit" }).click();
	await dialog.getByLabel("How long is it kept?").fill("One year");
	await dialog.getByRole("button", { name: "Save" }).click();
	await expect(dialog.getByText("One year")).toBeVisible();
	await expect(dialog.getByText("Connected", { exact: true })).toBeVisible();

	await dialog.getByRole("button", { name: "Remove" }).click();
	await page.getByRole("button", { name: "Yes, continue" }).click();
	await expect(node).toHaveCount(0);
});

test("a system says when its backups are gone and may be looked into", async ({ page }) => {
	await signIn(page);
	await page.goto("/map");
	const node = page.getByRole("button", { name: /^Loyalty points/ });
	await node.click();
	const dialog = page.getByRole("dialog");
	await dialog.getByRole("button", { name: "Edit" }).click();
	const days = dialog.getByLabel("Days until its own backups are gone");
	const look = dialog.getByLabel("Look at rows to find personal data");
	await expect(look).not.toBeChecked();
	await look.check();
	await days.fill("4000");
	await dialog.getByRole("button", { name: "Save" }).click();
	await expect(days).toHaveAttribute("aria-invalid", "true");
	await days.fill("30");
	await page.screenshot({ path: "test-results/shots/system-form.png" });
	await dialog.getByRole("button", { name: "Save" }).click();
	await expect(dialog.getByText("Gone after 30 days")).toBeVisible();
	await expect(dialog.getByText(/^Yes, /)).toBeVisible();
	await page.screenshot({ path: "test-results/shots/system-panel.png" });
	await page.goto("/evidence");
	await expect(page.getByText(/Vowtro may look at up to 200 rows/)).toBeVisible();
	// Only databases have rows to look at.
	await page.goto("/map");
	await page.getByRole("button", { name: /^Support desk/ }).click();
	await dialog.getByRole("button", { name: "Edit" }).click();
	await expect(days).toBeVisible();
	await expect(look).toHaveCount(0);
});

test("the evidence is signed from outside", async ({ page }) => {
	await signIn(page);
	await page.goto("/evidence");
	await expect(page.getByText(/Demo time service signed that entry #\d+ existed/)).toBeVisible();
	await page.getByRole("button", { name: "Get one now" }).click();
	await page.getByRole("button", { name: "Check for changes" }).click();
	await expect(page.getByText(/An outside timestamp proves it up to entry \d+/)).toBeVisible();
	await page.screenshot({ path: "test-results/shots/evidence-stamped.png" });
	await page.getByRole("button", { name: "Check it yourself" }).click();
	const dialog = page.getByRole("dialog");
	await expect(dialog.getByText(/openssl ts -verify/)).toBeVisible();
	const [file] = await Promise.all([
		page.waitForEvent("download"),
		dialog.getByRole("link", { name: "Download the signed answer" }).click(),
	]);
	expect(file.suggestedFilename()).toMatch(/\.tst$/);
	const { default: AxeBuilder } = await import("@axe-core/playwright");
	const { violations } = await new AxeBuilder({ page }).include("dialog").analyze();
	expect(violations).toEqual([]);
	await page.screenshot({ path: "test-results/shots/evidence-proof.png" });
	await page.keyboard.press("Escape");
	await page.getByRole("button", { name: "Change", exact: true }).click();
	await expect(dialog.getByLabel("Address of the timestamp service")).toHaveValue(/\/time$/);
	await page.screenshot({ path: "test-results/shots/evidence-service.png" });
});

test("the settings show how the last backup went", async ({ page }) => {
	await signIn(page);
	await page.goto("/settings?tab=backup");
	await expect(page.getByText("Working", { exact: true })).toBeVisible();
	await expect(page.getByText(/Restored into an empty database/)).toBeVisible();
	await page.screenshot({ path: "test-results/shots/backups.png" });
});

test("all deletions wait while they are paused", async ({ page }) => {
	await signIn(page);
	await page.goto("/requests");
	await page.getByRole("button", { name: "Pause deletions" }).click();
	const dialog = page.getByRole("dialog");
	await dialog.getByLabel("Why?").fill("Moving the shop database");
	await dialog.getByRole("button", { name: "Pause deletions" }).click();
	const banner = page.getByRole("region", { name: "Deletions are paused" });
	await expect(banner).toContainText("Moving the shop database. Mira Admin");

	await page.getByRole("button", { name: "New request" }).click();
	await dialog.getByLabel("What does the person want?").selectOption("erasure");
	await dialog.getByLabel("Email address").fill("asha@example.com");
	await dialog.getByLabel("How did you check who they are?").fill("Signed in to the shop");
	await dialog.getByRole("button", { name: "Open request" }).click();
	await expect(page.getByRole("heading", { name: "Decide what is deleted" })).toBeVisible();
	// The approver sees what goes from each table before anything goes.
	await expect(page.getByText(/customers 1 row/).first()).toBeVisible();
	await page.screenshot({ path: "test-results/shots/paused-approve.png", fullPage: true });
	await expect(banner).toBeVisible();
	await banner.getByRole("button", { name: "Let deletions go on" }).click();
	await expect(banner).toHaveCount(0);
});

test("a database nobody added is found, looked into and added", async ({ page }) => {
	await signIn(page);
	await page.goto("/map");
	await page.getByRole("button", { name: "Add reviews to the map" }).click();
	const dialog = page.getByRole("dialog");
	await expect(dialog.getByText(/Finds people in reviews by email address/)).toBeVisible();
	const { default: AxeBuilder } = await import("@axe-core/playwright");
	const { violations } = await new AxeBuilder({ page }).include("dialog").analyze();
	expect(violations).toEqual([]);
	await dialog.getByLabel("Service or team").fill("Shop");
	await dialog.getByLabel("Marketing").check();
	await dialog.getByRole("button", { name: "Add 1 database" }).click();
	await expect(dialog).toHaveCount(0);
	const node = page.getByRole("button", { name: /^Reviews/ });
	await expect(node).toContainText("Connected");
	await expect(page.getByText("Found, not on the map")).toHaveCount(0);
	// Adding it must not switch deletion on.
	await node.click();
	await expect(dialog.getByText("Allowed after approval")).toHaveCount(0);
});

test("tools go on the map in one step", async ({ page }) => {
	await signIn(page);
	await page.goto("/map");
	await page.getByRole("button", { name: "Add to the map" }).click();
	await page.getByRole("button", { name: /Tools you use/ }).click();
	const dialog = page.getByRole("dialog");
	await dialog.getByText("ChatGPT").click();
	await dialog.getByText("Slack").click();
	await dialog.getByRole("button", { name: /^Add 2/ }).click();
	await expect(dialog).toHaveCount(0);
	await expect(page.getByRole("button", { name: /^ChatGPT/ })).toContainText("By hand");
	await expect(page.getByRole("button", { name: /^Slack/ })).toBeVisible();
	await page.screenshot({ path: "test-results/shots/map-tools.png", fullPage: true });
});

test("the cookie banner holds scripts back until someone agrees", async ({ page }) => {
	// As on a site without https.
	await page.addInitScript(() => Reflect.deleteProperty(Crypto.prototype, "randomUUID"));
	await page.goto(COMPANY);
	const [counter, ads] = [page.locator("#analytics"), page.locator("#marketing")];
	const again = page.getByRole("button", { name: "Cookie settings" });
	await expect(page.getByRole("dialog", { name: "Cookies on this site" })).toBeVisible();
	await expect(counter).toHaveText("Waiting");
	const { default: AxeBuilder } = await import("@axe-core/playwright");
	const { violations } = await new AxeBuilder({ page }).include("div:last-of-type").analyze();
	expect(violations).toEqual([]);

	await page.getByRole("button", { name: "Choose" }).click();
	await expect(page.getByLabel("Analytics")).not.toBeChecked();
	await expect(page.getByRole("checkbox", { name: "Marketing Measure" })).not.toBeChecked();
	await page.getByLabel("Analytics").check();
	await page.getByRole("button", { name: "Save my choice" }).click();
	await expect(counter).toHaveText("Running");
	await expect(ads).toHaveText("Waiting");
	await page.reload();
	await expect(again).toBeVisible();
	await expect(counter).toHaveText("Running");
	expect(await page.evaluate(() => document.cookie)).toContain("_ga");
	const { visitor } = await page.evaluate(() =>
		JSON.parse(localStorage.getItem("vowtro-consent") ?? "{}")
	);

	await again.click();
	await page.getByRole("button", { name: "Reject all" }).click();
	await expect(counter).toHaveText("Waiting");
	expect(await page.evaluate(() => document.cookie)).not.toContain("_ga");

	await signIn(page);
	await page.goto("/cookies");
	await page.getByRole("button", { name: "Answers" }).click();
	await page.getByLabel("Visitor ID").fill(visitor);
	await page.getByRole("button", { name: "Find" }).click();
	const answers = page.getByRole("region", { name: "Answers" }).getByRole("listitem");
	await expect(answers).toHaveCount(2);
	await expect(answers.first()).toContainText("Rejected all");
});

const PLACES = [
	"top-left",
	"top",
	"top-right",
	"left",
	"center",
	"right",
	"bottom-left",
	"bottom",
	"corner",
];
test("the banner fits the page wherever it is put", async ({ page }) => {
	let place = "";
	await page.route("**/api/v1/public/banner?*", async (route) => {
		const res = await route.fetch();
		const json = { ...(await res.json()), position: place, button_side: "right" };
		await route.fulfill({ response: res, json });
	});
	const box = page.getByRole("dialog", { name: "Cookies on this site" });
	for (const [width, height] of [
		[1280, 800],
		[375, 667],
	] as const) {
		await page.setViewportSize({ width, height });
		for (place of PLACES) {
			await page.goto(COMPANY);
			await expect(box, place).toBeInViewport({ ratio: 1 });
			const { x, y, width: w, height: h } = (await box.boundingBox()) as DOMRect;
			const [left, right, above, below] = [x, width - x - w, y, height - y - h];
			const phone = width < 640;
			if (/left/.test(place)) expect(left, place).toBeCloseTo(16, 0);
			if (/right|corner/.test(place) && !phone) expect(right, place).toBeLessThan(33);
			if (/top/.test(place)) expect(above, place).toBeCloseTo(16, 0);
			if (/bottom|corner/.test(place)) expect(below, place).toBeCloseTo(16, 0);
			// The page behind a bar or a box can still be read.
			if (!/left$|right$|center/.test(place) && !phone) expect(h, place).toBeLessThan(height / 2);
			// A panel shows the choices at once, except on a phone.
			const panel = place === "left" || place === "right";
			await expect(page.getByLabel("Analytics"), place).toHaveCount(panel && !phone ? 1 : 0);
			await expect(page.getByRole("button", { name: "Reject all" })).toBeInViewport({ ratio: 1 });
		}
		await page.getByRole("button", { name: "Reject all" }).click();
		const again = await page.getByRole("button", { name: "Cookie settings" }).boundingBox();
		expect((again?.x ?? 0) + (again?.width ?? 0)).toBeGreaterThan(width - 40);
		await page.evaluate(() => localStorage.clear());
	}
});

test("choosing where the banner goes shows it there, and keeps it", async ({ page }) => {
	await signIn(page);
	await page.goto("/cookies");
	const preview = page.getByRole("region", { name: "Preview" });
	const banner = preview.getByRole("dialog");
	await preview.getByRole("button", { name: "Computer" }).click();
	await page.getByRole("radio", { name: "Bottom right" }).check({ force: true });
	const low = (await banner.boundingBox())?.y ?? 0;
	await page.getByRole("radio", { name: "Top bar" }).check({ force: true });
	await expect.poll(async () => (await banner.boundingBox())?.y).toBeLessThan(low);
	await page
		.getByRole("group", { name: "Side of the Cookie settings button" })
		.getByRole("button", { name: "Bottom right" })
		.click();
	await page.getByRole("button", { name: "Save", exact: true }).click();
	await expect(page.getByRole("button", { name: "Saved" })).toBeVisible();
	const read = async () => (await (await page.request.get("/api/v1/banner")).json()).banner;
	expect(await read()).toMatchObject({ position: "top", button_side: "right" });
	const put = { ...(await read()), position: "corner", button_side: "left" };
	expect((await page.request.put("/api/v1/banner", { data: put })).ok()).toBe(true);
});

test("an admin connects Discord, and the team sees the message there", async ({ page, errors }) => {
	await signIn(page);
	await page.goto("/settings?tab=tools");
	await expect(page.getByText("Slack, #privacy")).toBeVisible();
	await page.getByRole("button", { name: "Discord" }).click();
	const dialog = page.getByRole("dialog", { name: "Connect Discord" });
	await dialog.getByLabel("Webhook address").fill("https://example.com/hook");
	const name = `#alerts-${Date.now()}`;
	await dialog.getByLabel("Name").fill(name);
	await expect(dialog.getByRole("checkbox", { name: "A step fails" })).toBeChecked();
	await dialog.getByRole("button", { name: "Connect" }).click();
	await expect(dialog.getByRole("alert")).toContainText("https://discord.com/api/webhooks/");
	expect(errors.splice(0)).toEqual([expect.stringContaining("400")]);
	await dialog.getByLabel("Webhook address").fill("https://discord.com/api/webhooks/1/demoonly");
	await dialog.getByRole("button", { name: "Connect" }).click();
	const row = page.getByRole("listitem").filter({ hasText: name });
	await expect(row).toContainText("nothing sent yet");
	await row.getByRole("button", { name: "Send a test" }).click();
	await expect(row).toContainText("Delivered");
	await page.goto(`${COMPANY}/team`);
	await expect(page.getByRole("region", { name: "Discord" })).toContainText(
		"This is a test from Vowtro"
	);
	await page.goto("/settings?tab=tools");
	await row.getByRole("button", { name: "Disconnect" }).click();
	await page.getByRole("button", { name: "Yes, continue" }).click();
	await expect(row).toHaveCount(0);
});

test("a new category asks visitors again, and the mark follows the plan", async ({
	page,
	errors,
}) => {
	await signIn(page);
	const saved = await (await page.request.get("/api/v1/banner")).json();
	await page.goto("/cookies");
	const preview = page.getByRole("region", { name: "Preview" });
	await page.getByLabel("Title").fill("Biscuits here");
	await expect(preview.getByRole("dialog", { name: "Biscuits here" })).toBeVisible();
	await page.getByLabel("Preferences").check();
	await page.getByRole("button", { name: "Save", exact: true }).click();
	await expect(page.getByRole("button", { name: "Saved" })).toBeVisible();
	const { banner } = await (await page.request.get("/api/v1/banner")).json();
	expect(banner.version).toBe(saved.banner.version + 1);
	// The translations still say the old title.
	await expect(page.getByText("Not shown in Hindi, Tamil, German, Arabic")).toBeVisible();

	const marked = page.getByText("Protected by Vowtro");
	await page.goto("/request");
	await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
	await expect(marked).toHaveCount(0);
	// Growth keeps it where people are asked.
	await page.goto("/agree");
	await expect(marked).toBeVisible();
	await page.goto("/settings?tab=plan");
	await expect(page.getByRole("heading", { name: "You are on the Growth plan" })).toBeVisible();
	await page.getByRole("button", { name: "Remove key" }).click();
	await page.getByRole("button", { name: "Yes, continue" }).click();
	await expect(page.getByRole("heading", { name: "You are on the Free plan" })).toBeVisible();
	await page.goto("/settings?tab=tools");
	await expect(page.getByText("With Growth, or as an add-on to Starter")).toBeVisible();
	await expect(page.getByRole("button", { name: "Discord" })).toBeDisabled();
	await page.getByRole("button", { name: "Send a test" }).first().click();
	await expect(page.getByRole("alert")).toContainText("Team tools come with the Growth");
	expect(errors.splice(0)).toEqual([expect.stringContaining("403")]);
	for (const path of ["/request", "/notice", "/agree"]) {
		await page.goto(path);
		await expect(marked).toBeVisible();
	}
	await page.goto(COMPANY);
	// One on the banner and one in the sign-up form.
	await expect(page.getByText("Protected by Vowtro")).toHaveCount(2);
});

test("the notice says when the map has moved on", async ({ page }) => {
	await signIn(page);
	const res = await page.request.put("/api/v1/purposes", {
		data: { key: "research", name: "Research", description: "Asking what to build next" },
	});
	expect(res.ok()).toBe(true);
	await page.goto("/privacy-notice");
	await expect(page.getByText("Your map has changed")).toBeVisible();
	const use = page.getByRole("button", { name: "Use what the data map says now" });
	while (await use.count()) await use.first().click();
	await page.getByRole("button", { name: "Publish a new version" }).click();
	await expect(page.getByText("Matches your map")).toBeVisible();
	await page.goto("/notice");
	await expect(page.getByText(/Asking what to build next/)).toBeVisible();
});

test("the theme reaches the public form and stays readable", async ({ page }) => {
	await signIn(page);
	const before = (await (await page.request.get("/api/v1/session")).json()).theme;
	await page.goto("/settings?tab=look");
	await page.getByLabel("Company name").fill("Shopwell");
	await page.getByRole("button", { name: "Harbour" }).click();
	await page.getByText("Set each part yourself").click();
	await expect(page.getByLabel("Background", { exact: true })).toHaveValue("#101719");
	await page.getByLabel("Accent").fill("#ffd400");
	await page.getByLabel("Text", { exact: true }).fill("#1f1230");
	await page.getByLabel("Background", { exact: true }).fill("#10141c");
	await expect(page.getByText(/hard to read on this background/)).toBeVisible();
	await page.getByRole("button", { name: "Save" }).click();
	await expect(page.getByRole("button", { name: "Saved" })).toBeVisible();
	await page.goto("/request");
	await expect(page.getByText("Shopwell")).toBeVisible();
	await page.screenshot({ path: "test-results/shots/themed.png", fullPage: true });
	const { default: AxeBuilder } = await import("@axe-core/playwright");
	const { violations } = await new AxeBuilder({ page }).withRules(["color-contrast"]).analyze();
	expect(violations).toEqual([]);
	expect((await page.request.put("/api/v1/theme", { data: before })).ok()).toBe(true);
});

test("a key, a flag, a module and an incident", async ({ page, playwright }) => {
	await signIn(page);
	await page.goto("/settings?tab=keys");
	await page.getByRole("button", { name: "New key" }).click();
	await page.getByLabel("What uses it?").fill("Shop website");
	await page.getByLabel("Read feature flags").check();
	await page.getByRole("button", { name: "Create key" }).click();
	const key = await page.getByRole("dialog").locator("code").innerText();

	await page.goto("/flags");
	await page.getByRole("button", { name: "New flag" }).click();
	const dialog = page.getByRole("dialog");
	await dialog.getByLabel("Key").fill("gift-wrap");
	await dialog.getByLabel("On", { exact: true }).check();
	await dialog.getByRole("button", { name: "Save" }).click();
	await expect(page.getByText("gift-wrap", { exact: true })).toBeVisible();
	const site = await playwright.request.newContext({
		extraHTTPHeaders: { Authorization: `Bearer ${key}` },
	});
	const ask = async () =>
		(
			await (
				await site.post(new URL("/api/v1/flags/evaluate", page.url()).href, {
					data: { user_id: "u1" },
				})
			).json()
		).flags["gift-wrap"];
	expect(await ask()).toBe(true);
	await page.getByRole("button", { name: "Turn off gift-wrap" }).click();
	await expect(page.getByRole("button", { name: "Turn on gift-wrap" })).toBeVisible();
	expect(await ask()).toBe(false);

	await page.goto("/settings?tab=modules");
	await page.getByLabel("Vendors").click();
	await expect(page.getByRole("link", { name: "Vendors" })).toHaveCount(0);
	await page.getByLabel("Vendors").click();
	await expect(page.getByRole("link", { name: "Vendors" })).toBeVisible();

	await page.goto("/incidents");
	await page.getByRole("button", { name: "Report an incident" }).click();
	await page.getByLabel("What happened?").fill("Laptop lost");
	await page.getByRole("button", { name: "Save" }).click();
	await expect(page.getByText(/Due within 72 hours/).first()).toBeVisible();
	await page.getByRole("button", { name: "Mark as done" }).first().click();
	await page.getByRole("button", { name: "Yes, it is done" }).click();
	await expect(page.getByText("Done", { exact: true })).toBeVisible();

	await page.getByRole("button", { name: "Decide" }).click();
	await page.getByRole("radio", { name: /Unlikely to harm anyone/ }).check();
	await page.getByLabel("Why?").fill("The disk is encrypted");
	await page.getByRole("button", { name: "Save" }).click();
	await expect(page.getByText("Unlikely to harm anyone. The disk is encrypted")).toBeVisible();
	await page.getByRole("button", { name: "Draft the report" }).click();
	await expect(page.getByRole("dialog").locator("code")).toContainText("Pretend Company Pvt Ltd");
	await page.screenshot({ path: "test-results/shots/breach-draft.png" });
});

test("GDPR records follow the map, and a missing answer can be filled in", async ({ page }) => {
	await signIn(page);
	await page.goto("/records");
	const gap = page.getByText("Helpful Desk is outside the EEA without a safeguard");
	await page.getByRole("button", { name: /^Show all/ }).click();
	await expect(gap).toBeVisible();
	const [file] = await Promise.all([
		page.waitForEvent("download"),
		page.getByRole("link", { name: "Download as a spreadsheet" }).click(),
	]);
	expect(file.suggestedFilename()).toMatch(/\.csv$/);

	// A new name must not lose the legal answers.
	await page.getByRole("button", { name: "Edit Support" }).click();
	const dialog = page.getByRole("dialog");
	await expect(dialog.getByLabel("Legal basis")).toHaveValue("legitimate_interests");
	await dialog.getByLabel("What does it cover?").fill("Answering questions by email and chat");
	await dialog.getByRole("button", { name: "Save" }).click();
	await expect(dialog).toHaveCount(0);
	await expect(page.getByText(/Legitimate interests\. Helping people/)).toBeVisible();

	await page.goto("/vendors");
	await page.getByRole("button", { name: "Actions for Helpful Desk" }).click();
	await page.getByRole("button", { name: "Edit", exact: true }).click();
	await dialog.getByLabel("What protects it there?").selectOption("contract_clauses");
	await dialog.getByRole("button", { name: "Save" }).click();
	await expect(dialog).toHaveCount(0);
	await page.goto("/records");
	await expect(page.getByRole("heading", { name: "Support", exact: true })).toBeVisible();
	const all = page.getByRole("button", { name: /^Show all/ });
	if (await all.count()) await all.click();
	await expect(gap).toHaveCount(0);
});

test("a SOC 2 control is reviewed and keeps its history", async ({ page }) => {
	await signIn(page);
	await page.goto("/controls");
	await page.getByRole("link", { name: /Someone reviews who has access/ }).click();
	const dialog = page.getByRole("dialog");
	await dialog.getByRole("radio", { name: /It is in place/ }).check();
	await dialog.getByLabel("What did you see?").fill("Went through the list, removed one person");
	await dialog.getByRole("button", { name: "Save review" }).click();
	await expect(dialog.getByRole("listitem")).toContainText("removed one person");
	await expect(dialog.getByText("In place", { exact: true })).toBeVisible();
	await page.keyboard.press("Escape");

	await page.getByRole("button", { name: "Change the scope" }).click();
	await dialog.getByLabel(/Availability/).check();
	await dialog.getByRole("button", { name: "Save" }).click();
	await expect(page.getByRole("link", { name: /Backups run by themselves/ })).toBeVisible();

	await page.getByRole("button", { name: "Export for an auditor" }).click();
	const [file] = await Promise.all([
		page.waitForEvent("download"),
		dialog.getByRole("link", { name: "Download" }).click(),
	]);
	expect(file.suggestedFilename()).toMatch(/\.csv$/);
});

test("an objection stops a use at once and its deadline can move", async ({ page }) => {
	await signIn(page);
	await page.goto("/requests");
	await page.getByRole("button", { name: "New request" }).click();
	const dialog = page.getByRole("dialog");
	await dialog.getByLabel("What does the person want?").selectOption("objection");
	await dialog.getByLabel("Email address").fill("objects@example.com");
	await dialog.getByLabel("Marketing").check();
	await dialog.getByLabel("How did you check who they are?").fill("Signed in to the shop");
	await dialog.getByRole("button", { name: "Open request" }).click();
	await expect(page.getByText(/The uses are already stopped/)).toBeVisible();
	await page.getByRole("button", { name: "Need more time?" }).click();
	await dialog.getByLabel("Why?").fill("Many requests this week");
	await dialog.getByRole("button", { name: "Move the deadline" }).click();
	await expect(dialog.getByText("Tell the person first.", { exact: false })).toBeVisible();
	await dialog.getByLabel("I told the person, and why").check();
	await dialog.getByRole("button", { name: "Move the deadline" }).click();
	await expect(page.getByText(/Moved because: Many requests this week/)).toBeVisible();
});

test("a new column is flagged, warned about and masked", async ({ page }) => {
	await signIn(page);
	for (const action of ["restore-shop", "add-column"]) {
		expect((await page.request.post(`${COMPANY}/do/${action}`)).ok()).toBe(true);
	}
	await page.goto("/map");
	await page.getByRole("button", { name: "Look now" }).click();
	const found = page.getByRole("listitem").filter({ hasText: "orders.gift_phone in Shop" });
	await expect(found).toBeVisible();

	const opened = await page.request.post("/api/v1/requests", {
		data: {
			kind: "erasure",
			subject: { email: "rohan@example.com" },
			verified_note: "Signed in to the shop",
		},
	});
	const { id } = await opened.json();
	await page.goto(`/requests/${id}`);
	await expect(page.getByText("Not covered: orders.gift_phone")).toBeVisible();
	await page.screenshot({ path: "test-results/shots/not-covered.png", fullPage: true });
	await page.getByRole("link", { name: "data map", exact: true }).click();

	await found.getByRole("button", { name: "It is personal" }).click();
	const dialog = page.getByRole("dialog");
	await expect(dialog.getByRole("radio", { name: "Delete the whole row" })).toBeDisabled();
	await dialog.getByRole("radio", { name: "Mask it" }).check();
	const { default: AxeBuilder } = await import("@axe-core/playwright");
	const { violations } = await new AxeBuilder({ page }).include("dialog").analyze();
	expect(violations).toEqual([]);
	await page.screenshot({ path: "test-results/shots/field-rule.png" });
	await dialog.getByRole("button", { name: "Save rule" }).click();
	await expect(dialog).toHaveCount(0);
	await page.getByRole("button", { name: /^Shop database/ }).click();
	const rule = dialog.getByRole("listitem").filter({ hasText: /^orders\.gift_phone/ });
	await expect(rule).toContainText("Masked");
	await page.screenshot({ path: "test-results/shots/field-rules-card.png", fullPage: true });

	await page.goto(`/requests/${id}`);
	await expect(page.getByRole("button", { name: /Approve deletion/ })).toBeVisible();
	await expect(page.getByText("Not covered")).toHaveCount(0);
	const { proposal, round } = await (await page.request.get(`/api/v1/requests/${id}`)).json();
	const choices = proposal.map((p: { system_id: string; system: string }) => ({
		system_id: p.system_id,
		delete: p.system === "Shop database",
		reason: p.system === "Shop database" ? "" : "Not part of this test",
	}));
	const approved = await page.request.post(`/api/v1/requests/${id}/approve`, {
		data: { round, choices },
	});
	expect(approved.ok()).toBe(true);
	await expect(page.getByText(/Rows in orders stay .*masked: gift_phone/).first()).toBeVisible();
});

const BASE32 = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
/** What an authenticator app would show, `steps` half-minutes from now. */
function codeFor(secret: string, steps = 0) {
	const bits = [...secret].map((c) => BASE32.indexOf(c).toString(2).padStart(5, "0")).join("");
	const key = Buffer.from((bits.match(/.{8}/g) ?? []).map((b) => Number.parseInt(b, 2)));
	const at = Buffer.alloc(8);
	at.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30_000) + steps));
	const h = createHmac("sha1", key).update(at).digest();
	const n = h.readUInt32BE((h[19] as number) & 15) & 0x7fffffff;
	return String(n % 1_000_000).padStart(6, "0");
}

test("two-step sign-in asks for a code, and an admin can reset it", async ({ page, browser }) => {
	await signIn(page);
	const email = `two-step-${Date.now()}@demo.example`;
	const password = "a password for one test";
	await page.request.post("/api/v1/users", {
		data: { email, name: "Tara Two-step", role: "approver", password },
	});
	const theirs = await (await browser.newContext()).newPage();
	const enter = async () => {
		await theirs.goto("/");
		await theirs.getByLabel("Email address").fill(email);
		await theirs.getByLabel("Password").fill(password);
		await theirs.getByRole("button", { name: "Sign in" }).click();
	};
	await enter();
	await expect(theirs.getByRole("navigation", { name: "Main" })).toBeVisible();
	await theirs.goto("/settings?tab=account");
	await theirs.getByLabel("Your password").fill(password);
	await theirs.getByRole("button", { name: "Set it up" }).click();
	await expect(theirs.getByAltText("QR code for your authenticator app")).toBeVisible();
	const secret = await theirs.locator("code").innerText();
	await theirs.getByLabel("Code from the app").fill(codeFor(secret, -1));
	await theirs.getByRole("button", { name: "Switch on" }).click();
	await expect(theirs.getByRole("heading", { name: "Save your recovery codes" })).toBeVisible();
	expect((await theirs.locator("code").innerText()).trim().split("\n")).toHaveLength(8);
	await theirs.getByRole("button", { name: "I saved them" }).click();
	await expect(theirs.getByRole("heading", { name: "Two-step sign-in is on" })).toBeVisible();

	await theirs.context().clearCookies();
	await enter();
	const code = theirs.getByLabel("Code from your authenticator app");
	await expect(code).toBeFocused();
	await code.fill("000000");
	await theirs.getByRole("button", { name: "Sign in" }).click();
	await expect(theirs.getByText("That code is wrong or was already used.")).toBeVisible();
	await code.fill(codeFor(secret));
	await theirs.getByRole("button", { name: "Sign in" }).click();
	await expect(theirs.getByRole("navigation", { name: "Main" })).toBeVisible();

	await page.goto("/settings?tab=team");
	const row = page.getByRole("listitem").filter({ hasText: email });
	await expect(row.getByText("Two-step on")).toBeVisible();
	await row.getByRole("button", { name: "Reset two-step" }).click();
	await page.getByRole("button", { name: "Yes, continue" }).click();
	await expect(row.getByText("Two-step on")).toBeHidden();
	await theirs.context().close();
});

test("whoever can approve sets up two-step sign-in before anything else", async ({
	page,
	browser,
}) => {
	await signIn(page);
	const email = `first-step-${Date.now()}@demo.example`;
	const password = "a password for one test";
	await page.request.post("/api/v1/users", {
		data: { email, name: "Farah First", role: "approver", password },
	});
	const theirs = await (await browser.newContext()).newPage();
	// The demo's passwords are public, so it does not ask. Every other build answers like this.
	await theirs.route(/\/api\/v1\/(session|login)$/, async (route) => {
		const response = await route.fetch();
		const json = await response.json();
		if (json.user) json.two_step_needed = true;
		await route.fulfill({ response, json });
	});
	await theirs.goto("/requests");
	await theirs.getByLabel("Email address").fill(email);
	await theirs.getByLabel("Password").fill(password);
	await theirs.getByRole("button", { name: "Sign in" }).click();
	await expect(theirs.getByRole("heading", { name: "One more step, Farah First" })).toBeVisible();
	await expect(theirs.getByRole("navigation", { name: "Main" })).toBeHidden();
	const { default: AxeBuilder } = await import("@axe-core/playwright");
	expect((await new AxeBuilder({ page: theirs }).analyze()).violations).toEqual([]);

	await theirs.getByLabel("Your password").fill(password);
	await theirs.getByRole("button", { name: "Set it up" }).click();
	const secret = await theirs.locator("code").innerText();
	await theirs.getByLabel("Code from the app").fill(codeFor(secret));
	await theirs.getByRole("button", { name: "Switch on" }).click();
	// The codes are shown once, so the app waits until they are saved.
	await expect(theirs.getByRole("heading", { name: "Save your recovery codes" })).toBeVisible();
	await expect(theirs.getByRole("navigation", { name: "Main" })).toBeHidden();
	await theirs.getByRole("button", { name: "I saved them" }).click();
	await expect(theirs.getByRole("navigation", { name: "Main" })).toBeVisible();
	await theirs.goto("/settings?tab=account");
	await expect(theirs.getByText("Move it to a new phone")).toBeVisible();
	await theirs.context().close();
});

test("a language is added, translated and published", async ({ page }) => {
	await signIn(page);
	await page.goto("/languages");
	await page.getByLabel("Add a language").selectOption("mr");
	await page.getByRole("button", { name: "Save", exact: true }).click();
	const marathi = page.getByRole("button", { name: /^Marathi/ });
	// The request form is ready at once. The company's own texts, such as its banner title, are not.
	await expect(marathi).toContainText("1 of 4 pages");
	await marathi.click();
	await page.getByText("Cookie banner (1 missing)").click();
	await page.getByLabel("Biscuits here").fill("इथली बिस्किटे");
	await page.getByLabel("Name of “Marketing”").fill("ऑफर आणि बातम्या");
	await page.getByLabel("What “Marketing” is for").fill("आमचे वृत्तपत्र आणि ऑफर");
	await page.getByLabel("Name of “Reminders”").fill("आठवणी");
	await page.getByLabel("What “Reminders” is for").fill("तुम्हाला आवडलेली वस्तू पुन्हा आल्यावर");
	await page.screenshot({ path: "test-results/shots/languages-open.png", fullPage: true });
	await page.getByRole("button", { name: "Save", exact: true }).click();
	await expect(marathi).toContainText("3 of 4 pages");

	await page.getByRole("link", { name: "Translate it" }).click();
	await page.getByRole("combobox", { name: "Language", exact: true }).selectOption("mr");
	const left = page.locator("summary").getByText("Not translated");
	await expect(left.first()).toBeVisible();
	await page.getByRole("button", { name: "Fill in from the data map" }).click();
	await expect(left).toHaveCount(0);
	await page.screenshot({ path: "test-results/shots/notice-marathi.png", fullPage: true });
	// An earlier test may have published a version already, so its number says nothing.
	const saved = page.waitForResponse(
		(r) => r.url().endsWith("/api/v1/notice") && r.request().method() === "POST"
	);
	await page.getByRole("button", { name: "Publish a new version" }).click();
	expect((await saved).ok()).toBe(true);
	await page.goto("/agree?lang=mr");
	await expect(page.getByRole("checkbox", { name: "ऑफर आणि बातम्या" })).toBeVisible();
	const link = page.getByRole("link", { name: "आमची गोपनीयता सूचना वाचा" });
	await page.goto((await link.getAttribute("href")) ?? "");
	await expect(page.getByRole("heading", { name: "आम्ही कोण आहोत" })).toBeVisible();
	await page.goto("/languages");
	await expect(marathi).toContainText("Ready");
});

test("an admin tries the mail server and a webhook", async ({ page }) => {
	await signIn(page);
	await page.goto("/settings?tab=email");
	await page.getByRole("button", { name: "Send me a test" }).click();
	await expect(page.getByText("Sent to admin@demo.example")).toBeVisible();
	await page.goto("/settings?tab=webhooks");
	await page.getByRole("button", { name: "Send a test" }).first().click();
	await expect(page.getByText("Delivered").first()).toBeVisible();
	await expect(page.getByRole("alert")).toHaveCount(0);
});
