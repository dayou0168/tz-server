import assert from "node:assert/strict";
import { describe, it } from "node:test";
import {
  accountCreateContract,
  accountCreateErrorMessage,
  accountCreatePayload,
  accountPasswordResetContract,
  accountPasswordResetErrorMessage,
  accountPasswordResetPayload,
  normalizeAccountPhone,
  normalizeAccountUsername,
  unicodeCodePointLength,
  validateAccountCreate,
  validateAccountPasswordReset,
  type AccountCreateForm
} from "../src/accountAdmin.ts";

const syntheticPassword = "abcd🔒123";

const validForm: AccountCreateForm = {
  phone: "+86 138-0000-0000",
  firstName: " 三 ",
  lastName: "",
  username: " @zhangsan ",
  password: syntheticPassword,
  confirmPassword: syntheticPassword,
  reason: " employee onboarding "
};

describe("internal account form", () => {
  it("keeps last name and username optional", () => {
    assert.deepEqual(validateAccountCreate({ ...validForm, username: "" }), {});
  });

  it("normalizes phone and username for the frozen request", () => {
    assert.equal(normalizeAccountPhone(validForm.phone), "8613800000000");
    assert.equal(normalizeAccountUsername(validForm.username), "zhangsan");
    const payload = accountCreatePayload(validForm, "command-1");
    assert.equal(Object.hasOwn(payload, "password"), true);
    delete payload.password;
    assert.deepEqual(payload, {
      command_id: "command-1",
      reason: "employee onboarding",
      phone: "8613800000000",
      first_name: "三",
      last_name: "",
      username: "zhangsan"
    });
  });

  it("requires phone, first name and reason but not last name", () => {
    const errors = validateAccountCreate({ ...validForm, phone: "", firstName: "", reason: "" });
    assert.ok(errors.phone);
    assert.ok(errors.firstName);
    assert.ok(errors.reason);
    assert.equal(errors.lastName, undefined);
  });

  it("matches username constraints enforced by the server", () => {
    assert.ok(validateAccountCreate({ ...validForm, username: "1bad" }).username);
    assert.ok(validateAccountCreate({ ...validForm, username: "abcd" }).username);
    assert.equal(validateAccountCreate({ ...validForm, username: "good_name1" }).username, undefined);
  });

  it("counts Unicode code points and requires matching initial passwords", () => {
    assert.equal(unicodeCodePointLength(syntheticPassword), 8);
    assert.equal(validateAccountCreate(validForm).password, undefined);
    assert.ok(validateAccountCreate({ ...validForm, password: "1234567", confirmPassword: "1234567" }).password);
    assert.ok(validateAccountCreate({ ...validForm, confirmPassword: "different" }).confirmPassword);
  });
});
describe("frozen account API adapter", () => {
  it("uses explicit preview, execute and registration-policy routes", () => {
    assert.equal(accountCreateContract.preview, "/api/tz/v1/accounts/create/preview");
    assert.equal(accountCreateContract.execute, "/api/tz/v1/accounts/create/execute");
    assert.equal(accountCreateContract.policy, "/api/tz/v1/registration-policy");
    assert.equal(accountPasswordResetContract.preview, "/api/tz/v1/accounts/password/reset/preview");
    assert.equal(accountPasswordResetContract.execute, "/api/tz/v1/accounts/password/reset/execute");
  });

  it("provides actionable stable-code messages", () => {
    assert.match(accountCreateErrorMessage("account_exists", "fallback"), /已被使用/);
    assert.match(accountCreateErrorMessage("confirmation_stale", "fallback"), /重新预演/);
    assert.match(accountCreateErrorMessage("idempotency_conflict", "fallback"), /新命令/);
    assert.match(accountCreateErrorMessage("confirmation_expired", "fallback"), /10 分钟/);
    assert.match(accountCreateErrorMessage("password_too_short", "fallback"), /8 个字符/);
  });
});

describe("account password reset adapter", () => {
  it("requires a matching password and audit reason", () => {
    assert.deepEqual(validateAccountPasswordReset({ password: syntheticPassword, confirmPassword: syntheticPassword, reason: "support ticket" }), {});
    const errors = validateAccountPasswordReset({ password: "short", confirmPassword: "other", reason: "" });
    assert.ok(errors.password);
    assert.ok(errors.confirmPassword);
    assert.ok(errors.reason);
  });

  it("builds the frozen payload without the confirmation-only field", () => {
    const payload = accountPasswordResetPayload(
      { password: syntheticPassword, confirmPassword: syntheticPassword, reason: " reset requested " },
      "reset-command-1",
      1001,
      true
    );
    assert.equal(Object.hasOwn(payload, "password"), true);
    delete payload.password;
    assert.deepEqual(payload, {
      command_id: "reset-command-1",
      reason: "reset requested",
      user_id: 1001,
      dry_run: true
    });
  });

  it("maps stable password-reset error codes", () => {
    assert.match(accountPasswordResetErrorMessage("password_too_short", "fallback"), /8 个字符/);
    assert.match(accountPasswordResetErrorMessage("account_not_found", "fallback"), /不存在/);
    assert.match(accountPasswordResetErrorMessage("confirmation_stale", "fallback"), /重新预演/);
    assert.match(accountPasswordResetErrorMessage("idempotency_conflict", "fallback"), /新命令/);
    assert.match(accountPasswordResetErrorMessage("confirmation_expired", "fallback"), /10 分钟/);
  });
});
