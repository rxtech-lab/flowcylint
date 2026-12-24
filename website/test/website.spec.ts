import { test, expect, type Locator, type Page } from "@playwright/test";
import { createHash } from "node:crypto";
import { readFile } from "node:fs/promises";

const screenshots = process.env.SCREENSHOT_DIR;

async function replaceEditorText(page: Page, label: string, text: string) {
  await page.getByLabel(label).focus();
  await page.keyboard.press("ControlOrMeta+A");
  await page.keyboard.insertText(text);
}

async function checkDownload(page: Page, button: Locator, rule: { id: string; sha256: string }) {
  const download = page.waitForEvent("download");
  await button.click();
  const asset = await download;
  expect(asset.suggestedFilename()).toBe(rule.id + ".wasm");
  const sha = createHash("sha256").update(await readFile(await asset.path())).digest("hex");
  expect(sha).toBe(rule.sha256);
}

async function checkHighlighting(page: Page) {
  const editors = page.locator(".monaco-editor");
  await expect(editors).toHaveCount(2, { timeout: 15000 });
  for (const editor of await editors.all()) {
    // Exclude punctuation so bracket coloring alone cannot pass a plain-text editor.
    const tokens = editor.locator(".view-line span[class^=mtk]").filter({ hasText: /\w/ });
    await expect.poll(() => tokens.evaluateAll(nodes => new Set(nodes.map(node => getComputedStyle(node).color)).size))
      .toBeGreaterThan(1);
  }
}

async function checkLayout(page: Page, name: string) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow, name + " should fit the viewport").toBeLessThanOrEqual(0);
  if (screenshots) await page.screenshot({ path: screenshots + "/" + name + ".png", animations: "disabled" });
}

test("MotionSwift demo plays, pauses and respects reduced motion", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/");
  const demo = page.locator(".demo canvas");
  const play = page.getByRole("button", { name: "Play animation" });
  const pause = page.getByRole("button", { name: "Pause animation" });
  await expect(play).toBeVisible();
  await expect(demo).toHaveAttribute("data-frame", "0");
  await expect(demo).toHaveJSProperty("width", 1080);

  await page.emulateMedia({ reducedMotion: "no-preference" });
  await expect(demo).toHaveAttribute("data-frame", /^[1-9]\d*$/);
  await pause.click();
  await expect(play).toBeVisible();
  // A render already in flight can finish after pause.
  await expect.poll(async () => {
    const before = await demo.getAttribute("data-frame");
    await page.waitForTimeout(250);
    return before === await demo.getAttribute("data-frame");
  }).toBe(true);
  const frame = await demo.getAttribute("data-frame");
  await play.click();
  await expect(demo).not.toHaveAttribute("data-frame", frame!);

  await page.emulateMedia({ reducedMotion: "reduce" });
  await expect(play).toBeVisible();
  await page.getByRole("link", { name: /Try a sample/ }).click();
  await expect(page).toHaveURL(/\/playground\?rule=max-file-lines$/);
});

for (const mobile of [false, true]) {
  const suffix = mobile ? "-mobile" : "";
  test("landing page, registry and standalone playground on " + (mobile ? "mobile" : "desktop"), async ({ page }) => {
    if (mobile) await page.setViewportSize({ width: 390, height: 844 });
    await page.goto("/");
    await expect(page.getByRole("heading", { level: 1 })).toBeInViewport();
    await expect(page.getByRole("article")).toHaveCount(10);
    await expect(page.getByRole("navigation", { name: "Pagination" })).toHaveCount(0);
    await expect(page.locator(".demo canvas")).toBeVisible();
    await checkLayout(page, "landing" + suffix);

    await page.emulateMedia({ reducedMotion: "reduce" });
    if (mobile) await page.getByRole("link", { name: "View all rules" }).click();
    else await page.getByRole("banner").getByRole("link", { name: "Registry", exact: true }).click();
    await expect(page).toHaveURL(url => url.pathname === "/registry");
    await expect(page.getByLabel("Search rules")).toBeInViewport();
    await expect(page.getByRole("article")).toHaveCount(9);
    await checkLayout(page, "registry" + suffix);

    if (mobile) await page.goto("/playground?rule=max-file-lines");
    else await page.getByRole("banner").getByRole("link", { name: "Playground", exact: true }).click();
    await expect(page).toHaveURL(url => url.pathname === "/playground");
    await expect(page.getByRole("heading", { level: 1, name: "Playground" })).toBeVisible();
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await checkHighlighting(page);
    await page.getByRole("button", { name: "Run lint" }).click();
    const diag = page.locator(".code-pane .pane-head .diagnostics");
    await expect(diag.locator(".diag-pill")).toHaveText("1", { timeout: 15000 });
    await expect(diag.locator(".diag-popover")).toBeHidden();
    await expect(page.locator(".code-pane .monaco-editor .editor-error-line")).toBeVisible();
    await checkLayout(page, "playground" + suffix);
    if (!mobile) {
      await diag.locator(".diag-pill").hover();
      await expect(diag.locator(".diag-popover")).toBeVisible();
      await expect(diag.locator(".diag-popover")).toContainText("4 lines exceeds");
      await page.locator(".code-pane .monaco-editor .view-line").nth(3).locator("span").first().hover();
      const monacoHover = page.locator(".monaco-hover:visible");
      await expect(monacoHover).toContainText("4 lines exceeds");
      const headBox = await page.locator(".code-pane .pane-head").boundingBox();
      const hoverBox = await monacoHover.boundingBox();
      expect(hoverBox!.y).toBeGreaterThanOrEqual(headBox!.y + headBox!.height - 1);
      if (screenshots) await page.screenshot({ path: screenshots + "/playground-hover.png", animations: "disabled" });
    }
  });
}

test("the registry requests a page from the server and restores it on reload and back", async ({ page }) => {
  await page.goto("/registry");
  const cards = page.getByRole("article");
  await expect(cards).toHaveCount(9);
  const response = page.waitForResponse(res => {
    const url = new URL(res.url());
    return url.pathname === "/api/rules" && url.searchParams.get("page") === "2";
  });
  await page.getByRole("button", { name: "Next page" }).click();
  await expect(page).toHaveURL(url => url.searchParams.get("page") === "2");
  const data = await (await response).json();
  expect(data.page).toBe(2);
  expect(data.pageSize).toBe(9);
  expect(data.items.length).toBeGreaterThan(0);
  expect(data.items.length).toBeLessThanOrEqual(9);
  const pageTwo = data.items.map((rule: { id: string }) => rule.id);
  await expect(cards.getByRole("heading")).toHaveText(pageTwo);
  await page.reload();
  await expect(cards.getByRole("heading")).toHaveText(pageTwo);
  await page.goBack();
  await expect(page).toHaveURL(url => (url.searchParams.get("page") ?? "1") === "1");
  await expect(cards).toHaveCount(9);
  await page.goForward();
  await expect(cards.getByRole("heading")).toHaveText(pageTwo);
});

test("search resets pagination, survives reload and offers a verified WASM download", async ({ page, request }) => {
  const api = await request.get("/api/rules?id=max-file-lines");
  expect(api.ok()).toBe(true);
  const { items } = await api.json();
  expect(items).toHaveLength(1);
  expect(items[0].schema.properties.maxLines.default).toEqual(400);
  await page.goto("/registry?page=2");
  const search = page.getByLabel("Search rules");
  await expect(page.getByText("lsp-python", { exact: true })).toBeVisible();
  await search.fill("max-file-lines");
  await expect(page).toHaveURL(url => url.searchParams.get("q") === "max-file-lines" &&
    (url.searchParams.get("page") ?? "1") === "1");
  await expect(page.locator("article")).toHaveCount(1);
  await page.reload();
  await expect(search).toHaveValue("max-file-lines");
  await expect(page.locator("article")).toHaveCount(1);
  await checkDownload(page, page.getByLabel("Download max-file-lines"), items[0]);
});

test("run a real plugin, edit virtual files, validate options and re-run", async ({ page }) => {
  await page.goto("/playground");
  const run = page.getByRole("button", { name: "Run lint" });
  const diag = page.locator(".code-pane .diagnostics");
  await run.click();
  await expect(diag.locator(".diag-pill")).toHaveText("1");
  await expect(diag).toContainText(/4 lines exceeds/);
  await replaceEditorText(page, "File contents", "// short");
  await run.click();
  await expect(diag.locator(".diag-pill")).toHaveText("0");
  await expect(diag).toContainText("No findings");
  await page.getByLabel("Add file").click();
  await page.getByLabel("File path").fill("src/lib.ts");
  await page.getByRole("button", { name: "Add file" }).last().click();
  await replaceEditorText(page, "File contents", "a\nb\nc\nd\ne");
  await run.click();
  await expect(diag.locator(".diag-pill")).toHaveText("1");
  await expect(diag).toContainText(/5 lines exceeds/);
  await replaceEditorText(page, "Rule options", '{"maxLines":0}');
  await run.click();
  await expect(diag.locator(".diag-pill")).toHaveText("1");
  await diag.locator(".diag-pill").hover();
  await expect(diag.getByRole("alert")).toContainText("maxLines");
});

test("the other portable rules produce diagnostics from their virtual projects", async ({ page }) => {
  await page.goto("/");
  for (const [id, finding] of [
    ["max-folder-files", "2 immediate files"],
    ["layout", "No file matches required path"],
    ["naming", "user-name.ts"],
    ["go-structure", "Document Welcome"],
  ]) {
    const card = page.getByRole("article").filter({ has: page.getByRole("heading", { name: id, exact: true }) });
    await card.getByRole("link", { name: "Try rule" }).click();
    await expect(page).toHaveURL(url => url.pathname === "/playground" && url.searchParams.get("rule") === id);
    await page.getByRole("button", { name: "Run lint" }).click();
    await expect(page.locator(".diagnostics")).toContainText(finding, { timeout: 15000 });
    await page.goBack();
  }
});

test("the rule schema form and Monaco JSON editor change the same lint configuration", async ({ page }) => {
  await page.goto("/playground?rule=max-file-lines");
  const maximum = page.getByRole("spinbutton", { name: /Maximum physical lines/i });
  const run = page.getByRole("button", { name: "Run lint" });
  const results = page.locator(".diagnostics");
  await expect(maximum).toHaveValue("3");
  await maximum.fill("5");
  await run.click();
  await expect(results).toContainText("No findings", { timeout: 15000 });
  await replaceEditorText(page, "Rule options", '{"maxLines":2}');
  await expect(maximum).toHaveValue("2");
  await run.click();
  await expect(results).toContainText("4 lines exceeds");
});

test("download the selected rule's verified WASM from the playground", async ({ page, request }) => {
  const { items } = await (await request.get("/api/rules?id=layout")).json();
  await page.goto("/playground?rule=layout");
  await checkDownload(page, page.getByRole("button", { name: "Download WASM" }), items[0]);
});

test("unavailable playground links show an error instead of running a different rule", async ({ page }) => {
  for (const params of ["rule=native", "rule=naming&source=missing"]) {
    await page.goto("/playground?" + params);
    await expect(page.getByRole("main").getByRole("alert")).toBeVisible();
    await expect(page.getByRole("button", { name: "Run lint" })).toHaveCount(0);
  }
});

test("rule details expose inputs, options and the CLI path for native tools", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "native", exact: true }).click();
  const details = page.getByRole("dialog", { name: "native" });
  await expect(details).toContainText("native.diagnostics");
  await expect(details).toContainText("flowcylint registry install --rule native");
  await expect(details.getByRole("link", { name: "Try rule" })).toHaveCount(0);
  await details.getByText("Options schema").click();
  await expect(details.locator("pre")).toContainText("properties");
});

test("a saved source follows a rule from details to a reloaded playground", async ({ page, baseURL }) => {
  // Serve a second registry under a distinct path to catch accidental fallback to the official catalog.
  const customAPI = "**/team/**";
  await page.route(customAPI, route => route.continue({ url: route.request().url().replace("/team/", "/") }));
  await page.goto("/registry");
  await page.getByRole("button", { name: "Sources" }).click();
  await page.getByRole("button", { name: "Add source" }).click();
  await page.getByRole("textbox", { name: "Name" }).fill("test");
  await page.getByLabel("Registry URL").fill(baseURL + "/team");
  if (screenshots) await page.screenshot({ path: screenshots + "/add-source.png" });
  await page.getByRole("button", { name: "Save and use" }).click();
  await expect(page.getByLabel("Registry", { exact: true })).toHaveValue("test");
  await page.reload();
  await expect(page.getByLabel("Registry", { exact: true })).toHaveValue("test");
  await expect(page.locator("article")).toHaveCount(9);
  await page.getByRole("button", { name: "naming", exact: true }).click();
  await page.getByRole("dialog", { name: "naming" }).getByRole("link", { name: "Try rule" }).click();
  await expect(page).toHaveURL(url => url.pathname === "/playground" && url.searchParams.get("rule") === "naming"
    && url.searchParams.get("source") === "test");
  const run = page.getByRole("button", { name: "Run lint" });
  await expect(run).toBeVisible();
  const catalog = page.waitForRequest(customAPI);
  await page.reload();
  await catalog;
  await run.click();
  await expect(page.locator(".diagnostics")).toContainText("user-name.ts", { timeout: 15000 });
});
