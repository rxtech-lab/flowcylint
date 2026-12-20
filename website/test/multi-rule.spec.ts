import { expect, test, type Page } from "@playwright/test";

async function installNaming(page: Page) {
  await page.goto("/playground");
  await page.getByRole("button", { name: "Install rule", exact: true }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Install naming" }).click();
}

async function editOptions(page: Page, rule: string, json: string) {
  await page.getByRole("button", { name: rule, exact: true }).click();
  await page.getByLabel("Rule options").focus();
  await page.keyboard.press("ControlOrMeta+A");
  await page.keyboard.insertText(json);
}

test("installed rules share files, survive reload and can be toggled independently", async ({ page }) => {
  await installNaming(page);
  const enabled = page.getByRole("checkbox", { name: "Enable naming" });
  const run = page.getByRole("button", { name: "Run lint" });
  const results = page.locator(".diagnostics");
  await expect(enabled).toBeChecked();
  await run.click();
  await expect(results).toContainText("4 lines exceeds", { timeout: 15000 });
  await expect(results).toContainText("user-name.ts", { timeout: 15000 });
  await expect(results).toContainText("max-file-lines");
  await expect(results).toContainText("naming");

  await page.reload();
  await expect(enabled).toBeChecked();
  await enabled.uncheck();
  await run.click();
  await expect(results).toContainText("4 lines exceeds");
  await expect(results).not.toContainText("user-name.ts");
  await enabled.check();
  await page.getByLabel("File contents").focus();
  await page.keyboard.press("ControlOrMeta+A");
  await page.keyboard.insertText("// short");
  await run.click();
  await expect(results).toContainText("user-name.ts");
  await expect(results).not.toContainText("4 lines exceeds");
});

test.describe("mobile playground", () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });

  test("reuses the installed module and saved settings after reload", async ({ page }) => {
    await installNaming(page);
    const lines = page.getByRole("checkbox", { name: "Enable max-file-lines" });
    const run = page.getByRole("button", { name: "Run lint" });
    const results = page.locator(".diagnostics");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    // Only the installation can download this module, even across a page reload.
    await page.route("**/registry/naming.wasm", route => route.abort());
    await lines.uncheck();
    await editOptions(page, "naming", '{"presets":{"typescript":{"files":"snake_case"}}}');
    await run.tap();
    await expect(results).toContainText("user_name.ts", { timeout: 15000 });

    await page.reload();
    await expect(lines).not.toBeChecked();
    await run.tap();
    await expect(results).toContainText("user_name.ts", { timeout: 15000 });
    await expect(results).not.toContainText("4 lines exceeds");
    await page.getByRole("checkbox", { name: "Enable naming" }).uncheck();
    await expect(run).toBeDisabled();
    await expect(results).toHaveCount(0);
  });
});

test("a JSON error in one rule does not block another rule or lose its edits", async ({ page }) => {
  await installNaming(page);
  const run = page.getByRole("button", { name: "Run lint" });
  const results = page.locator(".diagnostics");
  await editOptions(page, "naming", '{"presets":{"typescript":{"files":"snake_case"}}}');
  await editOptions(page, "max-file-lines", '{"maxLines":');
  await run.click();
  await expect(results.locator(".diag-pill")).toHaveText("2", { timeout: 15000 });
  await results.locator(".diag-pill").hover();
  await expect(results.getByRole("alert")).toBeVisible();
  await expect(results).toContainText("max-file-lines");
  await expect(results).toContainText("user_name.ts", { timeout: 15000 });

  await editOptions(page, "max-file-lines", '{"maxLines":3}');
  await run.click();
  await expect(results).toContainText("4 lines exceeds");
  await expect(results).toContainText("user_name.ts");
  await expect(results.getByRole("alert")).toHaveCount(0);
});

test("a checksum mismatch leaves the rejected rule uninstalled and the workspace usable", async ({ page }) => {
  await page.route("**/registry/naming.wasm", route => route.fulfill({ body: "corrupt module" }));
  await installNaming(page);
  const dialog = page.getByRole("dialog");
  await expect(dialog).toContainText(/checksum/i);
  await dialog.getByRole("button", { name: "Close" }).click();
  const rejected = page.getByRole("checkbox", { name: "Enable naming" });
  await expect(rejected).toHaveCount(0);
  await page.getByRole("button", { name: "Run lint" }).click();
  await expect(page.locator(".diagnostics")).toContainText("4 lines exceeds", { timeout: 15000 });
  await page.reload();
  await expect(page.getByRole("button", { name: "Run lint" })).toBeVisible();
  await expect(rejected).toHaveCount(0);
});
