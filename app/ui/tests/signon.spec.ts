import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";
import { expect, signIn, test } from "./helpers.ts";

const provider = (page: Page) => page.getByRole("button", { name: "Continue with Harbour ID" });

async function fine(page: Page, shot: string) {
	const wide = await page.evaluate(
		() => document.documentElement.scrollWidth - document.documentElement.clientWidth
	);
	expect(wide, "sideways scroll").toBeLessThanOrEqual(0);
	const { violations } = await new AxeBuilder({ page }).analyze();
	expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(" | ")}`)).toEqual([]);
	await page.screenshot({
		path: `test-results/shots/${test.info().project.name}-signon-${shot}.png`,
	});
}

test("someone signs in with their account at work, and lands where they were going", async ({
	page,
}) => {
	await page.goto("/requests?open=true");
	await fine(page, "door");
	await provider(page).click();
	await expect(page.getByRole("heading", { level: 1 })).toHaveText("Harbour ID");
	await fine(page, "provider");
	await page.getByRole("button", { name: /Vani Viewer/ }).click();
	await expect(page.getByRole("heading", { level: 1 })).toHaveText("Requests");
	expect(new URL(page.url()).search).toBe("?open=true");

	// They came from the provider, so nothing here asks for a password they may not have.
	await page.goto("/settings?tab=account");
	await expect(page.getByLabel("New password")).toBeVisible();
	await expect(page.getByLabel("Current password")).toHaveCount(0);
	await expect(page.getByLabel("Your password")).toHaveCount(0);
});

test("someone who is not on the team is told what to do", async ({ page }) => {
	await page.goto("/");
	await provider(page).click();
	await page.getByRole("button", { name: /Karan Shah/ }).click();
	await expect(page.getByRole("alert")).toContainText("not on the team here");
	await fine(page, "refused");
	// Going back from the provider does not leave the button waiting.
	await provider(page).click();
	await expect(page.getByRole("heading", { level: 1 })).toHaveText("Harbour ID");
	await page.goBack();
	await expect(provider(page)).not.toHaveAttribute("aria-busy", "true");
});

test("an admin sees how the provider is connected", async ({ page }) => {
	await signIn(page);
	await page.goto("/settings?tab=signon");
	await expect(page.getByText("On, with Harbour ID")).toBeVisible();
	await expect(page.getByText("/api/v1/sso/callback")).toBeVisible();
	await expect(page.getByLabel("Client secret")).toHaveValue("");
	// Whoever came with a password cannot switch passwords off.
	await expect(page.getByLabel("No more passwords")).toBeDisabled();
	await page.getByRole("button", { name: "Save" }).click();
	await expect(page.getByRole("button", { name: "Save" })).not.toHaveAttribute("aria-busy", "true");
	await expect(page.getByRole("alert")).toHaveCount(0);

	await page.getByLabel("Provider", { exact: true }).selectOption("microsoft");
	await expect(page.getByText("“Continue with Microsoft”")).toBeVisible();
	await page.getByLabel("Directory (tenant) ID").fill("common");
	await page.getByLabel("Client secret").fill("x");
	await fine(page, "setup");
});
