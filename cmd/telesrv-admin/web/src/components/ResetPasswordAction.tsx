import { CheckCircle2, KeyRound, Loader2, Play, X } from "lucide-react";
import { useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import {
  accountPasswordResetContract,
  accountPasswordResetErrorMessage,
  accountPasswordResetPayload,
  validateAccountPasswordReset,
  type AccountPasswordResetErrors,
  type AccountPasswordResetField,
  type AccountPasswordResetForm
} from "../accountAdmin";
import { api, APIError, errorMessage } from "../api";
import type { CommandResult } from "../types";
import { Alert } from "./ui";

const emptyForm: AccountPasswordResetForm = { password: "", confirmPassword: "", reason: "" };

function newCommandID(): string {
  return globalThis.crypto?.randomUUID?.() ?? `password-reset-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

export function ResetPasswordAction({ userID, accountLabel }: { userID: number; accountLabel: string }) {
  const [open, setOpen] = useState(false);
  const [form, setForm] = useState<AccountPasswordResetForm>(emptyForm);
  const [fieldErrors, setFieldErrors] = useState<AccountPasswordResetErrors>({});
  const [preview, setPreview] = useState<CommandResult | null>(null);
  const [completed, setCompleted] = useState<CommandResult | null>(null);
  const [commandID, setCommandID] = useState(newCommandID);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const requestLock = useRef(false);
  const pendingPassword = useRef("");

  function reset() {
    setForm(emptyForm);
    setFieldErrors({});
    setPreview(null);
    setCompleted(null);
    setCommandID(newCommandID());
    setError("");
    pendingPassword.current = "";
  }

  function close() {
    if (busy) return;
    reset();
    setOpen(false);
  }

  function updateField(field: AccountPasswordResetField, value: string) {
    setForm((current) => ({ ...current, [field]: value }));
    setFieldErrors((current) => ({ ...current, [field]: undefined }));
    setError("");
    if (preview || completed) {
      pendingPassword.current = "";
      setPreview(null);
      setCompleted(null);
      setCommandID(newCommandID());
    }
  }

  function handleCommandError(err: unknown) {
    const code = err instanceof APIError ? err.code : "";
    setError(accountPasswordResetErrorMessage(code, errorMessage(err)));
    if (["confirmation_stale", "confirmation_expired", "idempotency_conflict"].includes(code)) {
      pendingPassword.current = "";
      setPreview(null);
      setCommandID(newCommandID());
    }
  }

  async function runPreview() {
    if (requestLock.current) return;
    const errors = validateAccountPasswordReset(form);
    setFieldErrors(errors);
    if (Object.keys(errors).length > 0) return;

    requestLock.current = true;
    setBusy(true);
    setError("");
    setCompleted(null);
    try {
      const result = await api.command(
        accountPasswordResetContract.preview,
        accountPasswordResetPayload(form, commandID, userID, true)
      );
      pendingPassword.current = form.password;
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
      const result = await api.command(accountPasswordResetContract.execute, {
        ...accountPasswordResetPayload({ ...form, password: pendingPassword.current, confirmPassword: pendingPassword.current }, commandID, userID, false),
        confirmation_token: preview.confirmation_token
      });
      setCompleted(result);
      setPreview(null);
      pendingPassword.current = "";
      setForm((current) => ({ ...current, password: "", confirmPassword: "" }));
    } catch (err) {
      handleCommandError(err);
    } finally {
      requestLock.current = false;
      setBusy(false);
    }
  }

  const details = completed?.details;
  const changedAt = typeof details?.password_changed_at === "string" ? details.password_changed_at : "";
  const sessionsRevoked = typeof details?.sessions_revoked === "boolean" ? details.sessions_revoked : false;
  const expiresAt = preview?.confirmation_expires_at ? new Date(preview.confirmation_expires_at) : null;

  return (
    <>
      <button
        className="btn warn icon-text"
        type="button"
        onClick={() => {
          reset();
          setOpen(true);
        }}
      >
        <KeyRound size={15} /> 重置密码
      </button>
      {open && createPortal(
        <div className="modal-backdrop" role="presentation">
          <section className="modal command-modal password-reset-modal" role="dialog" aria-modal="true" aria-label="重置密码">
            <div className="modal-head">
              <div>
                <div className="eyebrow">账号高风险操作</div>
                <h2>重置密码</h2>
              </div>
              <button className="icon-btn" type="button" onClick={close} disabled={busy} aria-label="关闭重置密码窗口"><X size={15} /></button>
            </div>
            <div className="command-body">
              <div className="command-steps">
                <div className={`command-step ${form.reason.trim() ? "done" : "active"}`}><span>1</span><strong>填写新密码与原因</strong></div>
                <div className={`command-step ${preview?.dry_run ? "done" : form.reason.trim() ? "active" : ""}`}><span>2</span><strong>预演范围</strong></div>
                <div className={`command-step ${completed ? "done" : preview ? "active" : ""}`}><span>3</span><strong>二次确认</strong></div>
              </div>

              <div className="password-reset-fields">
                <PasswordField label="新密码" error={fieldErrors.password}>
                  <input
                    type="password"
                    value={form.password}
                    onChange={(event) => updateField("password", event.target.value)}
                    autoComplete="new-password"
                    aria-invalid={Boolean(fieldErrors.password)}
                  />
                </PasswordField>
                <PasswordField label="确认密码" error={fieldErrors.confirmPassword}>
                  <input
                    type="password"
                    value={form.confirmPassword}
                    onChange={(event) => updateField("confirmPassword", event.target.value)}
                    autoComplete="new-password"
                    aria-invalid={Boolean(fieldErrors.confirmPassword)}
                  />
                </PasswordField>
              </div>
              <span className="password-policy-hint">密码至少 8 个 Unicode 字符。页面、操作结果和验收记录均不会显示密码明文。</span>
              <label className={`form-field ${fieldErrors.reason ? "invalid" : ""}`}>
                <span>操作原因</span>
                <textarea
                  value={form.reason}
                  onChange={(event) => updateField("reason", event.target.value)}
                  rows={3}
                  placeholder="例如：员工忘记密码，工单 TZ-2026-002"
                  aria-invalid={Boolean(fieldErrors.reason)}
                />
                {fieldErrors.reason && <small className="field-error">{fieldErrors.reason}</small>}
              </label>

              <div className="action-scope" data-testid="password-reset-scope">
                <strong>{preview ? "预演通过，请核对重置范围" : "本次重置范围"}</strong>
                <span>账号：{accountLabel}</span>
                <span>账号 ID：{userID}</span>
                <span>新密码：已设置（不显示明文）</span>
                <span>现有已授权会话暂不强制下线</span>
                {expiresAt && <span>本次确认有效至：{expiresAt.toLocaleString()}</span>}
              </div>
              <div className="semantic-notice danger">
                <strong>重置后旧密码立即失效</strong>
                <span>该操作只更改后续登录密码，不删除账号，也不改变现有已授权会话。</span>
              </div>
              {error && <Alert>{error}</Alert>}
              {completed && (
                <div className="result-box password-reset-result" aria-live="polite">
                  <div className="result-title"><CheckCircle2 size={16} /><strong>密码重置完成</strong></div>
                  <div className="result-line"><span>账号 ID</span><strong>{typeof details?.user_id === "number" ? details.user_id : userID}</strong></div>
                  <div className="result-line"><span>更改时间</span><strong>{changedAt ? new Date(changedAt).toLocaleString() : "已更新"}</strong></div>
                  <div className="result-line"><span>现有会话</span><strong>{sessionsRevoked ? "已下线" : "保持授权"}</strong></div>
                  <div className="result-message">新密码已生效，可用于 TZ 客户端后续登录。</div>
                </div>
              )}
            </div>
            <div className="modal-actions">
              <button className="btn" type="button" onClick={close} disabled={busy}>关闭</button>
              {!completed && !preview && (
                <button className="btn icon-text" type="button" onClick={() => void runPreview()} disabled={busy}>
                  {busy ? <Loader2 size={15} className="spin" /> : <Play size={15} />} 预演重置
                </button>
              )}
              {!completed && preview && (
                <button className="btn" type="button" onClick={() => {
                  pendingPassword.current = "";
                  setPreview(null);
                  setCommandID(newCommandID());
                }} disabled={busy}>返回修改（需重新输入密码）</button>
              )}
              {!completed && (
                <button className="btn warn icon-text" type="button" onClick={() => void runExecute()} disabled={busy || !preview?.confirmation_token}>
                  <CheckCircle2 size={15} /> 确认重置密码
                </button>
              )}
            </div>
          </section>
        </div>,
        document.body
      )}
    </>
  );
}

function PasswordField({ label, error, children }: { label: string; error?: string; children: ReactNode }) {
  return (
    <label className={`form-field ${error ? "invalid" : ""}`}>
      <span>{label}</span>
      {children}
      {error ? <small className="field-error">{error}</small> : null}
    </label>
  );
}
