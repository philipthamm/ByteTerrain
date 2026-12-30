const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const fs = require("node:fs"),
  os = require("node:os"),
  path = require("node:path");
const { spawn } = require("node:child_process");
async function run() {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "bt-"));
  const dir = path.join(tmp, "drive");
  fs.mkdirSync(dir + "/photos/Sommer 2026", { recursive: true });
  fs.writeFileSync(dir + "/photos/Sommer 2026/image.jpg", Buffer.alloc(12288));
  fs.writeFileSync(dir + "/notes.txt", "usage");
  fs.mkdirSync(dir + "/empty");
  for (let i = 0; i < 101; i++)
    fs.writeFileSync(dir + "/empty/" + i + ".txt", "");
  const proc = spawn(
    "./byteterrain",
    [
      "serve",
      dir,
      "--host",
      "127.0.0.1",
      "--port",
      "18829",
      "--output",
      tmp + "/out",
    ],
    { stdio: "inherit" },
  );
  let browser;
  try {
    for (const mobile of [false, true]) {
      // Chrome does not allow PWA installation in incognito contexts.
      browser = await chromium.launchPersistentContext(
        path.join(tmp, mobile ? "mobile" : "desktop"),
        {
          channel: process.env.BROWSER_CHANNEL,
          viewport: mobile
            ? { width: 390, height: 844 }
            : { width: 1400, height: 940 },
          hasTouch: mobile,
        },
      );
      const p = await browser.newPage();
      const errors = [];
      p.on("pageerror", (e) => errors.push(e.message));
      await p.goto("http://127.0.0.1:18829");
      await p.waitForSelector("#legend button");
      assert.equal(
        await p.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
        true,
      );
      const click = mobile ? "tap" : "click";
      const map = p.locator("#map");
      assert.equal(await p.locator('.name[title="image.jpg"]').count(), 0);
      const tile = await p.evaluate(() =>
        boxes.find((b) => b.Name === "image.jpg"),
      );
      await map[click]({
        position: { x: tile.X + tile.W / 2, y: tile.Y + tile.H / 2 },
      });
      await p.locator("h2").getByText("image.jpg").waitFor();
      await p.locator("dialog button").first()[click]();
      await p
        .locator('.selected .name[title="image.jpg"][aria-current="true"]')
        .waitFor();
      await p.getByRole("button", { name: "Collapse photos" }).waitFor();
      const imagePath = dir + "/photos/Sommer 2026/image.jpg";
      assert.equal(await p.locator("#current-path").textContent(), imagePath);
      await p.context().grantPermissions(["clipboard-read", "clipboard-write"]);
      if (mobile)
        await p.evaluate(async () => {
          await navigator.clipboard.writeText("");
          navigator.clipboard.writeText = undefined;
        });
      await p.getByRole("button", { name: "Copy path" })[click]();
      await p.getByRole("button", { name: "Copied" }).waitFor();
      assert.equal(
        await p.evaluate(() => navigator.clipboard.readText()),
        imagePath,
      );

      const folder = p.locator('.name[title="photos"]');
      await folder.waitFor();
      await folder[click]();
      await p.waitForSelector("#selection");
      assert.equal(await p.locator(".selected .share").textContent(), "75.00%");
      await p.locator('.name[title="image.jpg"]')[click]();
      assert.equal(await p.locator(".selected .share").textContent(), "75.00%");
      await p.waitForFunction(
        () =>
          document.querySelector("#selection")?.dataset.id ===
          document.querySelector(".entry.selected")?.dataset.id,
      );
      await p.getByRole("button", { name: "Collapse photos" })[click]();
      await p.getByRole("button", { name: "Expand empty" })[click]();
      await p.getByText("Show more")[click]();
      await p.locator('.name[title="100.txt"]')[click]();
      await p.getByText("0 B · No allocated space").waitFor();
      await p.locator("#tree .entry").first().locator(".name")[click]();
      await p.waitForSelector('#selection[data-id="0"]');
      const photos = await p.evaluate(() => boxes.find((b) => b.Folder));
      await map[click]({ position: { x: photos.X + 12, y: photos.Y + 12 } });
      await p.locator("#crumbs").getByText("photos", { exact: true }).waitFor();
      await p.locator('.selected .name[title="photos"]').waitFor();
      await p.getByRole("button", { name: "Collapse photos" }).waitFor();
      assert.equal(await p.locator("#current-path").textContent(), dir + "/photos");
      await p.locator("#back").click();
      await p.locator('.selected .name[title="' + dir + '"]').waitFor();
      assert.equal(await p.locator("#current-path").textContent(), dir);
      await p.locator("#plus").click();
      await p.locator("#minus").click();
      await p.locator("#settings").click();
      await p.locator("input").fill("3h");
      await p.getByText("Save", { exact: true }).click();
      await p.waitForFunction(() =>
        document.querySelector("#next").textContent.includes("180"),
      );
      const dl = p.waitForEvent("download");
      await p.locator("#download").click();
      assert.match((await dl).suggestedFilename(), /\.svg$/);
      await p.locator("#scan").click();
      await p.waitForFunction(
        (n) => current.Reports.length >= n,
        mobile ? 3 : 2,
      );
      await p.waitForFunction(() => navigator.serviceWorker.controller);
      const session = await p.context().newCDPSession(p);
      const manifest = await session.send("Page.getAppManifest");
      assert.equal(JSON.parse(manifest.data).display, "standalone");
      assert.deepEqual(manifest.errors, []);
      const installability = await session.send("Page.getInstallabilityErrors");
      assert.deepEqual(installability.installabilityErrors, []);
      const paths = await p.evaluate(async () => {
        const cache = await caches.open("byteterrain-ui-v1");
        return (await cache.keys()).map((req) => new URL(req.url).pathname);
      });
      assert(paths.includes("/") && paths.includes("/app.js"));
      assert(
        !paths.some((path) => path.startsWith("/api/") || path === "/events"),
      );
      await p.context().setOffline(true);
      await p.reload({ waitUntil: "domcontentloaded" });
      await p.waitForSelector("#offline");
      assert(await p.locator("#scan").isDisabled());
      assert.equal(await p.locator(".entry").count(), 0);
      await p.context().setOffline(false);
      await p.waitForSelector("#tree .entry", { timeout: 10000 });
      assert.deepEqual(errors, []);
      await browser.close();
      browser = null;
    }
  } finally {
    if (browser) await browser.close();
    proc.kill();
    fs.rmSync(tmp, { recursive: true, force: true });
  }
}
run().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
