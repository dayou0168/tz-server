export const accountCreateContract = {
  policy: "/api/tz/v1/registration-policy",
  preview: "/api/tz/v1/accounts/create/preview",
  execute: "/api/tz/v1/accounts/create/execute"
} as const;

export const accountPasswordResetContract = {
  preview: "/api/tz/v1/accounts/password/reset/preview",
  execute: "/api/tz/v1/accounts/password/reset/execute"
} as const;

export const accountPasswordMinimumCodePoints = 8;

export type AccountCreateForm = {
  phone: string;
  firstName: string;
  lastName: string;
  username: string;
  password: string;
  confirmPassword: string;
  reason: string;
};

export type AccountCreateField = keyof AccountCreateForm;
export type AccountCreateErrors = Partial<Record<AccountCreateField, string>>;

export type AccountPasswordResetForm = {
  password: string;
  confirmPassword: string;
  reason: string;
};

export type AccountPasswordResetField = keyof AccountPasswordResetForm;
export type AccountPasswordResetErrors = Partial<Record<AccountPasswordResetField, string>>;

export function unicodeCodePointLength(value: string): number {
  return [...value].length;
}

function validatePasswordPair(
  password: string,
  confirmPassword: string,
  passwordLabel: string,
  confirmLabel: string
): Pick<AccountPasswordResetErrors, "password" | "confirmPassword"> {
  const errors: Pick<AccountPasswordResetErrors, "password" | "confirmPassword"> = {};
  if (!password) {
    errors.password = `请输入${passwordLabel}。`;
  } else if (unicodeCodePointLength(password) < accountPasswordMinimumCodePoints) {
    errors.password = `${passwordLabel}至少需要 ${accountPasswordMinimumCodePoints} 个字符。`;
  }
  if (!confirmPassword) {
    errors.confirmPassword = `请再次输入${confirmLabel}。`;
  } else if (password !== confirmPassword) {
    errors.confirmPassword = "两次输入的密码不一致。";
  }
  return errors;
}

export function normalizeAccountPhone(value: string): string {
  return value.replace(/\D/g, "");
}

export function normalizeAccountUsername(value: string): string {
  return value.trim().replace(/^@/, "");
}

export function validateAccountCreate(form: AccountCreateForm): AccountCreateErrors {
  const errors: AccountCreateErrors = validatePasswordPair(form.password, form.confirmPassword, "初始密码", "初始密码");
  const phone = normalizeAccountPhone(form.phone);
  const firstName = form.firstName.trim();
  const lastName = form.lastName.trim();
  const username = normalizeAccountUsername(form.username);

  if (!phone) {
    errors.phone = "请输入手机号。";
  } else if (!/^\d{5,32}$/.test(phone)) {
    errors.phone = "手机号应包含 5–32 位数字。";
  }
  if (!firstName) {
    errors.firstName = "请输入名字。";
  } else if ([...firstName].length > 64) {
    errors.firstName = "名字不能超过 64 个字符。";
  }
  if ([...lastName].length > 64) {
    errors.lastName = "姓氏不能超过 64 个字符。";
  }
  if (username && !/^[A-Za-z][A-Za-z0-9_]{4,31}$/.test(username)) {
    errors.username = "用户名需为 5–32 位，以字母开头，仅使用字母、数字或下划线。";
  }
  if (!form.reason.trim()) {
    errors.reason = "请填写操作原因。";
  }
  return errors;
}

export function accountCreatePayload(form: AccountCreateForm, commandID: string): Record<string, unknown> {
  return {
    command_id: commandID,
    reason: form.reason.trim(),
    phone: normalizeAccountPhone(form.phone),
    first_name: form.firstName.trim(),
    last_name: form.lastName.trim(),
    username: normalizeAccountUsername(form.username),
    password: form.password
  };
}

export function validateAccountPasswordReset(form: AccountPasswordResetForm): AccountPasswordResetErrors {
  const errors: AccountPasswordResetErrors = validatePasswordPair(form.password, form.confirmPassword, "新密码", "新密码");
  if (!form.reason.trim()) {
    errors.reason = "请填写操作原因。";
  }
  return errors;
}

export function accountPasswordResetPayload(
  form: AccountPasswordResetForm,
  commandID: string,
  userID: number,
  dryRun: boolean
): Record<string, unknown> {
  return {
    command_id: commandID,
    reason: form.reason.trim(),
    user_id: userID,
    password: form.password,
    dry_run: dryRun
  };
}

export function accountCreateErrorMessage(code: string, fallback: string): string {
  switch (code) {
    case "account_exists":
      return "该手机号或用户名已被使用，请核对后重试。";
    case "confirmation_stale":
      return "账号状态已发生变化，请重新预演后再确认。";
    case "idempotency_conflict":
      return "本次命令与另一请求冲突，已生成新命令，请重新预演。";
    case "confirmation_expired":
      return "预演确认已超过 10 分钟，请重新预演。";
    case "password_too_short":
      return "密码至少需要 8 个字符，请重新输入。";
    default:
      return fallback;
  }
}

export function accountPasswordResetErrorMessage(code: string, fallback: string): string {
  switch (code) {
    case "account_not_found":
      return "该账号不存在或已不可用，请返回账号列表重新选择。";
    case "password_too_short":
      return "新密码至少需要 8 个字符，请重新输入。";
    case "confirmation_stale":
      return "账号状态已发生变化，请重新预演后再确认。";
    case "idempotency_conflict":
      return "本次命令与另一请求冲突，已生成新命令，请重新预演。";
    case "confirmation_expired":
      return "预演确认已超过 10 分钟，请重新预演。";
    default:
      return fallback;
  }
}
