import { expect, type Page, test } from "@playwright/test";
import { COMPANY } from "./helpers.ts";

// These use Playwright's own test, because ours opens the closed parts.

async function legalNotices(page: Page, click: () => Promise<void>) {
	const opened = page.context().waitForEvent("page");
	await click();
	const about = await opened;
	await expect(about.getByRole("heading", { level: 1, name: "About Vowtro" })).toBeVisible();
	await expect(about.getByText("© 2026 Rivetron")).toBeVisible();
	await about.close();
}

test("a website cannot take the mark off the consent questions", async ({ page }) => {
	await page.goto(COMPANY);
	await page.evaluate(() => localStorage.clear());
	const questions = page.locator("[data-vowtro-consent] fieldset");
	const mark = questions.locator("> div").last();
	await expect(mark).toBeVisible();
	const before = await mark.boundingBox();

	const hide =
		"display: none !important; opacity: 0 !important; font-size: 0 !important; position: absolute !important; left: -9999px !important; transform: scale(0) !important; color: white !important; clip-path: inset(50%) !important";
	await page.addStyleTag({
		content: `[data-vowtro-consent] fieldset > div:last-child, [data-vowtro-consent] fieldset > div:last-child * { ${hide} }`,
	});
	expect(await mark.boundingBox()).toEqual(before);

	expect(await mark.evaluate((el) => el.shadowRoot)).toBeNull();
	await mark.evaluate((el: HTMLElement, css) => {
		el.style.cssText = css;
		el.hidden = true;
		el.className = "hidden";
	}, hide);
	await expect.poll(() => mark.boundingBox()).toEqual(before);
	await mark.evaluate((el) => {
		el.innerHTML = "";
		el.remove();
	});
	await expect.poll(async () => (await mark.boundingBox())?.height).toBe(before?.height);

	// The banner may be in the way, and answering it is not what this is about.
	await page.addStyleTag({ content: "body { padding-bottom: 60vh }" });
	await mark.scrollIntoViewIfNeeded();
	await mark.evaluate((el) => el.scrollIntoView({ block: "start" }));
	await legalNotices(page, () => mark.click({ position: { x: 60, y: 14 } }));
});

test("a website cannot reach into the cookie banner", async ({ page }) => {
	await page.goto(COMPANY);
	const banner = () =>
		page.evaluateHandle(
			() =>
				[...document.body.children].findLast(
					(el) => el instanceof HTMLDivElement && el.style.all === "initial"
				) as HTMLDivElement
		);
	await expect.poll(async () => (await banner()).evaluate((el) => !!el)).toBe(true);
	const host = await banner();
	expect(await host.evaluate((el) => el.shadowRoot)).toBeNull();
	await page.addStyleTag({
		content: "body > div { opacity: 0 !important; transform: scale(0) !important; height: 0 }",
	});
	await host.evaluate((el) => {
		el.style.cssText = "display: none; opacity: 0";
	});
	await expect
		.poll(() =>
			host.evaluate((el) => {
				const { opacity, transform, display } = getComputedStyle(el);
				return [opacity, transform, display];
			})
		)
		.toEqual(["1", "none", "inline"]);
});
