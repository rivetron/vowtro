import AxeBuilder from "@axe-core/playwright";
import { COMPANY, expect, linkFor, MAIL, signIn, someone, test } from "./helpers.ts";

test("withdraw, approve, catch returned data, approve again, report", async ({
	page,
	request,
}, info) => {
	const phone = info.project.name === "phone";
	const email = phone ? "kabir@example.com" : "neha@example.com";
	await signIn(page, "approver");
	await page.goto("/requests");
	await page.getByRole("button", { name: "New request" }).click();
	const dialog = page.getByRole("dialog");
	await dialog.getByLabel("What does the person want?").selectOption("withdrawal");
	await dialog.getByLabel("Email address").fill(email);
	await dialog.getByLabel("Marketing").check();
	await dialog.getByLabel("How did you check who they are?").fill("Signed in to the shop");
	await dialog.getByRole("button", { name: "Open request" }).click();

	await expect(page.getByRole("heading", { name: "Decide what is deleted" })).toBeVisible();
	const { violations } = await new AxeBuilder({ page }).analyze();
	expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(" | ")}`)).toEqual([]);
	// The shop still needs the data for orders, so it is not selected.
	await expect(page.getByLabel("Delete from Shop database")).not.toBeChecked();
	await expect(page.getByLabel("Why keep in Shop database")).toHaveValue("Still used for Orders");
	await page.getByLabel("Delete from Google Analytics").uncheck();
	await page.getByLabel("Why keep in Google Analytics").fill("Holds no names");
	await page.getByLabel("Delete from Support desk").uncheck();
	await page.getByLabel("Why keep in Support desk").fill("Open support question");
	await page.screenshot({
		path: `test-results/shots/${info.project.name}-approve.png`,
		fullPage: true,
	});
	await page.getByRole("button", { name: "Approve deletion from 2 systems" }).click();
	// Vowtro has no connection to this one, so a person stops the use and says so.
	await page.getByRole("button", { name: "I did this by hand" }).click();
	await dialog.getByLabel("What did you do, and where is the proof?").fill("Opted out, ticket 7");
	await dialog.getByRole("button", { name: "Confirm" }).click();
	await expect(page.getByText("Watching for returns").first()).toBeVisible();

	await request.post(`${COMPANY}/do/sync-mail?email=${email}`);
	await expect(page.getByRole("heading", { name: "Deleted data came back" })).toBeVisible();
	await page.getByRole("button", { name: "Approve deletion from 1 system" }).click();
	await expect(
		page.getByText("Deleted from 2 systems and still gone at the last check").first()
	).toBeVisible({ timeout: 40_000 });
	await expect(page.getByText("details were wiped")).toBeVisible();
	await page.screenshot({
		path: `test-results/shots/${info.project.name}-completed.png`,
		fullPage: true,
	});

	await page.getByRole("link", { name: "Evidence report" }).click();
	const row = page.getByRole("row", { name: /Email tool/ });
	await expect(row).toContainText("1 record removed");
	await expect(row).toContainText("1 time");
	// The shop kept its data, so its use was checked again.
	await expect(page.getByRole("row", { name: /Shop database/ })).toContainText(
		"Still stopped after"
	);
	await expect(page.getByRole("row", { name: /Loyalty points/ })).toContainText("1 record removed");
	// The service that reads the event stream said by itself that it had stopped.
	await expect(page.getByText(/Recommendations service confirmed the stop/)).toBeVisible();
	await expect(page.getByText(/entries are in order and unchanged/)).toBeVisible();
	await expect(page.getByText(email)).toHaveCount(0);
	await page.screenshot({
		path: `test-results/shots/${info.project.name}-report.png`,
		fullPage: true,
	});

	await page.getByRole("link", { name: "Back to the request" }).click();
	await expect(page.getByRole("link", { name: "Evidence report" })).toBeVisible();
	// It has ended, so the list opens where it can be seen.
	await page.getByRole("link", { name: "Back to requests" }).click();
	await expect(page.getByRole("heading", { name: "Requests", level: 1 })).toBeVisible();
	await expect(page.getByRole("button", { name: /^Ended/ })).toHaveAttribute(
		"aria-pressed",
		"true"
	);
});

test("a request from the form waits for an identity check", async ({ page }, info) => {
	// Both sizes run at once, and only the first letter shows.
	const email = `${info.project.name}.form@example.com`;
	const shown = `${email[0]}***@example.com`;
	await page.goto("/request");
	await page.getByLabel("Delete my data").check();
	await page.getByLabel("Email address").fill(email);
	await page.getByRole("button", { name: "Send request" }).click();
	await expect(page.getByText("We have your request")).toBeVisible();
	await expect(page.getByText("Open it and confirm that it was you")).toBeVisible();

	await signIn(page);
	await page.goto("/requests");
	await page
		.getByRole("link", { name: `Deletion for ${shown}` })
		.first()
		.click();
	await page.getByLabel("How did you check?").fill("Replied from the address on file");
	await page.getByRole("button", { name: "Identity confirmed, start" }).click();
	await expect(page.getByText(/Nothing was found in/)).toBeVisible();

	// What is kept needs a reason for the evidence and one for the person. Both are marked at once.
	const approve = page.getByRole("button", { name: /^Approve deletion/ });
	const why = page.getByLabel("Why keep in AI support bot");
	const tell = page.getByLabel("Tell them what you keep, and why");
	await page.getByLabel("Delete from AI support bot").uncheck();
	await approve.click();
	await expect(why).toBeFocused();
	for (const field of [why, tell]) {
		await expect(field).toHaveAttribute("aria-invalid", "true");
		await expect(field).toHaveAccessibleDescription(/fill/i);
	}
	await why.fill("Open question");
	await expect(why).not.toHaveAttribute("aria-invalid");
	await tell.fill("  ");
	await approve.click();
	await expect(tell).toBeFocused();
	await expect(tell).toHaveAttribute("aria-invalid", "true");
	await tell.fill("We keep your open question until it is answered.");
	await expect(page.locator("[aria-invalid]")).toHaveCount(0);

	await page.getByRole("button", { name: "Close without deleting" }).click();
	await page.getByLabel("Why?").fill("Not a customer");
	await page.getByLabel(`Email to ${shown}`).fill("We hold no data about you.");
	await page.getByRole("button", { name: "Close request" }).click();
	await expect(page.getByText("Closed", { exact: true })).toBeVisible();
});

test("someone nobody knows is looked for once, and told so", async ({ page }, info) => {
	test.skip(info.project.name === "phone", "the same steps");
	test.slow();
	const email = someone("quill", info);
	await page.goto("/request");
	await page.getByLabel("Delete my data").check();
	await page.getByLabel("Email address").fill(email);
	await page.getByRole("button", { name: "Send request" }).click();
	await expect(page.getByText("We have your request")).toBeVisible();

	await signIn(page);
	await page.goto("/requests");
	await page.getByRole("link", { name: "Deletion for q***@example.net" }).click();
	await page.getByLabel("How did you check?").fill("Rang them back");
	await page.getByRole("button", { name: "Identity confirmed, start" }).click();
	await page.getByLabel("Delete from Accounts").check();
	await page.getByLabel("Why delete from Accounts").fill("No invoices in this name");
	await page.getByRole("button", { name: /^Approve deletion/ }).click();

	// Five systems need an ID that nobody has, and three are not connected.
	const steps = page.getByRole("button", { name: "I did this by hand" });
	await expect(steps).toHaveCount(8, { timeout: 30_000 });
	const dialog = page.getByRole("dialog");
	for (let left = 8; left > 0; left--) {
		await steps.first().click();
		if (left === 8) {
			await dialog.getByLabel(/where is the proof/).fill("1");
			await dialog.getByRole("button", { name: "Confirm" }).click();
			await expect(dialog.getByText(/select one/)).toBeVisible();
			await expect(dialog.locator("[aria-invalid]")).toHaveCount(1);
			const { violations } = await new AxeBuilder({ page }).analyze();
			expect(violations).toEqual([]);
			await page.screenshot({ path: "test-results/shots/desktop-by-hand.png" });
		}
		await dialog.getByLabel("There was nothing").check();
		await dialog.getByLabel("Where did you look?").fill("Searched by email");
		await dialog.getByRole("button", { name: "Confirm" }).click();
		await expect(dialog).toHaveCount(0);
		if (left > 1) await expect(steps).toHaveCount(left - 1);
	}
	await expect(page.getByText("Nothing was found about this person").first()).toBeVisible();
	await expect(page.getByText(/Not checked again, because/)).toBeVisible();

	await page.getByRole("link", { name: "Evidence report" }).click();
	await expect(page.getByRole("row", { name: /^Payments/ })).toContainText(
		"Nothing was there. Searched by email"
	);
	await expect(page.getByText("Kept:")).toHaveCount(0);
	await expect(async () => {
		const found = await page.request.get(`${MAIL}/api/v1/search?query=to:${email}`);
		const { messages } = await found.json();
		const last = messages.find((m: { Subject: string }) => /finished/.test(m.Subject));
		const mail = await (await page.request.get(`${MAIL}/api/v1/message/${last.ID}`)).json();
		expect(mail.Text).toContain("found no data about you");
	}).toPass({ timeout: 15_000 });
});

test("cancelling an approved deletion and closing the request deletes nothing", async ({
	page,
	request,
}, info) => {
	const email = info.project.name === "phone" ? "rohan@example.com" : "zoya@example.com";
	await signIn(page);
	const opened = await page.request.post("/api/v1/requests", {
		data: { kind: "erasure", subject: { email }, verified_note: "Called back" },
	});
	await page.goto(`/requests/${(await opened.json()).id}`);
	await expect(page.getByLabel("Delete from Email tool")).toBeChecked();
	await page.getByRole("button", { name: /Approve deletion/ }).click();
	await expect(page.getByRole("heading", { name: "Approved, and not started yet" })).toBeVisible();
	await page.getByRole("button", { name: "Cancel the deletion" }).click();
	await expect(page.getByRole("heading", { name: "Decide what is deleted" })).toBeVisible();
	await expect(page.getByText(/cancelled the deletion before it started/)).toBeVisible();
	await page.getByRole("button", { name: "Close without deleting" }).click();
	await page.getByLabel("Why?").fill("They changed their mind");
	await page.getByRole("button", { name: "Close request" }).click();
	await expect(page.getByText("They changed their mind").first()).toBeVisible();
	const state = await (await request.get(`${COMPANY}/state`)).json();
	for (const place of ["mail", "support"])
		expect(state[place].map((c: { email: string }) => c.email)).toContain(email);
});

test("someone confirms their request by email and hears how it ended", async ({
	page,
	browser,
}, info) => {
	const email = someone("sana", info);
	await page.goto("/request?lang=hi");
	await page.getByLabel("मेरा डेटा सुधारें").check();
	await page.locator("input[type=email]").fill(email);
	await page.locator("textarea").fill("नाम गलत है");
	await page.locator("form button[type=submit]").click();
	await expect(page.getByText("हमने आपको एक ईमेल भेजा है")).toBeVisible();

	// The email opens in a browser that has never been here.
	const context = await browser.newContext();
	const inbox = await context.newPage();
	await inbox.goto(await linkFor(page, email, /हमें आपका अनुरोध मिल गया है/));
	const title = inbox.getByRole("heading", { level: 1 });
	await expect(title).toHaveText("क्या यह अनुरोध आपने भेजा है?");
	await inbox.screenshot({ path: `test-results/shots/${info.project.name}-own-request.png` });
	const { violations } = await new AxeBuilder({ page: inbox }).analyze();
	expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(" | ")}`)).toEqual([]);
	await inbox.getByRole("button", { name: "हाँ, मैंने भेजा है" }).click();
	await expect(title).toHaveText("हम आपके अनुरोध पर काम कर रहे हैं");

	await signIn(page, "approver");
	await page.goto("/requests");
	await page
		.getByRole("link", { name: /Correction for s\*\*\*@example.net/ })
		.first()
		.click();
	await expect(page.getByText("Told them by email that their request arrived")).toBeVisible();
	await page.getByLabel("What did you do?").fill("Fixed the name in two systems");
	await page.getByLabel("Email to s***@example.net").fill("आपका नाम ठीक कर दिया गया है।");
	await page.getByRole("button", { name: "Mark as answered" }).click();
	await expect(page.getByText("Told them by email that their request is finished")).toBeVisible();
	await inbox.reload();
	await expect(title).toHaveText("आपका अनुरोध पूरा हो गया है");
	const { messages } = await (
		await page.request.get(`${MAIL}/api/v1/search?query=to:${email}`)
	).json();
	expect(messages).toHaveLength(2);
	const last = await (await page.request.get(`${MAIL}/api/v1/message/${messages[0].ID}`)).json();
	expect(last.Text).toContain("आपका नाम ठीक कर दिया गया है।");
	await context.close();
});

test("someone asks to see their data and opens the file with a code", async ({
	page,
	browser,
}, info) => {
	const phone = info.project.name === "phone";
	const email = phone ? "rohan@example.com" : "zoya@example.com";
	const check = async (p: typeof page) => {
		const { violations } = await new AxeBuilder({ page: p }).analyze();
		expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(" | ")}`)).toEqual(
			[]
		);
		const wide = await p.evaluate(
			() => document.documentElement.scrollWidth - document.documentElement.clientWidth
		);
		expect(wide).toBeLessThanOrEqual(0);
	};
	await page.goto("/request");
	await page.getByLabel("Show me my data").check();
	await page.getByLabel("Email address").fill(email);
	await page.getByRole("button", { name: "Send request" }).click();
	await expect(page.getByText("We have your request")).toBeVisible();
	const context = await browser.newContext();
	const inbox = await context.newPage();
	await inbox.goto(await linkFor(page, email, /We have your request/));
	await inbox.getByRole("button", { name: "Yes, that was me" }).click();
	await expect(inbox.getByRole("heading", { level: 1 })).toHaveText(
		"We are working on your request"
	);

	await signIn(page, "approver");
	await page.goto("/requests");
	await page
		.getByRole("link", { name: new RegExp(`Access for ${email[0]}`) })
		.first()
		.click();
	const look = page.getByRole("button", { name: "Look at the copy" });
	await expect(look).toBeVisible({ timeout: 30_000 });
	// Some systems can only be read by a person, and the file waits for them.
	await expect(look).toBeDisabled();
	const dialog = page.getByRole("dialog");
	const byHand = page.getByRole("button", { name: "Add what it holds" });
	for (let left = await byHand.count(); left > 0; left--) {
		await byHand.first().click();
		await dialog.getByLabel("What it holds about them").fill("Invoice 7, 2 June");
		await dialog.getByLabel("Where did you look?").fill("Searched by email");
		await dialog.getByRole("button", { name: "Confirm" }).click();
		await expect(byHand).toHaveCount(left - 1);
	}
	await look.click();
	await expect(page.getByRole("definition").filter({ hasText: "unsubscribe_token" })).toBeVisible();
	await page.getByLabel("total_rupees").uncheck();
	await check(page);
	await page.screenshot({
		path: `test-results/shots/${info.project.name}-copy.png`,
		fullPage: true,
	});
	await page
		.getByLabel("How did you check a second time that it is them?")
		.fill("Called the number on their account");
	await page.getByRole("button", { name: /^Send it to/ }).click();
	await expect(dialog.getByText("The link alone does not open the file")).toBeVisible();
	const code = (await dialog.locator("code").first().innerText()).trim();
	await page.screenshot({ path: `test-results/shots/${info.project.name}-code.png` });
	await dialog.getByRole("button", { name: "Close" }).click();
	await expect(page.getByText("Not opened yet")).toBeVisible();

	await inbox.goto(await linkFor(page, email, /Your data is ready/));
	await expect(inbox.getByRole("heading", { level: 1 })).toHaveText("Your data is ready");
	await inbox.getByLabel("Code").fill("WRNG-CXDE");
	await inbox.getByRole("button", { name: "Download to read" }).click();
	await expect(inbox.getByText("That code is not right")).toBeVisible();
	await inbox.getByLabel("Code").fill(code.toLowerCase());
	await check(inbox);
	await inbox.screenshot({ path: `test-results/shots/${info.project.name}-own-file.png` });
	const saved = inbox.waitForEvent("download");
	await inbox.getByRole("button", { name: "Download to read" }).click();
	const file = await saved;
	expect(file.suggestedFilename()).toMatch(/^vto-\d+-data\.html$/);
	await file.saveAs(`test-results/shots/${info.project.name}-data.html`);
	await expect(page.getByText(/Opened on/)).toBeVisible();
	await page.getByRole("link", { name: "Evidence report" }).click();
	await expect(page.getByText(/records? copied/).first()).toBeVisible();
	await expect(page.getByText(email)).toHaveCount(0);
	await context.close();
});
