import AxeBuilder from "@axe-core/playwright";
import type { Page, TestInfo } from "@playwright/test";
import { COMPANY, expect, linkFor, signIn, someone, test } from "./helpers.ts";

async function fine(page: Page, shot: string, info: TestInfo) {
	const wide = await page.evaluate(
		() => document.documentElement.scrollWidth - document.documentElement.clientWidth
	);
	expect(wide, "sideways scroll").toBeLessThanOrEqual(0);
	const { violations } = await new AxeBuilder({ page }).analyze();
	expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(" | ")}`)).toEqual([]);
	await page.screenshot({
		path: `test-results/shots/${info.project.name}-consent-${shot}.png`,
		fullPage: true,
	});
}

const title = (page: Page) => page.getByRole("heading", { level: 1 });

test("someone agrees on the page, confirms by email and takes it back", async ({ page }, info) => {
	const email = someone("meera", info);
	await page.goto("/agree");
	await expect(title(page)).toHaveText("Your choice");
	const marketing = page.getByRole("checkbox", { name: "Marketing" });
	await expect(marketing).not.toBeChecked();
	await page.getByLabel("Your email address").fill(email);
	await page.getByRole("button", { name: "Save my choices" }).click();
	await expect(page.getByText("Tick at least one use")).toBeVisible();
	await marketing.check();
	await expect(page.getByText("Tick at least one use")).toBeHidden();
	await page.getByRole("button", { name: "Save my choices" }).click();
	const adult = page.getByRole("checkbox", { name: "I am 18 or older" });
	await expect(adult).toBeFocused();
	await expect(adult).toHaveAccessibleDescription(/18 or older/);
	await adult.check();
	await expect(page.locator("[aria-invalid]")).toHaveCount(0);
	await fine(page, "agree", info);
	await page.getByRole("button", { name: "Save my choices" }).click();
	await expect(title(page)).toHaveText("Check your inbox");

	await page.goto(await linkFor(page, email, /Confirm/));
	await expect(title(page)).toHaveText("Is this right?");
	await expect(page.getByText("m***@example.net")).toBeVisible();
	await fine(page, "confirm", info);
	await page.getByRole("button", { name: "Yes, I agree" }).click();
	await expect(title(page)).toHaveText("Your choices are saved");

	// Changing it later takes one link and one tap.
	await page.getByRole("button", { name: "See or change my choices" }).click();
	await expect(title(page)).toHaveText("See your choices");
	await page.getByLabel("Your email address").fill(email);
	await page.getByRole("button", { name: "Send me the link" }).click();
	await expect(page.getByRole("status")).toContainText("on its way");
	await page.goto(await linkFor(page, email, /Your choices at/));
	await expect(marketing).toBeChecked();
	await expect(page.getByRole("checkbox", { name: "Reminders" })).not.toBeChecked();
	await fine(page, "choices", info);
	await page.getByRole("button", { name: "No to all" }).click();
	await expect(title(page)).toHaveText("Your choices are saved");
	await page.getByRole("button", { name: "See or change my choices" }).click();
	await expect(marketing).not.toBeChecked();
});

test("the page speaks Hindi, and a link that ended offers a new one", async ({
	page,
	errors,
}, info) => {
	await page.goto("/agree");
	await page.getByLabel("Language").selectOption("hi");
	await expect(title(page)).toHaveText("आपकी पसंद");
	await expect(page.getByRole("checkbox", { name: "ऑफ़र और समाचार" })).toBeVisible();
	expect(await page.evaluate(() => document.documentElement.lang)).toBe("hi");
	await fine(page, "hindi", info);
	await page.goto("/choices#broken");
	await expect(page.getByRole("alert")).toBeVisible();
	await expect(page.getByRole("button")).toBeVisible();
	expect(errors.length).toBe(1);
	errors.length = 0;
});

test("the team asks by email and the person says no", async ({ page }, info) => {
	const email = someone("arif", info);
	await signIn(page, "approver");
	await page.goto("/consent?show=ask");
	await page.getByLabel("Email addresses").fill(`${email}, leela@example.com`);
	await page.getByRole("checkbox", { name: "Reminders" }).uncheck();
	await page.getByLabel("Why may you write to them?").fill("They bought from us this year");
	await page.getByRole("button", { name: "Send to 2 people" }).click();
	await expect(page.getByRole("status").filter({ hasText: "on the way" })).toHaveText(
		"1 email on the way. 1 agreed already."
	);
	await fine(page, "ask", info);
	const link = await linkFor(page, email, /would like your permission/);
	await page.goto(link);
	await expect(page.getByRole("checkbox")).toHaveCount(1);
	await page.getByRole("button", { name: "No to all" }).click();
	await expect(title(page)).toHaveText("Your choices are saved");

	await page.goto("/consent?show=ask");
	await expect(page.getByRole("row", { name: /a\*\*\*@example\.net/ }).first()).toContainText(
		"Answered"
	);
	await page.getByLabel("Email addresses").fill(email);
	await page.getByLabel("Why may you write to them?").fill("Another try");
	await page.getByRole("checkbox", { name: "Reminders" }).uncheck();
	await page.getByRole("button", { name: "Send to 1 person" }).click();
	await expect(page.getByText("1 said no before")).toBeVisible();
});

test("a website's own form asks, and the team can show what was read", async ({ page }, info) => {
	const email = someone("zubin", info);
	await page.goto(COMPANY);
	const banner = page.getByRole("dialog", { name: "Cookies on this site" });
	await banner.getByRole("button", { name: "Reject all" }).click();
	const form = page.locator("#sign-up");
	await form.getByLabel("Email address").fill(email);
	await expect(form.getByLabel("I am 18 or older")).toBeHidden();
	await form.getByRole("checkbox", { name: /Marketing/ }).check();
	const box = await new AxeBuilder({ page }).include("#sign-up").analyze();
	expect(box.violations).toEqual([]);
	await form.screenshot({ path: `test-results/shots/${info.project.name}-consent-form.png` });
	await form.getByRole("button", { name: "Sign up" }).click();
	expect(
		await form.getByLabel("I am 18 or older").evaluate((e: HTMLInputElement) => e.validationMessage)
	).toContain("18 or older");
	await form.getByLabel("I am 18 or older").check();
	await form.getByRole("button", { name: "Sign up" }).click();
	await expect(page.getByText("Vowtro has your answers")).toBeVisible();
	// Vowtro tells the company a moment later, and the page shows it without a reload.
	const told = page.locator("#events");
	await expect(told.getByText("Agreed to marketing").first()).toBeVisible();
	// Other tests cause events too, so this opens a card about a new consent and not just the newest one.
	const card = told.locator(".cards > li", { hasText: "Agreed to marketing" }).first();
	await card.getByText("The message as sent").click();
	await expect(
		told.locator("details[open]").getByText('"event": "consent.granted"').first()
	).toBeVisible();
	const company = await new AxeBuilder({ page }).analyze();
	expect(company.violations).toEqual([]);
	expect(
		await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)
	).toBeLessThanOrEqual(0);
	await page.screenshot({
		path: `test-results/shots/${info.project.name}-company.png`,
		fullPage: true,
	});

	await signIn(page, "viewer");
	await page.goto("/consent");
	await page.getByRole("searchbox").fill("z***@example.net");
	await page
		.getByRole("button", { name: /^Proof for z/ })
		.first()
		.click();
	const proof = page.getByRole("dialog", { name: "Proof of consent" });
	await expect(proof).toContainText("Newsletters and offers");
	await expect(proof).toContainText("API key Sign-up form");
	await fine(page, "proof", info);
});

test("the banner follows a browser that asks not to share data", async ({ page }) => {
	const kept = () =>
		page.evaluate(() => JSON.parse(localStorage.getItem("vowtro-consent") ?? "null"));
	const banner = page.getByRole("dialog", { name: "Cookies on this site" });
	await page.goto(COMPANY);
	await expect(banner).not.toContainText("not to sell or share");
	await banner.getByRole("button", { name: "Accept all" }).click();
	expect((await kept()).allowed).toContain("marketing");

	await page.addInitScript(() =>
		Object.defineProperty(navigator, "globalPrivacyControl", { value: true })
	);
	const proof = page.waitForRequest((r) => r.url().endsWith("/banner/choices"));
	await page.reload();
	expect((await proof).postDataJSON()).toMatchObject({ action: "signal", signal: true });
	await expect.poll(async () => (await kept()).allowed).toEqual(["necessary", "analytics"]);
	expect(
		await page.evaluate(() =>
			(window as unknown as { Vowtro: { allowed: (c: string) => boolean } }).Vowtro.allowed(
				"marketing"
			)
		)
	).toBe(false);

	// A first visit: accepting all leaves marketing off, and a tick of their own turns it on.
	await page.evaluate(() => localStorage.clear());
	await page.reload();
	await expect(banner).toContainText("not to sell or share");
	await banner.getByRole("button", { name: "Accept all" }).click();
	expect((await kept()).allowed).toEqual(["necessary", "analytics"]);
	await page.getByRole("button", { name: "Cookie settings" }).click();
	await banner.getByRole("checkbox", { name: /Marketing/ }).check();
	const box = await new AxeBuilder({ page }).analyze();
	expect(box.violations).toEqual([]);
	await banner.getByRole("button", { name: /Save/ }).click();
	await page.reload();
	await expect(page.getByRole("button", { name: "Cookie settings" })).toBeVisible();
	expect((await kept()).allowed).toContain("marketing");
});

test("someone answers on WhatsApp and stops again", async ({ page }, info) => {
	const from = `9170000${String(Date.now()).slice(-6)}${info.project.name.length % 10}`.slice(
		0,
		12
	);
	await page.goto(`${COMPANY}/phone/919800000000?from=%2B${from}&text=Hello`);
	const chat = page.locator("#chat");
	await page.getByRole("button", { name: "Send" }).click();
	await chat.getByRole("button", { name: "English" }).click();
	await expect(chat).toContainText("Are you 18 or older?");
	await chat.getByRole("button", { name: "Yes" }).click();
	await expect(chat).toContainText("Newsletters and offers");
	await chat.getByRole("button", { name: "Yes" }).click();
	await expect(chat).toContainText("back in stock");
	await chat.getByRole("button", { name: "No", exact: true }).click();
	await expect(chat).toContainText("Your choices are saved");
	await page.screenshot({ path: `test-results/shots/${info.project.name}-consent-whatsapp.png` });
	const link = await chat.getByRole("link").last().getAttribute("href");
	await page.getByLabel("Message").fill("STOP");
	await page.getByRole("button", { name: "Send" }).click();
	await expect(chat).toContainText("taken back everything");
	await page.goto(link ?? "");
	await expect(page.getByRole("checkbox", { name: "Marketing" })).not.toBeChecked();
});

test("an older list is looked at before it is imported", async ({ page }, info) => {
	const email = someone("ila", info);
	await signIn(page);
	await page.goto("/consent");
	await page.getByRole("button", { name: "Import a list" }).click();
	const dialog = page.getByRole("dialog");
	await dialog.getByLabel("Your list").setInputFiles({
		name: "list.csv",
		mimeType: "text/csv",
		buffer: Buffer.from(`email,purpose\n${email},Marketing\nnot an address,Marketing\n`),
	});
	await dialog.getByRole("button", { name: "Check the list" }).click();
	await expect(dialog).toContainText("Line 3: the email address is not valid");
	await fine(page, "import", info);
	await dialog.getByRole("button", { name: "Import 1 consent" }).click();
	await expect(page.getByRole("dialog", { name: "List imported" })).toBeVisible();
	await page.keyboard.press("Escape");
	await page.getByRole("button", { name: /^No proof/ }).click();
	await expect(page.getByRole("row", { name: /i\*\*\*@example\.net/ }).first()).toBeVisible();
});
