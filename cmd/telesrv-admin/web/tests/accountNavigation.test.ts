import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { describe, it } from "node:test";

const layoutSource = readFileSync(new URL("../src/components/Layout.tsx", import.meta.url), "utf8");
const accountsPageSource = readFileSync(new URL("../src/pages/AccountsPage.tsx", import.meta.url), "utf8");
const routesSource = readFileSync(new URL("../src/pages/Routes.tsx", import.meta.url), "utf8");

describe("internal account navigation", () => {
  it("removes the duplicate sidebar entry", () => {
    assert.ok(!layoutSource.includes('href="/accounts/create"'));
    assert.ok(!layoutSource.includes("创建内部账号"));
  });

  it("keeps the account-list creation button", () => {
    assert.ok(accountsPageSource.includes('navigate("/accounts/create")'));
    assert.ok(accountsPageSource.includes("创建内部账号"));
  });

  it("keeps direct routing to the creation page", () => {
    assert.ok(routesSource.includes('route.path === "/accounts/create"'));
    assert.ok(routesSource.includes("<AccountCreatePage"));
  });
});
