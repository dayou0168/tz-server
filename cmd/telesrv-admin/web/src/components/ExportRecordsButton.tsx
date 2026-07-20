import { Download, Loader2, RefreshCw, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { api, errorMessage } from "../api";
import { exportContract } from "../messageAdmin";
import type { ExportFormat, ExportJob } from "../types";
import { Alert } from "./ui";

type ExportTarget =
  | { conversation_type: "private"; owner_user_id: number; peer_user_id: number }
  | { conversation_type: "private_owner"; owner_user_id: number }
  | { conversation_type: "channel"; channel_id: number };

type ExportScope = {
  subject: string;
  coverage: string;
};

type ExportRecordsButtonProps = {
  disabled: boolean;
  target: () => ExportTarget;
  title: string;
  scope: () => ExportScope;
};

function newOpaqueID(): string {
  return globalThis.crypto?.randomUUID?.() ?? `export-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

function formatLabel(format: ExportFormat): string {
  return format === "xlsx" ? "Excel 工作簿（.xlsx）" : "CSV 文件（.csv）";
}

function timeRangeLabel(from: string, to: string): string {
  if (!from && !to) return "全部时间";
  const start = from ? new Date(from).toLocaleString() : "最早记录";
  const end = to ? new Date(to).toLocaleString() : "最新记录";
  return `${start} 至 ${end}`;
}

function downloadFilename(job: ExportJob, target: ExportTarget): string {
  const format = job.format || "xlsx";
  if (target.conversation_type === "private_owner") {
    return `TZ-用户${target.owner_user_id}-全部私聊-${job.export_id}.${format}`;
  }
  if (target.conversation_type === "private") {
    return `TZ-用户${target.owner_user_id}-与用户${target.peer_user_id}-私聊-${job.export_id}.${format}`;
  }
  return `TZ-群聊${target.channel_id}-${job.export_id}.${format}`;
}

export function ExportRecordsButton({ disabled, target, title, scope }: ExportRecordsButtonProps) {
  const [open, setOpen] = useState(false);
  const [reason, setReason] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const [format, setFormat] = useState<ExportFormat>("xlsx");
  const [job, setJob] = useState<ExportJob | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [selectedTarget, setSelectedTarget] = useState<ExportTarget | null>(null);
  const [selectedScope, setSelectedScope] = useState<ExportScope | null>(null);
  const idempotencyKey = useRef("");

  function close() {
    setOpen(false);
  }

  function reset() {
    setReason("");
    setFrom("");
    setTo("");
    setFormat("xlsx");
    setJob(null);
    setError("");
    setSelectedTarget(target());
    setSelectedScope(scope());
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
      if (!selectedTarget) return;
      const payload: Record<string, unknown> = { ...selectedTarget, reason: reason.trim(), format };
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
        <Download size={15} /> 导出 Excel
      </button>
      {open && createPortal(
        <div className="modal-backdrop" role="presentation">
          <section className="modal command-modal" role="dialog" aria-modal="true" aria-label={title}>
            <div className="modal-head">
              <div><div className="eyebrow">聊天记录导出</div><h2>{title}</h2></div>
              <button className="icon-btn" type="button" onClick={close} aria-label="关闭"><X size={15} /></button>
            </div>
            <div className="command-body">
              <div className="semantic-notice neutral">
                <strong>只导出记录，不下载媒体本体</strong>
                <span>图片、音频、视频和文件只使用 [图片]、[音频]、[视频]、[文件名] 占位。</span>
              </div>
              <div className="export-summary" aria-label="导出范围">
                <div><span>对象</span><strong>{selectedScope?.subject || "-"}</strong></div>
                <div><span>范围</span><strong>{selectedScope?.coverage || "-"}</strong></div>
                <div><span>时间</span><strong>{timeRangeLabel(from, to)}</strong></div>
                <div><span>文件</span><strong>{formatLabel(job?.format || format)}</strong></div>
              </div>
              <label className="form-field"><span>导出原因</span><textarea rows={3} value={reason} onChange={(event) => setReason(event.target.value)} placeholder="填写授权工单或归档用途" /></label>
              <div className="export-range-grid">
                <label className="form-field"><span>开始时间（可选）</span><input type="datetime-local" value={from} onChange={(event) => setFrom(event.target.value)} /></label>
                <label className="form-field"><span>结束时间（可选）</span><input type="datetime-local" value={to} onChange={(event) => setTo(event.target.value)} /></label>
              </div>
              <label className="form-field">
                <span>文件类型</span>
                <select value={format} onChange={(event) => setFormat(event.target.value as ExportFormat)} disabled={Boolean(job)}>
                  <option value="xlsx">Excel 工作簿（.xlsx，默认）</option>
                  <option value="csv">CSV 文件（.csv）</option>
                </select>
                <small>主操作默认导出 Excel；如需兼容旧流程，可改选 CSV。</small>
              </label>
              {error && <Alert>{error}</Alert>}
              {job && (
                <div className="export-job" data-export-status={job.status}>
                  <div><span>任务</span><strong className="mono">{job.export_id}</strong></div>
                  <div><span>状态</span><strong>{job.status}</strong></div>
                  <div><span>记录数</span><strong>{job.row_count}</strong></div>
                  <div><span>文件类型</span><strong>{formatLabel(job.format || format)}</strong></div>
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
              {!job && <button className="btn primary icon-text" type="button" onClick={() => void createExport()} disabled={busy}>{busy ? <Loader2 size={15} className="spin" /> : <Download size={15} />} 创建{format === "xlsx" ? " Excel" : " CSV"}导出</button>}
              {job?.status === "completed" && selectedTarget && (
                <a className="btn primary icon-text" href={exportContract.download(job.export_id)} download={downloadFilename(job, selectedTarget)}>
                  <Download size={15} /> 下载{job.format === "csv" ? " CSV" : " Excel"}
                </a>
              )}
            </div>
          </section>
        </div>,
        document.body
      )}
    </>
  );
}
