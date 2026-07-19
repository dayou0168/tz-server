import { Download, Loader2, RefreshCw, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { api, errorMessage } from "../api";
import { exportContract } from "../messageAdmin";
import type { ExportJob } from "../types";
import { Alert } from "./ui";

type ExportTarget =
  | { conversation_type: "private"; owner_user_id: number; peer_user_id: number }
  | { conversation_type: "private_owner"; owner_user_id: number }
  | { conversation_type: "channel"; channel_id: number };

function newOpaqueID(): string {
  return globalThis.crypto?.randomUUID?.() ?? `export-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

export function ExportRecordsButton({ disabled, target, label }: { disabled: boolean; target: () => ExportTarget; label: string }) {
  const [open, setOpen] = useState(false);
  const [reason, setReason] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const [job, setJob] = useState<ExportJob | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const idempotencyKey = useRef("");

  function close() {
    setOpen(false);
  }

  function reset() {
    setReason("");
    setFrom("");
    setTo("");
    setJob(null);
    setError("");
    idempotencyKey.current = newOpaqueID();
  }

  async function refresh(nextJob = job) {
    if (!nextJob) return;
    setBusy(true);
    setError("");
    try {
      setJob(await api.exportStatus(exportContract.status(nextJob.export_id)));
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  async function createExport() {
    if (!reason.trim()) {
      setError("请输入导出原因。");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const payload: Record<string, unknown> = { ...target(), reason: reason.trim(), format: "csv" };
      if (from) payload.from = new Date(from).toISOString();
      if (to) payload.to = new Date(to).toISOString();
      const created = await api.createExport(exportContract.create, payload, idempotencyKey.current);
      setJob(created);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  useEffect(() => {
    if (!open || !job || !["queued", "running"].includes(job.status)) return;
    const timer = window.setTimeout(() => void refresh(job), 1500);
    return () => window.clearTimeout(timer);
  }, [open, job?.export_id, job?.status]);

  return (
    <>
      <button className="btn icon-text" type="button" disabled={disabled} onClick={() => { reset(); setOpen(true); }}>
        <Download size={15} /> {label}
      </button>
      {open && createPortal(
        <div className="modal-backdrop" role="presentation">
          <section className="modal command-modal" role="dialog" aria-modal="true" aria-label={label}>
            <div className="modal-head">
              <div><div className="eyebrow">聊天记录导出</div><h2>{label}</h2></div>
              <button className="icon-btn" type="button" onClick={close} aria-label="关闭"><X size={15} /></button>
            </div>
            <div className="command-body">
              <div className="semantic-notice neutral">
                <strong>只导出记录，不下载媒体本体</strong>
                <span>图片、音频、视频和文件只使用 [图片]、[音频]、[视频]、[文件名] 占位。</span>
              </div>
              <label className="form-field"><span>导出原因</span><textarea rows={3} value={reason} onChange={(event) => setReason(event.target.value)} placeholder="填写授权工单或归档用途" /></label>
              <div className="export-range-grid">
                <label className="form-field"><span>开始时间（可选）</span><input type="datetime-local" value={from} onChange={(event) => setFrom(event.target.value)} /></label>
                <label className="form-field"><span>结束时间（可选）</span><input type="datetime-local" value={to} onChange={(event) => setTo(event.target.value)} /></label>
              </div>
              {error && <Alert>{error}</Alert>}
              {job && (
                <div className="export-job" data-export-status={job.status}>
                  <div><span>任务</span><strong className="mono">{job.export_id}</strong></div>
                  <div><span>状态</span><strong>{job.status}</strong></div>
                  <div><span>记录数</span><strong>{job.row_count}</strong></div>
                  <div><span>有效期</span><strong>{job.expires_at ? new Date(job.expires_at).toLocaleString() : "-"}</strong></div>
                  {job.error_code && <Alert>{job.error_code}</Alert>}
                </div>
              )}
            </div>
            <div className="modal-actions">
              <button className="btn" type="button" onClick={close}>关闭</button>
              {job && ["queued", "running"].includes(job.status) && (
                <button className="btn icon-text" type="button" onClick={() => void refresh()} disabled={busy}>
                  {busy ? <Loader2 size={15} className="spin" /> : <RefreshCw size={15} />} 刷新状态
                </button>
              )}
              {!job && <button className="btn primary icon-text" type="button" onClick={() => void createExport()} disabled={busy}>{busy ? <Loader2 size={15} className="spin" /> : <Download size={15} />} 创建导出</button>}
              {job?.status === "completed" && <a className="btn primary icon-text" href={exportContract.download(job.export_id)}><Download size={15} /> 下载 CSV</a>}
            </div>
          </section>
        </div>,
        document.body
      )}
    </>
  );
}
