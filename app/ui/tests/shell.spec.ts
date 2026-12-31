import { expect, signIn, test } from "./helpers.ts";

test("the sidebar folds away and stays that way", async ({ page }, info) => {
	test.skip(info.project.name === "phone", "a phone has a menu instead");
	await signIn(page);
	await page.goto("/requests");
	const nav = page.getByRole("navigation", { name: "Main" });
	const wide = (await nav.boundingBox())?.width ?? 0;
	const fold = page.getByRole("button", { name: "Sidebar names" });
	await fold.click();
	await expect(fold).toHaveAttribute("aria-expanded", "false");
	await page.reload();
	await expect(fold).toHaveAttribute("aria-expanded", "false");
	expect((await nav.boundingBox())?.width).toBeLessThan(wide / 2);
	// Without the names on screen, screen readers still get them.
	await nav.getByRole("link", { name: "Vendors" }).click();
	await expect(page.getByRole("heading", { level: 1 })).toHaveText("Vendors");
	await fold.click();
	await expect(fold).toHaveAttribute("aria-expanded", "true");
});

test("the menu on a phone closes after a choice", async ({ page }, info) => {
	test.skip(info.project.name !== "phone", "a desktop has a sidebar instead");
	await signIn(page);
	await page.goto("/");
	await page.getByRole("button", { name: "Menu" }).click();
	await page.getByRole("dialog").getByRole("link", { name: "Evidence" }).click();
	await expect(page.getByRole("heading", { level: 1 })).toHaveText("Evidence");
	await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("the search jumps to a page and to a request", async ({ page }, info) => {
	await signIn(page);
	await page.goto("/");
	await expect(page.getByRole("heading", { level: 1 })).toHaveText("What needs you today");
	const dialog = page.getByRole("dialog");
	if (info.project.name === "phone") await page.getByRole("button", { name: /^Search/ }).click();
	else await page.keyboard.press("ControlOrMeta+k");
	await dialog.getByRole("combobox").fill("vend");
	await page.keyboard.press("Enter");
	await expect(page.getByRole("heading", { level: 1 })).toHaveText("Vendors");
	await expect(dialog).toHaveCount(0);

	await page.keyboard.press("ControlOrMeta+k");
	await dialog.getByRole("combobox").fill("VTO-00011");
	await expect(dialog.getByRole("option", { name: /Grievance for u/ })).toBeVisible();
	const { default: AxeBuilder } = await import("@axe-core/playwright");
	const { violations } = await new AxeBuilder({ page }).include("dialog").analyze();
	expect(violations).toEqual([]);
	await page.keyboard.press("Enter");
	await expect(page.getByRole("heading", { level: 1 })).toHaveText(/^Grievance for u/);
});

test("each person picks light or dark, and the customer's form keeps its own look", async ({
	page,
}) => {
	const paper = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
	await signIn(page);
	await page.goto("/settings?tab=account");
	await page.getByRole("button", { name: "Light", exact: true }).click();
	const light = await paper();
	await page.getByRole("button", { name: "Dark", exact: true }).click();
	const dark = await paper();
	expect(dark).not.toBe(light);
	await page.reload();
	await expect(page.getByRole("heading", { name: "Light or dark" })).toBeVisible();
	expect(await paper()).toBe(dark);

	await page.getByRole("button", { name: "Device" }).click();
	await page.emulateMedia({ colorScheme: "light" });
	await expect.poll(paper).toBe(light);
	await page.emulateMedia({ colorScheme: "dark" });
	await expect.poll(paper).toBe(dark);

	await page.goto("/request");
	await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
	expect(await paper()).toBe(light);
});

test("a list can be searched, filtered and sorted", async ({ page }, info) => {
	await signIn(page);
	await page.goto("/vendors");
	const rows = page.getByRole("table", { name: "vendors" }).locator("tbody tr");
	await expect(rows).toHaveCount(2);
	await expect(rows.first()).toContainText("Helpful Desk");
	if (info.project.name !== "phone") {
		await page.getByRole("button", { name: "Vendor", exact: true }).click();
		await expect(rows.first()).toContainText("Postbox Mail");
	}
	await page.getByRole("button", { name: /^Signed/ }).click();
	await expect(rows).toHaveCount(1);
	await page.getByRole("searchbox").fill("helpful");
	await expect(page.getByText("Nothing matches")).toBeVisible();
	await page.getByRole("button", { name: "Show everything" }).click();
	await expect(rows).toHaveCount(2);
});

test("a folded setting opens when the browser refuses what is in it", async ({ page }) => {
	await signIn(page);
	await page.goto("/cookies");
	const fold = page.locator("summary").filter({ hasText: "Edit" }).nth(1);
	await fold.click();
	const name = page.getByLabel("Name", { exact: true }).and(page.locator(":visible"));
	await name.fill("");
	await fold.click();
	await expect(name).toHaveCount(0);
	await page.getByRole("button", { name: "Save", exact: true }).click();
	await expect(name).toBeVisible();
	await expect(name).toBeFocused();
});

test("the button of a long form stays in reach, and comes to rest under the form", async ({
	page,
}) => {
	await signIn(page);
	await page.goto("/settings");
	const save = page.getByRole("button", { name: "Save", exact: true });
	await expect(save).toBeInViewport({ ratio: 1 });
	const last = page.getByLabel("Contact for questions");
	// The bar must not lie over a field that the keyboard has reached.
	await last.focus();
	const [field, bar] = [await last.boundingBox(), await save.boundingBox()];
	expect((field?.y ?? 0) + (field?.height ?? 0)).toBeLessThanOrEqual(bar?.y ?? 0);
	await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
	await expect(save).toBeInViewport({ ratio: 1 });
});

test("every page fits in the sidebar of a laptop, without a sideways scroll", async ({
	page,
}, info) => {
	test.skip(info.project.name === "phone", "a phone has a menu instead");
	await signIn(page);
	await page.setViewportSize({ width: 1360, height: 800 });
	await page.goto("/");
	const nav = page.getByRole("navigation", { name: "Main" });
	await expect(nav.getByRole("link", { name: "Settings" })).toBeInViewport({ ratio: 1 });
	expect(await nav.evaluate((n) => n.scrollWidth - n.clientWidth)).toBe(0);
	// On a very low screen the list scrolls, and shows the page that is open.
	await page.setViewportSize({ width: 1360, height: 560 });
	await page.goto("/settings");
	await expect(nav.getByRole("link", { name: "Settings" })).toBeInViewport({ ratio: 1 });
});

test("going back to a list brings back its search and filter, and a link to it starts fresh", async ({
	page,
}, info) => {
	await signIn(page, "viewer");
	await page.goto("/requests");
	const all = page.getByRole("button", { name: /^All/ });
	const search = page.getByRole("searchbox", { name: "Search requests" });
	await all.click();
	await search.fill("vto-0000");
	const kept = async () => {
		await expect(search).toHaveValue("vto-0000");
		await expect(all).toHaveAttribute("aria-pressed", "true");
	};
	const first = page.getByRole("link", { name: /VTO-0000/ }).first();
	await first.click();
	await page.getByRole("link", { name: "Evidence report" }).click();
	await page.getByRole("link", { name: "Back to the request" }).click();
	await page.getByRole("link", { name: "Back to requests" }).click();
	await kept();
	await first.click();
	await expect(page.getByRole("link", { name: "Back to requests" })).toBeVisible();
	await page.goBack();
	await kept();

	if (info.project.name === "phone") return;
	// Without loading the page again, because that forgets everything anyway.
	await page
		.getByRole("navigation", { name: "Main" })
		.getByRole("link", { name: "Overview" })
		.click();
	await page.getByRole("link", { name: /finished in 30 days/ }).click();
	await expect(page.getByRole("button", { name: /^Ended/ })).toHaveAttribute(
		"aria-pressed",
		"true"
	);
	await expect(search).toHaveValue("");
});
