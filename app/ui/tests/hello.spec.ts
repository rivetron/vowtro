import { expect, signIn, test } from "./helpers.ts";

test("the console greets staff, and stays quiet on the customer's form", async ({ page }) => {
	const lines: string[] = [];
	page.on("console", (m) => lines.push(m.text()));
	await page.goto("/request");
	await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
	expect(lines).toEqual([]);
	await signIn(page);
	await page.goto("/nowhere");
	await expect(page.getByText("We checked again. Still gone.")).toBeVisible();
	expect(lines.join()).toContain("VTO-02");
});

test("staff pages carry the maker's line, and the customer's form does not", async ({
	page,
}, info) => {
	const credit = page.getByText(/^© \d{4} Rivetron · VTO-02$/);
	await page.goto("/");
	await expect(credit).toBeVisible();
	await page.goto("/request");
	await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
	await expect(credit).toHaveCount(0);
	await signIn(page);
	await page.goto("/");
	if (info.project.name === "phone") await page.getByRole("button", { name: "Menu" }).click();
	await expect(credit).toBeVisible();
});
