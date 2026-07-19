import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { describe, it } from "node:test";

const createSource = readFileSync(new URL("../src/pages/AccountCreatePage.tsx", import.meta.url), "utf8");
const detailSource = readFileSync(new URL("../src/pages/AccountDetailPage.tsx", import.meta.url), "utf8");
const resetSource = readFileSync(new URL("../src/components/ResetPasswordAction.tsx", import.meta.url), "utf8");
const mockSource = readFileSync(new URL("./mock-admin-server.mjs", import.meta.url), "utf8");

describe("password UI safety boundaries", () => {
  it("uses masked create and reset fields", () => {
    assert.equal((createSource.match(/type="password"/g) ?? []).length, 2);
    assert.equal((resetSource.match(/type="password"/g) ?? []).length, 2);
    assert.match(createSource, /autoComplete="new-password"/);
    assert.match(resetSource, /autoComplete="new-password"/);
  });

  it("exposes reset from account detail and never renders a raw request JSON block", () => {
    assert.match(detailSource, /ResetPasswordAction/);
    assert.doesNotMatch(resetSource, /JsonBlock|JSON\.stringify/);
    assert.match(resetSource, /sessions_revoked/);
    assert.match(createSource, /pendingPassword\.current/);
    assert.match(resetSource, /pendingPassword\.current/);
    assert.match(createSource, /password: "", confirmPassword: ""/);
    assert.match(resetSource, /password: "", confirmPassword: ""/);
  });

  it("redacts password and confirmation token from mock acceptance records", () => {
    assert.match(mockSource, /delete safe\.password/);
    assert.match(mockSource, /delete safe\.confirmation_token/);
    assert.match(mockSource, /password_supplied/);
  });
});
