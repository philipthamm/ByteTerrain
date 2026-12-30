const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const fs = require("node:fs"),
  os = require("node:os"),
  path = require("node:path");
const { spawn } = require("node:child_process");
async function run() {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "bt-"));
  const dir = path.join(tmp, "drive");
  fs.mkdirSync(dir + "/photos", { recursive: true });
  fs.writeFileSync(dir + "/photos/image.jpg", Buffer.alloc(12288));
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
    browser = await chromium.launch();
    for (const mobile of [false, true]) {
      const p = await browser.newPage({
        viewport: mobile
          ? { width: 390, height: 844 }
          : { width: 1400, height: 940 },
        hasTouch: mobile,
      });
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
      const folder = p.locator('.name[title="photos"]');
      await folder.waitFor();
      await folder[click]();
      await p.waitForSelector("#selection");
      assert.equal(await p.locator(".selected .share").textContent(), "75.00%");
      await p.getByRole("button", { name: "Expand photos" })[click]();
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
      await p.locator("#map")[click]();
      await p.locator("#crumbs").getByText("photos", { exact: true }).waitFor();
      await p.locator("#map")[click]();
      await p.locator("h2").getByText("image.jpg").waitFor();
      await p.locator("dialog button").first().click();
      await p.locator("#back").click();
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
      assert.deepEqual(errors, []);
      await p.close();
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
