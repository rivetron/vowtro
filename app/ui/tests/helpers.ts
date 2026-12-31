import { readFile } from "node:fs/promises";
import {
	test as base,
	expect,
	type FullConfig,
	type Page,
	request,
	type TestInfo,
} from "@playwright/test";

export const COMPANY = process.env.COMPANY_URL ?? "http://localhost:8091";
export { expect };

/**
 * The banner and the mark sit in closed shadow roots, where Playwright cannot look. This opens them for a test.
 * Whoever writes the page could do the same, which is why the licence also asks to keep the mark.
 */
export const openRoots = (page: Page) =>
	page.addInitScript(() => {
		const attach = Element.prototype.attachShadow;
		Element.prototype.attachShadow = function (init) {
			return attach.call(this, { ...init, mode: "open" });
		};
	});

/** Fails a test when the page logs an error, unless the test expects a refused call. */
export const test = base.extend<{ errors: string[] }>({
	errors: [
		async ({ page }, use) => {
			const errors: string[] = [];
			await openRoots(page);
			page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
			page.on("pageerror", (e) => errors.push(e.message));
			await use(errors);
			expect(errors).toEqual([]);
		},
		{ auto: true },
	],
});

const ROLES = ["admin", "approver", "viewer"] as const;
type Role = (typeof ROLES)[number];
const file = (role: Role) => `test-results/${role}.json`;

/** Runs once before all tests. One sign-in per role stays far under the sign-in limit. */
export default async function signInAll({ projects }: FullConfig) {
	await Promise.all(
		ROLES.map(async (role) => {
			const context = await request.newContext({ baseURL: projects[0]?.use.baseURL });
			const res = await context.post("/api/v1/login", {
				data: { email: `${role}@demo.example`, password: "vowtro-demo-password" },
			});
			if (!res.ok()) throw new Error(`cannot sign in as ${role}: ${res.status()}`);
			await context.storageState({ path: file(role) });
			await context.dispose();
		})
	);
}

export async function signIn(page: Page, role: Role = "admin") {
	const { cookies } = JSON.parse(await readFile(file(role), "utf8"));
	await page.context().addCookies(cookies);
}

export const MAIL = process.env.MAIL_URL ?? "http://localhost:8092";

/** An address nobody else in this run uses, because each may get only three emails a day. */
export const someone = (name: string, info: TestInfo) =>
	`${name}.${info.project.name}.${Date.now().toString(36)}@example.net`;

/** Waits for the newest email to someone and returns the private link in it. */
export async function linkFor(page: Page, address: string, subject: RegExp) {
	let link = "";
	await expect(async () => {
		const found = await page.request.get(`${MAIL}/api/v1/search?query=to:${address}`);
		const { messages } = await found.json();
		const m = messages.find((x: { Subject: string }) => subject.test(x.Subject));
		expect(m).toBeTruthy();
		const { Text } = await (await page.request.get(`${MAIL}/api/v1/message/${m.ID}`)).json();
		link = Text.match(/http\S+\/(?:choices|request)#\S+/)?.[0] ?? "";
		expect(link).toBeTruthy();
	}).toPass({ timeout: 15_000 });
	return link;
}
