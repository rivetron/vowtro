import AxeBuilder from "@axe-core/playwright";
import { expect, signIn, test } from "./helpers.ts";

const PAGES: [string, string][] = [
	["/", "What needs you today"],
	["/requests", "Requests"],
	["/map", "Data map"],
	["/consent", "Consent"],
	["/consent?show=ask", "Consent"],
	["/consent?show=page", "Consent"],
	["/consent?show=whatsapp", "Consent"],
	["/cookies", "Cookie banner"],
	["/cookies?show=install", "Cookie banner"],
	["/cookies?show=answers", "Cookie banner"],
	["/privacy-notice", "Privacy notice"],
	["/languages", "Languages"],
	["/vendors", "Vendors"],
	["/incidents", "Incidents"],
	["/flags", "Feature flags"],
	["/evidence", "Evidence"],
	["/records", "GDPR records"],
	["/controls", "SOC 2 readiness"],
	["/controls?control=VC-11", "SOC 2 readiness"],
	["/settings?tab=look", "Settings"],
	["/settings?tab=plan", "Settings"],
	["/settings?tab=modules", "Settings"],
	["/settings?tab=team", "Settings"],
	["/settings?tab=signon", "Settings"],
	["/settings?tab=email", "Settings"],
	["/settings?tab=platform", "Settings"],
	["/settings?tab=keys", "Settings"],
	["/settings?tab=tools", "Settings"],
	["/settings?tab=webhooks", "Settings"],
	["/settings?tab=usage", "Settings"],
	["/settings?tab=backup", "Settings"],
	["/settings?tab=account", "Settings"],
	["/request", "Your data, your choice"],
	["/notice", "Privacy notice"],
	["/about", "About Vowtro"],
	["/agree", "Your choice"],
	["/choices", "See your choices"],
	["/request?lang=hi", "आपका डेटा, आपकी पसंद"],
	["/request?lang=ta", "உங்கள் தரவு, உங்கள் தேர்வு"],
	["/request?lang=de", "Ihre Daten, Ihre Entscheidung"],
	["/request?lang=ar", "بياناتك، اختيارك"],
	["/notice?lang=hi", "गोपनीयता सूचना"],
	["/notice?lang=ar", "إشعار الخصوصية"],
	["/agree?lang=ta", "உங்கள் தேர்வு"],
	["/agree?lang=ar", "اختيارك"],
	["/choices?lang=ar", "اطّلع على اختياراتك"],
];
const PUBLIC = /^\/(request|notice|agree|choices)\b(?!s)/;

const CHECKS = PAGES.flatMap(([path, title]) => [
	{ path, title, look: "light" },
	// The customer's own pages have one look, chosen in Settings.
	...(PUBLIC.test(path) ? [] : [{ path, title, look: "dark" }]),
]);

for (const { path, title, look } of CHECKS) {
	test(`${path} fits the screen and is accessible in ${look}`, async ({ page }, info) => {
		await page.addInitScript((l) => localStorage.setItem("vowtro-look", l), look);
		await signIn(page);
		await page.goto(path);
		await expect(page.getByRole("heading", { level: 1 })).toHaveText(title);
		await expect(page.getByText("Loading…")).toHaveCount(0);
		const wide = await page.evaluate(
			() => document.documentElement.scrollWidth - document.documentElement.clientWidth
		);
		expect(wide, "sideways scroll").toBeLessThanOrEqual(0);
		const { violations } = await new AxeBuilder({ page }).analyze();
		expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(" | ")}`)).toEqual(
			[]
		);
		await page.screenshot({
			path: `test-results/shots/${info.project.name}-${look}${path.replace(/\W+/g, "-")}.png`,
			fullPage: true,
		});
	});
}

test("viewers cannot approve or change settings", async ({ page }) => {
	await signIn(page, "viewer");
	await page.goto("/requests");
	await expect(page.getByRole("heading", { level: 1 })).toHaveText("Requests");
	await expect(page.getByRole("button", { name: "New request" })).toHaveCount(0);
	await page.goto("/settings");
	await expect(page.getByRole("button", { name: "Team" })).toHaveCount(0);
	await expect(page.getByRole("heading", { name: "Change your password" })).toBeVisible();
});

test("a wrong password says so", async ({ page, errors }) => {
	await page.goto("/");
	await page.getByLabel("Email address").fill("admin@demo.example");
	await page.getByLabel("Password").fill("not the password");
	await page.getByRole("button", { name: "Sign in" }).click();
	await expect(page.getByText("The email or password is wrong.")).toBeVisible();
	expect(errors.length).toBe(1);
	errors.length = 0;
});

test("the page behind a dialog stays still, and the dialog has even margins", async ({ page }) => {
	await signIn(page);
	await page.goto("/map");
	await page.getByRole("button", { name: "Add to the map" }).click();
	await page.getByRole("button", { name: /One system, step by step/ }).click();
	const dialog = page.getByRole("dialog");
	await dialog.getByRole("button", { name: "PostgreSQL" }).click();
	await dialog.getByLabel("Name", { exact: true }).waitFor();
	const seen = await dialog.evaluate((d) => {
		const box = d.getBoundingClientRect();
		const field = (d.querySelector("select") as HTMLElement).getBoundingClientRect();
		return {
			page: getComputedStyle(document.documentElement).overflowY,
			uneven: Math.abs(field.left - box.left - (box.right - field.right)),
			select: field.height,
		};
	});
	expect(seen.page).toBe("hidden");
	expect(seen.uneven).toBeLessThanOrEqual(1);
	expect(seen.select).toBeGreaterThanOrEqual(39);
	await page.keyboard.press("Escape");
	await expect(dialog).toHaveCount(0);
});

test("every kind of store can be found by name, and shows its own fields", async ({
	page,
}, info) => {
	await signIn(page);
	await page.goto("/map");
	await page.getByRole("button", { name: "Add to the map" }).click();
	await page.getByRole("button", { name: /One system, step by step/ }).click();
	const dialog = page.getByRole("dialog");
	const search = dialog.getByLabel("What is it?");
	const shot = (name: string) =>
		page.screenshot({ path: `test-results/shots/${info.project.name}-${name}.png` });
	const clean = async () => {
		const { violations } = await new AxeBuilder({ page }).include("dialog").analyze();
		expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(" | ")}`)).toEqual(
			[]
		);
		expect(await dialog.evaluate((d) => d.scrollWidth - d.clientWidth)).toBeLessThanOrEqual(0);
	};
	await search.waitFor();
	await clean();
	await shot("kinds");
	for (const [words, kind, field, name] of [
		["redis", "Redis", "Key that stops use", "keys"],
		["kafka", "Apache Kafka", "Queue or topic for Vowtro’s messages", "topics"],
		["victoria", "VictoriaMetrics", "Label", "series"],
		["mongo", "MongoDB", "Match column", "tables"],
	] as const) {
		await search.fill(words);
		await dialog.getByRole("button", { name: kind, exact: true }).click();
		await expect(dialog.getByLabel(field).first()).toBeVisible();
		await clean();
		await shot(`kind-${name}`);
		await dialog.getByRole("button", { name: "Change" }).click();
	}
	// One that nobody has tried says so, and a name nobody knows still leads somewhere.
	await search.fill("snowflake");
	await dialog.getByRole("button", { name: "Snowflake" }).click();
	await expect(dialog.getByText("Not tried yet")).toBeVisible();
	await dialog.getByRole("button", { name: "Change" }).click();
	await search.fill("abacus");
	await expect(dialog.getByText("One of these still works")).toBeVisible();
	await expect(dialog.getByRole("button", { name: "Your own code" })).toBeVisible();
});

test("a form marks everything it still needs", async ({ page }) => {
	await signIn(page);
	await page.goto("/consent");
	await page.getByRole("button", { name: "Record consent" }).click();
	const dialog = page.getByRole("dialog");
	const email = dialog.getByLabel("Email address");
	const uses = dialog.getByRole("group", { name: "What did they agree to?" });
	const notice = dialog.getByLabel("Which version of your notice did they see?");
	await dialog.getByRole("button", { name: "Record", exact: true }).click();
	await expect(email).toBeFocused();
	for (const field of [email, notice]) await expect(field).toHaveAttribute("aria-invalid", "true");
	await expect(uses).toHaveAccessibleDescription("Choose at least one.");
	const { violations } = await new AxeBuilder({ page }).analyze();
	expect(violations).toEqual([]);

	await uses.getByLabel("Marketing").check();
	await expect(uses.getByText("Choose at least one.")).toBeHidden();
	// Either one says who it is.
	await dialog.getByLabel("Phone number").fill("+919811122233");
	await expect(email).not.toHaveAttribute("aria-invalid");
	await expect(notice).toHaveAttribute("aria-invalid", "true");
});
