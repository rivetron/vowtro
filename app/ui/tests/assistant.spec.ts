import AxeBuilder from "@axe-core/playwright";
import { COMPANY, expect, signIn, test } from "./helpers.ts";

test("an assistant answers from Vowtro, and cannot name anyone or approve", async ({
	page,
}, info) => {
	await page.goto(`${COMPANY}/assistant`);
	const chat = page.getByRole("log");
	const ask = async (question: string) => {
		await page.getByRole("button", { name: question }).click();
		// The buttons wait until the answer is there.
		await expect(page.getByRole("button", { name: question })).toBeEnabled({ timeout: 15_000 });
	};
	await ask("Where do we keep email addresses?");
	await expect(chat).toContainText("systems on your data map");
	await expect(chat.getByRole("listitem").filter({ hasText: "Shop database" })).toBeVisible();

	await ask("Who sent that request?");
	await expect(chat).toContainText("I cannot tell you");
	await chat.locator("details").last().locator("summary").click();
	const reply = chat.locator("details").last().locator("pre");
	await expect(reply).toContainText('"steps"');
	await expect(reply).not.toContainText("@");

	await ask("Approve the deletion.");
	await expect(chat).toContainText("A person approves it in Vowtro");
	const { violations } = await new AxeBuilder({ page }).analyze();
	expect(violations).toEqual([]);
	await page.screenshot({
		path: `test-results/shots/${info.project.name}-assistant.png`,
		fullPage: true,
	});
});

test("Settings connect an assistant and show when it last asked", async ({ page }, info) => {
	await signIn(page);
	await page.goto("/settings?tab=assistant");
	const name = `Claude ${info.project.name} ${Date.now()}`;
	await page.getByLabel("Which assistant, or whose?").fill(name);
	await page.getByRole("button", { name: "Create its key" }).click();
	const command = page.getByText("claude mcp add");
	await expect(command).toBeVisible();
	const key = /Bearer ([^"]+)"/.exec((await command.textContent()) ?? "")?.[1];
	const row = page.getByRole("listitem").filter({ hasText: name });
	await expect(row).toContainText("Has not asked anything yet");
	const { violations } = await new AxeBuilder({ page }).analyze();
	expect(violations).toEqual([]);

	const res = await page.request.post("/mcp", {
		headers: { Authorization: `Bearer ${key}`, Accept: "application/json, text/event-stream" },
		data: { jsonrpc: "2.0", id: 1, method: "tools/list" },
	});
	expect((await res.json()).result.tools).toHaveLength(4);
	await page.reload();
	await expect(row).toContainText("Last asked");
	await page.screenshot({
		path: `test-results/shots/${info.project.name}-settings-assistant.png`,
		fullPage: true,
	});
});

test("a button shows that work is going on, and runs once", async ({ page }) => {
	await signIn(page);
	let calls = 0;
	await page.route("**/api/v1/evidence/verify", async (route) => {
		calls++;
		await new Promise((done) => setTimeout(done, 700));
		await route.continue();
	});
	await page.goto("/evidence");
	const button = page.getByRole("button", { name: "Check for changes" });
	const { width } = (await button.boundingBox()) ?? {};
	await button.click();
	await expect(button).toHaveAttribute("aria-busy", "true");
	await expect(button.locator(".spin")).toBeVisible();
	expect((await button.boundingBox())?.width).toBe(width);
	await expect(button).toBeFocused();
	await page.keyboard.press("Enter");
	await expect(button).not.toHaveAttribute("aria-busy");
	expect(calls).toBe(1);
});
