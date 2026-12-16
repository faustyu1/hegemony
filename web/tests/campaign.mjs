import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { existsSync } from "node:fs";
import { chromium } from "playwright-core";

const host = process.argv[2];
assert.match(host, /^http:\/\/127\.0\.0\.1:\d+$/);
const chrome =
  process.env.CHROME_PATH ||
  [
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
    "/usr/bin/chromium",
    "/usr/bin/google-chrome",
  ].find(existsSync);
const browser = await chromium.launch({ executablePath: chrome });
const issues = [];
async function open(width) {
  const p = await browser.newPage({ viewport: { width, height: 844 } });
  p.setDefaultTimeout(4500);
  p.on("pageerror", (e) => issues.push(e.message));
  p.on("response", (r) => {
    if (r.status() >= 400) issues.push([r.status(), r.url()]);
  });
  await p.goto(host);
  await p.locator("canvas").waitFor();
  return p;
}
const btn = (page, name) => page.getByRole("button", { name, exact: typeof name === "string" });
const click = async (page, name) => {
  await btn(page, name).first().click();
  await page.waitForTimeout(140);
};
const snap = async (p, name) => {
  if (process.env.UI_SNAPSHOTS) {
    await p.waitForTimeout(260);
    await p.screenshot({ path: `${process.env.UI_SNAPSHOTS}/${name}.png` });
  }
};
try {
  const a = await open(1300);
  const b = await open(375);
  await a.locator('input[maxlength="64"]').first().fill("Лазурь");
  await click(a, "Основать город");
  await click(a, "Фокусы");
  await snap(a, "campaign-focus");
  await click(a, /^Колонизация/);
  await click(a, "Подтвердить");
  await a.getByText("День 2", { exact: true }).waitFor();
  await click(a, "Мир");
  await click(a, /^Совет/);
  await a.getByRole("switch").click();
  await a.locator("button[role=switch][aria-checked=true]").waitFor();
  await b.bringToFront();
  await click(b, "Вступить");
  await click(b, "Подать заявку");
  await b.getByText("Заявка отправлена.").waitFor();
  await a.bringToFront();
  await click(a, "Принять");
  await b.bringToFront();
  await btn(b, "Казна").waitFor();
  await click(b, "Мир");
  await snap(b, "campaign-menu");
  await click(b, /^Чат/);
  await b.locator('input[maxlength="500"]').fill("Город основан!");
  await click(b, "Отправить");
  await b.getByText("Город основан!", { exact: false }).first().waitFor();
  for (const title of [
    "Гарнизон",
    "Провинции",
    "Дипломатия",
    "Договоры",
    "Рейтинг",
    "События",
    "Совет",
  ]) {
    await click(b, "Назад в мир");
    await click(b, new RegExp(`^${title}`));
    await b
      .locator(".section-title h1")
      .getByText(title)
      .or(b.getByRole("heading", { name: title, exact: true }))
      .first()
      .waitFor();
    assert.equal(await b.evaluate(() => document.body.scrollWidth - innerWidth), 0);
    assert.ok(
      await b.evaluate(() => {
        const el = document.querySelector(".panel");
        return el.scrollWidth <= el.clientWidth + 4;
      }),
      title,
    );
    await snap(b, `campaign-${title}`);
  }
  const addr = process.argv[3];
  assert.match(addr, /^http:\/\/127\.0\.0\.1:\d+$/);
  const admin = await browser.newPage({ viewport: { width: 1280, height: 875 } });
  admin.setDefaultTimeout(5000);
  admin.on("pageerror", (e) => issues.push(e.message));
  await admin.goto(addr);
  await admin.locator("html[data-test-season] .summary").waitFor();
  const trader = await open(950);
  const post = async (page, path, data) => {
    const response = await page.request.post(`${host}/api/v1/${path}`, {
      headers: { "Idempotency-Key": randomUUID() },
      data,
    });
    assert.equal(response.status(), 200, await response.text());
  };
  await post(trader, "countries", { name: "Янтарь", flag: "stripe", color: "#ba812a", provinceId: 560 });
  await admin.bringToFront();
  const confirm = async (label) => {
    await click(admin, label);
    const dialog = admin.getByRole("dialog");
    await dialog.locator("button[type=submit]").click();
    await dialog.waitFor({ state: "detached" });
  };
  await confirm("Пауза");
  await btn(admin, "Продолжить").waitFor();
  assert.ok(await btn(admin, "Провести день").isDisabled());
  await confirm("Продолжить");
  await confirm("Провести день");
  await confirm("Провести день");
  await admin.getByRole("heading", { name: /День 2/ }).waitFor();
  await confirm("Провести день");
  await confirm("Провести день");
  for (const [buyer, seller, quantity] of [
    [a, trader, 4],
    [trader, a, 2],
    [a, trader, 3],
  ]) {
    await post(buyer, "market/orders", { resource: "food", side: "buy", quantity });
    await post(seller, "market/orders", { resource: "food", side: "sell", quantity });
  }
  await click(admin, "Обновить");
  await admin.getByText("Частые сделки").waitFor();
  await admin.getByText("Встречные платежи").waitFor();
  assert.equal(await admin.locator(".flow").count(), 2);
  assert.equal(await admin.locator(".summary .warn").count(), 0);
  await admin.evaluate(() => window.scrollTo(0, 0));
  await snap(admin, "campaign-admin");
  await click(admin, "Завершить сезон");
  const modal = admin.getByRole("dialog");
  await modal.getByLabel("Причина").fill("Тестовый сезон");
  assert.ok(await modal.locator("button[type=submit]").isDisabled());
  await modal.getByLabel("Введите ЗАВЕРШИТЬ").fill("ЗАВЕРШИТЬ");
  await modal.locator("button[type=submit]").click();
  await modal.waitFor({ state: "detached" });
  await a.bringToFront();
  await click(a, /Сезон завершён/);
  await a.getByText("Итоговые места зафиксированы.", { exact: true }).waitFor();
  await snap(a, "campaign-final");
  const ruins = process.argv[4],
    login = process.argv[5];
  for (const url of [ruins, login]) assert.match(url, /^http:\/\/127\.0\.0\.1:\d+$/);
  const visitor = await browser.newPage({ viewport: { width: 1280, height: 800 } });
  visitor.setDefaultTimeout(5000);
  visitor.on("pageerror", (e) => issues.push(e.message));
  const invite = "a".repeat(32);
  await visitor.goto(`${login}/?join=${invite}`);
  assert.equal(
    await visitor.getByRole("link", { name: "Войти через Telegram" }).getAttribute("href"),
    `/api/v1/auth/telegram?join=${invite}`,
  );
  await visitor.goto(login);
  await visitor.getByRole("link").waitFor();
  await snap(visitor, "website");
  await visitor.setViewportSize({ width: 375, height: 812 });
  await snap(visitor, "website-mobile");
  assert.equal(await visitor.evaluate(() => document.body.scrollWidth - innerWidth), 0);
  const map = await (await visitor.request.get(`${ruins}/api/v1/map`)).json();
  const ruin = map.provinces.find((p) => p.ruin);
  assert.equal(ruin.ruin.name, "Север");
  await visitor.addInitScript(
    (p) =>
      localStorage.setItem(
        "hegemony:camera:v1:560:observer",
        JSON.stringify({ ...p.center, scale: 1.55, overview: false, symbols: true, selected: p.id }),
      ),
    ruin,
  );
  await visitor.goto(ruins);
  await visitor.getByText("Руины · Север", { exact: true }).first().waitFor();
  await snap(visitor, "ruins-mobile");
  await visitor.setViewportSize({ width: 1280, height: 800 });
  await snap(visitor, "ruins");
  const input = visitor.locator('input[maxlength="64"]').first();
  await input.fill("Новая земля");
  await click(visitor, "Восстановить за 200 золота");
  await btn(visitor, "Казна").waitFor();
  const rebuilt = await (await visitor.request.get(`${ruins}/api/v1/state`)).json();
  assert.equal(rebuilt.country.gold, 40000);
  assert.equal(rebuilt.provinces[ruin.id - 1].ruin, undefined);
  assert.deepEqual(issues, []);
} finally {
  await browser.close();
}
