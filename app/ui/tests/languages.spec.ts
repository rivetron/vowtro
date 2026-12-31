import { COMPANY, expect, someone, test } from "./helpers.ts";

test("a person can change the language of the request form and keep what they typed", async ({
	page,
}, info) => {
	await page.goto("/request");
	await page.getByLabel("Your email address").fill("lina@example.com");
	await page.getByLabel("Language").selectOption("ar");
	await expect(page.locator("html")).toHaveAttribute("dir", "rtl");
	await expect(page.getByLabel("عنوان بريدك الإلكتروني")).toHaveValue("lina@example.com");
	await page.getByRole("link", { name: "اقرأ إشعار الخصوصية" }).waitFor();
	// The choice stays while the person looks around.
	await page.goto("/agree");
	await expect(page.getByRole("heading", { level: 1 })).toHaveText("اختيارك");
	await page.goto("/request");
	await page.getByLabel("عنوان بريدك الإلكتروني").fill(someone("lina", info));
	await page.getByRole("button", { name: "إرسال الطلب" }).click();
	await expect(page.getByRole("status")).toContainText("لقد أرسلنا إليك رسالة");
});

test("a link opens the notice in its language", async ({ page }) => {
	await page.goto("/notice?lang=hi");
	await expect(page.getByRole("heading", { name: "हम कौन हैं" })).toBeVisible();
	await page.getByLabel("भाषा / Language").selectOption("en");
	await expect(page.getByRole("heading", { name: "Who we are" })).toBeVisible();
	await page.reload();
	await expect(page.getByRole("heading", { name: "Who we are" })).toBeVisible();
});

test("the cookie banner changes its language, and remembers it", async ({ page }, info) => {
	await page.goto(COMPANY);
	const english = page.getByRole("dialog", { name: "Cookies on this site" });
	await english.getByRole("button", { name: "Choose" }).click();
	await english.getByLabel("Analytics").check();
	await english.getByLabel("Language").selectOption("ar");
	const arabic = page.getByRole("dialog", { name: "ملفات تعريف الارتباط على هذا الموقع" });
	await expect(arabic.getByLabel("التحليلات")).toBeChecked();
	await expect(arabic.getByRole("link", { name: "اقرأ إشعار الخصوصية" })).toHaveAttribute(
		"href",
		/\/notice\?lang=ar$/
	);
	await page.screenshot({ path: `test-results/shots/${info.project.name}-banner-ar.png` });
	await arabic.getByRole("button", { name: "حفظ اختياري" }).click();
	await page.reload();
	await expect(page.getByRole("button", { name: "إعدادات ملفات تعريف الارتباط" })).toBeVisible();
});
