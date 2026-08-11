import { Check, CheckCircle2, CircleAlert, Copy, FileJson, Loader2, Play, X } from "lucide-react";
import type { ReactNode } from "react";
import { useEffect, useMemo, useState } from "react";
import { createPortal } from "react-dom";
import { api, APIError, errorMessage } from "../api";
import { useI18n } from "../i18n";
import type { CommandResult } from "../types";
import { Alert, JsonBlock } from "./ui";

type ActionTone = "neutral" | "warn" | "danger";

type ActionScope = {
  title: string;
  details: string[];
};

function newCommandID(): string {
  return globalThis.crypto?.randomUUID?.() ?? `cmd-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

function actionErrorMessage(error: unknown): string {
  if (!(error instanceof APIError)) return errorMessage(error);
  switch (error.code) {
    case "confirmation_stale":
      return "预演范围已经变化，必须重新预演后才能执行。";
    case "confirmation_expired":
      return "预演确认已超过 10 分钟，请重新预演。";
    case "idempotency_conflict":
      return "command_id 已被不同请求占用，已取消本次确认，请重新预演。";
    case "command_in_progress":
      return "同一命令仍在执行，请稍后重试。";
    default:
      return error.message;
  }
}

export function ActionButton({
  label,
  path,
  payload,
  icon,
  compact = false,
  tone = "danger",
	onDone,
	previewPath,
	executePath,
	scope,
	dangerNotice,
	confirmationText,
	disabled = false,
	onError,
	secretField
}: {
  label: string;
  path: string;
  payload: () => Record<string, unknown>;
  icon?: ReactNode;
  compact?: boolean;
  tone?: ActionTone;
  // disabled keeps a form from opening the confirm flow at all while its own
  // validation is unhappy, so the operator fixes the field instead of reading a
  // backend rejection.
	disabled?: boolean;
	onDone?: () => void;
	previewPath?: string;
  executePath?: string;
  scope?: () => ActionScope;
  dangerNotice?: string;
	confirmationText?: string;
  // onError lets a page react to a failure the operator cannot fix by editing the
  // form — an optimistic-locking 409, say — and replace the raw backend text with
  // an explanation by returning it.
  onError?: (error: unknown) => string | undefined;
	secretField?: string;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [reason, setReason] = useState("");
  const [result, setResult] = useState<CommandResult | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
	const [commandID, setCommandID] = useState("");
  const [confirmInput, setConfirmInput] = useState("");
  const [clock, setClock] = useState(Date.now());
	const explicitFlow = Boolean(previewPath && executePath);
	const [secretCopied, setSecretCopied] = useState(false);

  function reset() {
    setReason("");
    setResult(null);
    setError("");
		setCommandID(newCommandID());
		setConfirmInput("");
		setSecretCopied(false);
  }

  async function run(confirm: boolean) {
    if (!reason.trim()) {
      setError(t("action.reasonRequired"));
      return;
    }
    setBusy(true);
    setError("");
    try {
      let commandResult: CommandResult;
      if (explicitFlow) {
        const body: Record<string, unknown> = {
          ...payload(),
          command_id: commandID,
          reason: reason.trim()
        };
        if (confirm) {
          if (!result?.confirmation_token) throw new Error("必须先完成预演。 ");
          if (result.confirmation_expires_at && new Date(result.confirmation_expires_at).getTime() <= Date.now()) {
            throw new APIError(410, "preview expired", "confirmation_expired", true);
          }
          body.confirmation_token = result.confirmation_token;
          if (confirmationText) body.confirm_text = confirmInput;
        }
        commandResult = await api.command(confirm ? executePath! : previewPath!, body);
      } else {
        commandResult = await api.action(path, { ...payload(), reason, confirm });
      }
      setResult(commandResult);
      if (confirm) {
        onDone?.();
      }
	} catch (err) {
		setError(onError?.(err) || actionErrorMessage(err));
      if (err instanceof APIError && ["confirmation_stale", "confirmation_expired", "idempotency_conflict"].includes(err.code)) {
        setResult(null);
        setCommandID(newCommandID());
			setConfirmInput("");
		}
    } finally {
      setBusy(false);
    }
  }

  const previewExpiresAt = result?.confirmation_expires_at ? new Date(result.confirmation_expires_at).getTime() : 0;
  const previewExpired = explicitFlow && Boolean(previewExpiresAt) && previewExpiresAt <= clock;
  const canConfirm = Boolean(result?.dry_run && !result.error && (!explicitFlow || (result.confirmation_token && !previewExpired)));
  const phraseMatches = !confirmationText || confirmInput === confirmationText;
  const triggerClass = `btn ${tone === "danger" ? "danger" : tone === "warn" ? "warn" : ""} ${compact ? "compact-btn" : ""}`;
  const previewPayload = useMemo(() => {
    try {
      return payload();
    } catch (err) {
      return { payload_error: errorMessage(err) };
    }
  }, [open, payload]);
	const actionScope = useMemo(() => {
    try {
      return scope?.() ?? null;
    } catch (err) {
      return { title: "范围不可用", details: [errorMessage(err)] };
    }
  }, [open, scope, previewPayload]);

  useEffect(() => {
    if (!open || !previewExpiresAt) return;
    const delay = Math.max(0, Math.min(previewExpiresAt - Date.now() + 20, 2_147_000_000));
    const timer = window.setTimeout(() => setClock(Date.now()), delay);
		return () => window.clearTimeout(timer);
	}, [open, previewExpiresAt]);
	const secretValue = secretField && result?.details && typeof result.details[secretField] === "string"
    ? result.details[secretField] as string
    : "";
  const visibleDetails = secretValue && result?.details
    ? Object.fromEntries(Object.entries(result.details).filter(([key]) => key !== secretField))
    : result?.details;

  async function copySecret() {
    await navigator.clipboard.writeText(secretValue);
		setSecretCopied(true);
	}

  return (
    <>
      <button
        className={triggerClass}
        type="button"
        disabled={disabled}
        onClick={() => {
          reset();
          setOpen(true);
        }}
      >
        {icon}
        {label}
      </button>
      {open && createPortal(
        <div className="modal-backdrop" role="presentation">
          <section className="modal command-modal" role="dialog" aria-modal="true" aria-label={label}>
            <div className="modal-head">
              <div>
                <div className="eyebrow">{t("action.flow")}</div>
                <h2>{label}</h2>
              </div>
              <button className="icon-btn" type="button" onClick={() => setOpen(false)} aria-label={t("action.close")}><X size={15} /></button>
            </div>
            <div className="command-body">
              <div className="command-steps">
                <div className={`command-step ${reason.trim() ? "done" : "active"}`}>
                  <span>1</span><strong>{t("action.stepReason")}</strong>
                </div>
                <div className={`command-step ${result?.dry_run ? "done" : reason.trim() ? "active" : ""}`}>
                  <span>2</span><strong>{t("action.stepDryRun")}</strong>
                </div>
                <div className={`command-step ${result && !result.dry_run && !result.error ? "done" : canConfirm ? "active" : ""}`}>
                  <span>3</span><strong>{t("action.stepConfirm")}</strong>
                </div>
              </div>
              <label className="form-field">
                <span>{t("action.reason")}</span>
                <textarea value={reason} onChange={(event) => setReason(event.target.value)} rows={3} placeholder={t("action.reasonPlaceholder")} />
              </label>
              {actionScope && (
                <div className="action-scope" data-testid="action-scope">
                  <strong>{actionScope.title}</strong>
                  {actionScope.details.map((detail) => <span key={detail}>{detail}</span>)}
                </div>
              )}
              {dangerNotice && <div className="semantic-notice danger"><strong>高风险操作</strong><span>{dangerNotice}</span></div>}
              <div className="command-preview">
                <div className="preview-head"><FileJson size={14} /> {t("action.requestPreview")}</div>
                <JsonBlock value={JSON.stringify(previewPayload, null, 2)} />
              </div>
              {error && <Alert>{error}</Alert>}
              {result && (
                <div className="result-box">
                <div className="result-title">
                    {result.error ? <CircleAlert size={16} /> : <CheckCircle2 size={16} />}
                  <strong>{result.message || result.error || t("action.result")}</strong>
                </div>
                <div className="result-line"><span>{t("action.commandID")}</span><strong>{result.command_id}</strong></div>
                <div className="result-line"><span>{t("action.status")}</span><strong>{result.status}</strong></div>
                <div className="result-line"><span>{t("action.dryRun")}</span><strong>{result.dry_run ? t("common.yes") : t("common.no")}</strong></div>
                  {typeof result.affected === "number" && <div className="result-line"><span>影响记录</span><strong>{result.affected}</strong></div>}
                  {result.confirmation_expires_at && <div className="result-line"><span>确认有效期</span><strong>{new Date(result.confirmation_expires_at).toLocaleString()}</strong></div>}
                  <div className="result-message">{result.message || result.error}</div>
                  {secretValue && (
                    <div className="secret-reveal">
                      <div className="secret-reveal-label">{t("action.oneTimeSecret")}</div>
                      <div className="secret-reveal-row">
                        <code className="secret-reveal-value">{"•".repeat(Math.min(secretValue.length, 40))}</code>
                        <button className="btn icon-text" type="button" onClick={() => void copySecret()}>
                          {secretCopied ? <Check size={15} /> : <Copy size={15} />}
                          {secretCopied ? t("common.copied") : t("common.copy")}
                        </button>
                      </div>
                    </div>
                  )}
                  {visibleDetails && Object.keys(visibleDetails).length > 0 && <JsonBlock value={JSON.stringify(visibleDetails, null, 2)} />}
                </div>
              )}
              {canConfirm && confirmationText && (
                <label className="form-field high-risk-confirm">
                  <span>输入 <strong className="mono">{confirmationText}</strong> 才能彻底删除</span>
                  <input value={confirmInput} onChange={(event) => setConfirmInput(event.target.value)} autoComplete="off" />
                </label>
              )}
              {previewExpired && <Alert>本次预演确认已超过 10 分钟，必须重新预演。</Alert>}
            </div>
            <div className="modal-actions">
              <button className="btn" type="button" onClick={() => setOpen(false)}>{t("common.close")}</button>
              <button className="btn icon-text" type="button" onClick={() => run(false)} disabled={busy}>
                {busy ? <Loader2 size={15} className="spin" /> : <Play size={15} />}
                {result ? t("action.runAgain") : t("action.runDry")}
              </button>
              <button className="btn danger icon-text" type="button" onClick={() => run(true)} disabled={busy || !canConfirm || !phraseMatches}>
                <CheckCircle2 size={15} />
                {t("action.confirm")}
              </button>
            </div>
          </section>
        </div>,
        document.body
      )}
    </>
  );
}
