import { ArrowLeft, CheckCircle2, CircleAlert, Loader2, Play, RefreshCw, RotateCcw, ShieldCheck, UserPlus } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  accountCreateContract,
  accountCreateErrorMessage,
  accountCreatePayload,
  unicodeCodePointLength,
  normalizeAccountPhone,
  normalizeAccountUsername,
  validateAccountCreate,
  type AccountCreateErrors,
  type AccountCreateField,
  type AccountCreateForm
} from "../accountAdmin";
import { api, APIError, errorMessage } from "../api";
import { Alert, Badge, PageFrame } from "../components/ui";
import type { Navigate } from "../routing";
import type { CommandResult, CreatedAccountDetails, RegistrationPolicy } from "../types";

const emptyForm: AccountCreateForm = {
  phone: "",
  firstName: "",
  lastName: "",
  username: "",
  password: "",
  confirmPassword: "",
  reason: ""
};

function newCommandID(): string {
  return globalThis.crypto?.randomUUID?.() ?? `account-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

function resultDetails(result: CommandResult | null): CreatedAccountDetails | null {
  const details = result?.details;
  if (!details || typeof details.user_id !== "number") return null;
  return details as unknown as CreatedAccountDetails;
}

export function AccountCreatePage({ navigate }: { navigate: Navigate }) {
  const [form, setForm] = useState<AccountCreateForm>(emptyForm);
  const [fieldErrors, setFieldErrors] = useState<AccountCreateErrors>({});
  const [policy, setPolicy] = useState<RegistrationPolicy | null>(null);
  const [policyError, setPolicyError] = useState("");
  const [policyBusy, setPolicyBusy] = useState(false);
  const [preview, setPreview] = useState<CommandResult | null>(null);
  const [created, setCreated] = useState<CommandResult | null>(null);
  const [commandID, setCommandID] = useState(newCommandID);
  const [pendingPasswordLength, setPendingPasswordLength] = useState(0);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const requestLock = useRef(false);
  const pendingPassword = useRef("");

  async function loadPolicy() {
    setPolicyBusy(true);
    setPolicyError("");
    try {
      setPolicy(await api.registrationPolicy());
    } catch (err) {
      setPolicyError(errorMessage(err));
    } finally {
      setPolicyBusy(false);
    }
  }

  useEffect(() => {
    void loadPolicy();
  }, []);

  function updateField(field: AccountCreateField, value: string) {
    setForm((current) => ({ ...current, [field]: value }));
    setFieldErrors((current) => ({ ...current, [field]: undefined }));
    setError("");
    if (preview || created) {
      pendingPassword.current = "";
      setPendingPasswordLength(0);
      setPreview(null);
      setCreated(null);
      setCommandID(newCommandID());
    }
  }

  function resetForm() {
    setForm(emptyForm);
    setFieldErrors({});
    setPreview(null);
    setCreated(null);
    pendingPassword.current = "";
    setPendingPasswordLength(0);
    setError("");
    setCommandID(newCommandID());
  }

  function handleCommandError(err: unknown) {
    const code = err instanceof APIError ? err.code : "";
    setError(accountCreateErrorMessage(code, errorMessage(err)));
    if (["confirmation_stale", "confirmation_expired", "idempotency_conflict"].includes(code)) {
      pendingPassword.current = "";
      setPendingPasswordLength(0);
      setPreview(null);
      setCommandID(newCommandID());
    }
  }

  async function runPreview() {
    if (requestLock.current) return;
    const errors = validateAccountCreate(form);
    setFieldErrors(errors);
    if (Object.keys(errors).length > 0) return;

    requestLock.current = true;
    setBusy(true);
    setError("");
    setCreated(null);
    try {
      const result = await api.command(accountCreateContract.preview, accountCreatePayload(form, commandID));
      pendingPassword.current = form.password;
      setPendingPasswordLength(unicodeCodePointLength(form.password));
      setForm((current) => ({ ...current, password: "", confirmPassword: "" }));
      setPreview(result);
    } catch (err) {
      handleCommandError(err);
    } finally {
      requestLock.current = false;
      setBusy(false);
    }
  }

  async function runExecute() {
    if (requestLock.current || !preview?.confirmation_token) return;
    if (preview.confirmation_expires_at && new Date(preview.confirmation_expires_at).getTime() <= Date.now()) {
      handleCommandError(new APIError(410, "preview expired", "confirmation_expired", true));
      return;
    }

    requestLock.current = true;
    setBusy(true);
    setError("");
    try {
      const result = await api.command(accountCreateContract.execute, {
        ...accountCreatePayload({ ...form, password: pendingPassword.current, confirmPassword: pendingPassword.current }, commandID),
        confirmation_token: preview.confirmation_token
      });
      setCreated(result);
      setPreview(null);
      pendingPassword.current = "";
      setPendingPasswordLength(0);
      setForm((current) => ({ ...current, password: "", confirmPassword: "" }));
    } catch (err) {
      handleCommandError(err);
    } finally {
      requestLock.current = false;
      setBusy(false);
    }
  }

  const normalizedPhone = normalizeAccountPhone(form.phone);
  const normalizedUsername = normalizeAccountUsername(form.username);
  const fullName = [form.firstName.trim(), form.lastName.trim()].filter(Boolean).join(" ");
  const expiresAt = preview?.confirmation_expires_at ? new Date(preview.confirmation_expires_at) : null;
  const details = resultDetails(created);
  const policyClosed = policy?.mode === "precreated_only" && policy.free_registration === false && policy.precreated_accounts_can_login === true;

  return (
    <PageFrame
      title="创建内部账号"
      eyebrow="账号 / 后台预创建"
      actions={<button className="btn icon-text" type="button" onClick={() => navigate("/accounts")}><ArrowLeft size={15} /> 返回账号列表</button>}
    >
      <section className={`registration-policy ${policyClosed ? "ready" : policy ? "warning" : ""}`} aria-live="polite">
        <div className="policy-icon">{policyClosed ? <ShieldCheck size={21} /> : <CircleAlert size={21} />}</div>
        <div>
          <strong>{policyBusy ? "正在读取注册策略…" : policyClosed ? "客户端自由注册已关闭" : "注册策略待确认"}</strong>
          <span>{policyClosed ? "账号需由管理后台预创建，创建成功后才可在 TZ 客户端登录。" : policy ? "当前策略与预创建模式不一致，请先联系服务端管理员。" : "尚未取得当前注册策略。"}</span>
        </div>
        <button className="btn compact-btn icon-text" type="button" onClick={() => void loadPolicy()} disabled={policyBusy}>
          {policyBusy ? <Loader2 size={14} className="spin" /> : <RefreshCw size={14} />} 刷新策略
        </button>
      </section>
      {policyError && <Alert>注册策略读取失败：{policyError}</Alert>}

      <div className="account-create-layout">
        <form className="account-create-form" onSubmit={(event) => { event.preventDefault(); void runPreview(); }} noValidate>
          <div className="section-head">
            <div><h2>账号资料</h2><p>手机号和名字必填；姓氏、用户名可以留空。</p></div>
            <Badge>普通内部账号</Badge>
          </div>
          <div className="account-fields-grid">
            <Field label="手机号" required error={fieldErrors.phone} hint="可输入 +、空格或短横线，提交时会规范为纯数字。">
              <input value={form.phone} onChange={(event) => updateField("phone", event.target.value)} autoComplete="tel" inputMode="tel" placeholder="+86 138 0000 0000" aria-invalid={Boolean(fieldErrors.phone)} />
            </Field>
            <Field label="名字" required error={fieldErrors.firstName}>
              <input value={form.firstName} onChange={(event) => updateField("firstName", event.target.value)} autoComplete="given-name" maxLength={64} placeholder="例如：三" aria-invalid={Boolean(fieldErrors.firstName)} />
            </Field>
            <Field label="姓氏" optional error={fieldErrors.lastName}>
              <input value={form.lastName} onChange={(event) => updateField("lastName", event.target.value)} autoComplete="family-name" maxLength={64} placeholder="可留空" aria-invalid={Boolean(fieldErrors.lastName)} />
            </Field>
            <Field label="用户名" optional error={fieldErrors.username} hint="5–32 位，以字母开头；可输入或省略 @。">
              <input value={form.username} onChange={(event) => updateField("username", event.target.value)} autoComplete="off" maxLength={33} placeholder="例如：zhangsan" aria-invalid={Boolean(fieldErrors.username)} />
            </Field>
            <Field label="初始密码" required error={fieldErrors.password} hint="至少 8 个字符；将用于账号首次及后续登录。">
              <input
                value={form.password}
                onChange={(event) => updateField("password", event.target.value)}
                type="password"
                autoComplete="new-password"
                aria-invalid={Boolean(fieldErrors.password)}
              />
            </Field>
            <Field label="确认密码" required error={fieldErrors.confirmPassword} hint="请再次输入相同密码。">
              <input
                value={form.confirmPassword}
                onChange={(event) => updateField("confirmPassword", event.target.value)}
                type="password"
                autoComplete="new-password"
                aria-invalid={Boolean(fieldErrors.confirmPassword)}
              />
            </Field>
          </div>
          <Field label="操作原因" required error={fieldErrors.reason} hint="用于操作审计，不会展示给账号使用者。">
            <textarea value={form.reason} onChange={(event) => updateField("reason", event.target.value)} rows={3} placeholder="例如：新员工入职，工单 TZ-2026-001" aria-invalid={Boolean(fieldErrors.reason)} />
          </Field>
          {error && <Alert>{error}</Alert>}
          <div className="account-form-actions">
            <button className="btn" type="button" onClick={resetForm} disabled={busy}><RotateCcw size={15} /> 重置</button>
            <button className="btn primary icon-text" type="submit" disabled={busy || Boolean(created) || !policyClosed}>
              {busy ? <Loader2 size={15} className="spin" /> : <Play size={15} />} 预演创建
            </button>
          </div>
        </form>

        <aside className="account-create-review" aria-live="polite">
          {!preview && !created && (
            <div className="review-placeholder">
              <UserPlus size={28} />
              <strong>先填写账号资料并预演</strong>
              <span>预演不会创建账号。确认范围无误后，才会开放最终执行按钮。</span>
            </div>
          )}
          {preview && (
            <div className="review-content">
              <div className="review-title"><CheckCircle2 size={19} /><div><strong>预演通过，等待确认</strong><span>请再次核对以下创建范围。</span></div></div>
              <dl className="review-list">
                <div><dt>手机号</dt><dd className="mono">+{normalizedPhone}</dd></div>
                <div><dt>姓名</dt><dd>{fullName}</dd></div>
                <div><dt>用户名</dt><dd>{normalizedUsername ? `@${normalizedUsername}` : "未设置"}</dd></div>
                <div><dt>初始密码</dt><dd>已设置（{pendingPasswordLength} 个字符，不显示明文）</dd></div>
                <div><dt>账号类型</dt><dd>普通内部账号</dd></div>
                <div><dt>登录状态</dt><dd>创建成功后可在 TZ 客户端登录</dd></div>
                <div><dt>预演有效期</dt><dd>{expiresAt ? expiresAt.toLocaleString() : "10 分钟"}</dd></div>
              </dl>
              <div className="preview-message">{preview.message || "账号资料校验通过。"}</div>
              <button className="btn primary full icon-text" type="button" onClick={() => void runExecute()} disabled={busy}>
                {busy ? <Loader2 size={15} className="spin" /> : <CheckCircle2 size={15} />} 确认创建内部账号
              </button>
              <button className="btn full" type="button" onClick={() => {
                pendingPassword.current = "";
                setPendingPasswordLength(0);
                setPreview(null);
                setCommandID(newCommandID());
              }} disabled={busy}>返回修改（需重新输入密码）</button>
            </div>
          )}
          {created && details && (
            <div className="created-account-result">
              <CheckCircle2 size={34} />
              <div><strong>内部账号创建成功</strong><span>该账号已具备 TZ 客户端登录资格。</span></div>
              <dl className="review-list">
                <div><dt>账号 ID</dt><dd className="mono">{details.user_id}</dd></div>
                <div><dt>手机号</dt><dd className="mono">+{details.phone}</dd></div>
                <div><dt>姓名</dt><dd>{[details.first_name, details.last_name].filter(Boolean).join(" ")}</dd></div>
                <div><dt>用户名</dt><dd>{details.username ? `@${details.username}` : "未设置"}</dd></div>
                <div><dt>状态</dt><dd><Badge tone="good">可在 TZ 客户端登录</Badge></dd></div>
              </dl>
              <button className="btn primary full" type="button" onClick={() => navigate(`/accounts/${details.user_id}`)}>查看账号详情</button>
              <button className="btn full" type="button" onClick={resetForm}>继续创建</button>
            </div>
          )}
        </aside>
      </div>
    </PageFrame>
  );
}

function Field({ label, required, optional, error, hint, children }: { label: string; required?: boolean; optional?: boolean; error?: string; hint?: string; children: ReactNode }) {
  return (
    <label className={`account-field ${error ? "invalid" : ""}`}>
      <span className="account-field-label">{label} {required && <em>必填</em>}{optional && <small>可选</small>}</span>
      {children}
      {error ? <span className="field-error">{error}</span> : hint ? <span className="field-hint">{hint}</span> : null}
    </label>
  );
}
