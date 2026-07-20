import { ChevronRight, DatabaseZap, History, Search, ShieldAlert, Trash2 } from "lucide-react";
import { useRef, useState } from "react";
import { api, errorMessage } from "../api";
import { ActionButton } from "../components/ActionButton";
import { ExportRecordsButton } from "../components/ExportRecordsButton";
import { ChannelPicker } from "../components/EntityPicker";
import { Alert, Badge, EmptyRow, Metric, PageFrame, QueryPanel } from "../components/ui";
import { useI18n } from "../i18n";
import { channelKind, formatUnix, toInt } from "../lib/format";
import { groupMessageIDs, mediaPlaceholder, messageActionContracts, messageRecordText, selectCurrentPage, selectedIDs, senderDisplayName, senderUsername, toggleSelection } from "../messageAdmin";
import type { Navigate } from "../routing";
import type { ChannelRow, GroupMessageListResponse } from "../types";

export function GroupMessagesPage({ navigate }: { navigate: Navigate }) {
  const { t } = useI18n();
  const [channel, setChannel] = useState<ChannelRow | null>(null);
  const [beforeDate, setBeforeDate] = useState("");
  const [beforeID, setBeforeID] = useState("");
  const [limit, setLimit] = useState("100");
  const [maxID, setMaxID] = useState("");
  const [data, setData] = useState<GroupMessageListResponse | null>(null);
  const [selected, setSelected] = useState<Set<number>>(() => new Set());
  const [error, setError] = useState("");
  const selectAllRef = useRef<HTMLInputElement>(null);
  const rows = data?.rows ?? [];
  const pageIDs = groupMessageIDs(rows);
  const selectedList = selectedIDs(selected);
  const allSelected = pageIDs.length > 0 && pageIDs.every((id) => selected.has(id));
  const someSelected = pageIDs.some((id) => selected.has(id)) && !allSelected;
  if (selectAllRef.current) selectAllRef.current.indeterminate = someSelected;

  function clearSelection() { setSelected(new Set()); }
  function updateFilter(setter: (value: string) => void, value: string) { setter(value); clearSelection(); }

  async function load(next = false) {
    setError("");
    clearSelection();
    if (!channel) { setError(t("messages.selectChannel")); return; }
    const params = new URLSearchParams({ channel_id: String(channel.ID), limit });
    if (next && rows.length) {
      const last = rows[rows.length - 1];
      params.set("before_date", String(last.Date));
      params.set("before_id", String(last.ID));
      setBeforeDate(String(last.Date));
      setBeforeID(String(last.ID));
    } else {
      if (beforeDate) params.set("before_date", beforeDate);
      if (beforeID) params.set("before_id", beforeID);
    }
    try { setData(await api.groupMessages(params)); }
    catch (err) { setError(errorMessage(err)); }
  }

  function changeChannel(row: ChannelRow | null) {
    setChannel(row); setBeforeDate(""); setBeforeID(""); setData(null); clearSelection();
  }

  return (
    <PageFrame title={t("messages.groupTitle")} eyebrow={t("messages.groupEyebrow")} actions={<ExportRecordsButton
      disabled={!channel}
      title="导出群聊记录"
      target={() => ({ conversation_type: "channel", channel_id: channel!.ID })}
      scope={() => ({ subject: channel!.Title || `群聊 ${channel!.ID}`, coverage: "当前群聊的聊天记录" })}
    />}>
      {error && <Alert>{error}</Alert>}
      <QueryPanel>
        <div className="message-selector-grid single"><ChannelPicker label={t("messages.channelGroup")} value={channel} onChange={changeChannel} /></div>
        <form className="toolbar message-query" onSubmit={(event) => { event.preventDefault(); void load(false); }}>
          <input value={beforeDate} onChange={(event) => updateFilter(setBeforeDate, event.target.value)} placeholder={t("messages.beforeDatePlaceholder")} />
          <input value={beforeID} onChange={(event) => updateFilter(setBeforeID, event.target.value)} placeholder={t("messages.beforeIDPlaceholder")} />
          <input className="small-input" value={limit} onChange={(event) => updateFilter(setLimit, event.target.value)} placeholder={t("messages.limitPlaceholder")} />
          <button className="btn primary icon-text" type="submit"><Search size={15} /> 加载记录</button>
          {rows.length ? <button className="btn icon-text" type="button" onClick={() => void load(true)}><ChevronRight size={15} /> {t("messages.nextPage")}</button> : null}
        </form>
      </QueryPanel>

      <div className="metric-row">
        <Metric label={t("messages.currentPage")} value={String(rows.length)} />
        <Metric label="已选消息" value={String(selected.size)} tone={selected.size ? "warn" : "neutral"} />
        <Metric label={t("messages.mediaCount")} value={String(rows.filter((row) => Boolean(mediaPlaceholder(row.Media))).length)} />
        <Metric label={t("messages.channelGroup")} value={channel ? `${channel.Title || channelKind(channel, t)} (${channel.ID})` : "-"} />
      </div>

      <section className="selection-toolbar" aria-label="群聊消息批量操作">
        <label className="checkline select-page-check"><input ref={selectAllRef} type="checkbox" checked={allSelected} disabled={!pageIDs.length} onChange={(event) => setSelected((current) => selectCurrentPage(current, pageIDs, event.target.checked))} /> 全选当前页</label>
        <strong data-selected-count>{selected.size ? `已选 ${selected.size} 条` : "尚未选择消息"}</strong>
        <span className="selection-spacer" />
        <span className="contract-chip">群聊批删固定同步撤回</span>
        <ActionButton
          path="" label="删除选中消息" icon={<Trash2 size={15} />} disabled={!channel || selectedList.length === 0}
          previewPath={messageActionContracts.channelMessagesDelete.preview} executePath={messageActionContracts.channelMessagesDelete.execute}
          payload={() => ({ channel_id: channel?.ID ?? 0, message_ids: selectedList, revoke: true })}
          scope={() => ({ title: "本次群聊消息范围", details: [`群 ${channel?.Title || channel?.ID || "-"}`, `选中 ${selectedList.length} 条：${selectedList.join(", ")}`, "语义：频道 PTS + 群更新扇出，不复用私聊删除"] })}
          onDone={() => { clearSelection(); void load(false); }}
        />
      </section>

      <div className="deletion-semantics" aria-label="群聊删除语义说明">
        <div><ShieldAlert size={16} /><strong>群聊同步撤回</strong><span>按频道消息机制更新 PTS 并向群成员扇出删除更新。</span></div>
        <div><History size={16} /><strong>群聊清历史</strong><span>逻辑删除匹配历史并发送群更新，后台留存仍在。</span></div>
        <div className="danger"><DatabaseZap size={16} /><strong>物理彻底删除</strong><span>清理后台整段留存及派生索引，不发送伪装的私聊更新。</span></div>
      </div>

      <div className="operation-row three-columns">
        <div className="operation-box">
          <div className="operation-title"><History size={15} /> 清整段群聊历史（软删除）</div>
          <input value={maxID} onChange={(event) => { setMaxID(event.target.value); clearSelection(); }} placeholder="max_message_id（留空为整段）" />
          <p>始终使用群/频道更新契约；不提供私聊“仅清本侧”。</p>
          <ActionButton
            path="" label="预演群聊清历史" disabled={!channel}
            previewPath={messageActionContracts.channelHistoryDelete.preview} executePath={messageActionContracts.channelHistoryDelete.execute}
            payload={() => ({ channel_id: channel?.ID ?? 0, ...(maxID.trim() ? { max_message_id: toInt(maxID) } : {}) })}
            scope={() => ({ title: "群聊软删除范围", details: [`群 ${channel?.Title || channel?.ID || "-"}`, maxID.trim() ? `截止消息 ${maxID}` : "整段历史", "语义：群聊同步撤回更新"] })}
            onDone={() => void load(false)}
          />
        </div>
        <div className="operation-box high-risk-box">
          <div className="operation-title"><DatabaseZap size={15} /> 彻底删除整段群聊记录</div>
          <p>物理清理消息、频道更新、分发、回复转发、反应、媒体引用和读/搜索索引。</p>
          <ActionButton
            path="" label="高风险：彻底删除" icon={<DatabaseZap size={15} />} disabled={!channel}
            previewPath={messageActionContracts.channelHistoryPurge.preview} executePath={messageActionContracts.channelHistoryPurge.execute}
            payload={() => ({ channel_id: channel?.ID ?? 0 })}
            scope={() => ({ title: "不可恢复的群聊物理删除", details: [`群 ${channel?.Title || "-"}`, `频道 ID ${channel?.ID ?? "-"}`, "范围：整段后台留存"] })}
            dangerNotice="这不是群聊同步撤回或逻辑清历史。执行后数据库留存与相关索引会被物理删除。"
            confirmationText="PURGE CHANNEL HISTORY"
            onDone={() => { clearSelection(); void load(false); }}
          />
        </div>
      </div>

      <div className="table-wrap">
        <table className="data-table message-record-table group-message-record-table">
          <thead><tr><th className="selection-column"><span className="sr-only">选择</span></th><th>{t("common.messageId")}</th><th>{t("common.time")}</th><th>{t("common.sender")}</th><th>昵称</th><th>Username</th><th>From Peer</th><th>PTS</th><th>{t("common.views")}</th><th>{t("common.status")}</th><th>{t("messages.body")}</th><th></th></tr></thead>
          <tbody>
            {rows.map((row) => (
              <tr key={`${row.ChannelID}-${row.ID}`} className={selected.has(row.ID) ? "selected-row" : ""}>
                <td className="selection-column"><input aria-label={`选择群聊消息 ${row.ID}`} type="checkbox" checked={selected.has(row.ID)} onChange={(event) => setSelected((current) => toggleSelection(current, row.ID, event.target.checked))} /></td>
                <td className="mono">{row.ID}</td><td>{formatUnix(row.Date)}</td><td className="mono">{row.SenderUserID}</td><td className="sender-name-cell">{senderDisplayName(row.sender)}</td><td className="sender-username-cell">{senderUsername(row.sender)}</td><td className="mono">{row.FromPeerType}:{row.FromPeerID}</td><td>{row.PTS}</td><td>{row.ViewsCount}</td>
                <td>{row.Deleted ? <Badge tone="danger">{t("common.deleted")}</Badge> : row.Pinned ? <Badge tone="warn">{t("messages.pinned")}</Badge> : <Badge>{t("common.survived")}</Badge>}</td>
                <td className="truncate message-record-content">{messageRecordText(row.Body, row.Media)}</td>
                <td><button className="row-link" onClick={() => navigate(`/messages/groups/detail?channel_id=${row.ChannelID}&msg_id=${row.ID}`)}>{t("common.detail")} <ChevronRight size={14} /></button></td>
              </tr>
            ))}
            {rows.length === 0 && <EmptyRow colSpan={12} />}
          </tbody>
        </table>
      </div>
    </PageFrame>
  );
}
