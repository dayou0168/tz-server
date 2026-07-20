import { ChevronDown, ChevronRight, DatabaseZap, History, Loader2, MessagesSquare, Search, ShieldAlert, Trash2 } from "lucide-react";
import { useRef, useState } from "react";
import { api, APIError, errorMessage } from "../api";
import { ActionButton } from "../components/ActionButton";
import { ExportRecordsButton } from "../components/ExportRecordsButton";
import { UserPicker } from "../components/EntityPicker";
import { Alert, Badge, EmptyRow, Metric, PageFrame, QueryPanel } from "../components/ui";
import { useI18n } from "../i18n";
import { displayName, displayPhone, displayUsername, formatDate, toInt } from "../lib/format";
import {
  mergePrivateConversations,
  mergePrivateMessages,
  messageActionContracts,
  privateRecordIDs,
  selectCurrentPage,
  selectedIDs,
  senderDisplayName,
  senderUsername,
  toggleSelection
} from "../messageAdmin";
import type { Navigate } from "../routing";
import type { AccountRow, PrivateConversationItem, PrivateMessageItem } from "../types";

const conversationPageSize = "50";
const messagePageSize = "100";

function privateReadError(err: unknown): string {
  if (err instanceof APIError && err.code === "invalid_cursor") {
    return "分页游标已失效，请从第一页重新加载。";
  }
  return errorMessage(err);
}

function peerName(item: PrivateConversationItem): string {
  return item.peer.display_name.trim()
    || [item.peer.first_name, item.peer.last_name].filter(Boolean).join(" ").trim()
    || `用户 ${item.peer_user_id}`;
}

export function MessagesPage({ navigate }: { navigate: Navigate }) {
  const { t } = useI18n();
  const [owner, setOwner] = useState<AccountRow | null>(null);
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const [conversations, setConversations] = useState<PrivateConversationItem[]>([]);
  const [conversationCursor, setConversationCursor] = useState("");
  const [conversationHasMore, setConversationHasMore] = useState(false);
  const [conversationBusy, setConversationBusy] = useState(false);
  const [selectedConversation, setSelectedConversation] = useState<PrivateConversationItem | null>(null);
  const [messages, setMessages] = useState<PrivateMessageItem[]>([]);
  const [messageCursor, setMessageCursor] = useState("");
  const [messageHasMore, setMessageHasMore] = useState(false);
  const [messageBusy, setMessageBusy] = useState(false);
  const [deleteRevoke, setDeleteRevoke] = useState(true);
  const [historyMode, setHistoryMode] = useState<"revoke" | "local">("revoke");
  const [maxID, setMaxID] = useState("");
  const [selected, setSelected] = useState<Set<number>>(() => new Set());
  const [error, setError] = useState("");
  const selectAllRef = useRef<HTMLInputElement>(null);
  const conversationRequest = useRef(0);
  const messageRequest = useRef(0);

  const pageIDs = privateRecordIDs(messages);
  const selectedList = selectedIDs(selected);
  const allSelected = pageIDs.length > 0 && pageIDs.every((id) => selected.has(id));
  const someSelected = pageIDs.some((id) => selected.has(id)) && !allSelected;
  if (selectAllRef.current) selectAllRef.current.indeterminate = someSelected;

  function clearSelection() {
    setSelected(new Set());
  }

  function appendRange(params: URLSearchParams) {
    if (from) params.set("from", new Date(from).toISOString());
    if (to) params.set("to", new Date(to).toISOString());
  }

  function clearMessageView(clearConversation: boolean) {
    messageRequest.current += 1;
    if (clearConversation) setSelectedConversation(null);
    setMessages([]);
    setMessageCursor("");
    setMessageHasMore(false);
    setMaxID("");
    clearSelection();
  }

  async function loadConversations(targetOwner: AccountRow, append: boolean) {
    const requestID = ++conversationRequest.current;
    setConversationBusy(true);
    setError("");
    const params = new URLSearchParams({ owner_user_id: String(targetOwner.ID), limit: conversationPageSize });
    appendRange(params);
    if (append && conversationCursor) params.set("cursor", conversationCursor);
    try {
      const result = await api.privateConversations(params);
      if (requestID !== conversationRequest.current) return;
      setConversations((current) => append ? mergePrivateConversations(current, result.items) : result.items);
      setConversationCursor(result.next_cursor || "");
      setConversationHasMore(result.has_more);
    } catch (err) {
      if (requestID !== conversationRequest.current) return;
      setError(privateReadError(err));
      if (err instanceof APIError && err.code === "invalid_cursor") {
        setConversationCursor("");
        setConversationHasMore(false);
      }
    } finally {
      if (requestID === conversationRequest.current) setConversationBusy(false);
    }
  }

  async function loadMessages(targetOwner: AccountRow, conversation: PrivateConversationItem, append: boolean) {
    const requestID = ++messageRequest.current;
    setMessageBusy(true);
    setError("");
    clearSelection();
    const params = new URLSearchParams({
      owner_user_id: String(targetOwner.ID),
      peer_user_id: String(conversation.peer_user_id),
      limit: messagePageSize
    });
    appendRange(params);
    if (append && messageCursor) params.set("cursor", messageCursor);
    try {
      const result = await api.privateMessages(params);
      if (requestID !== messageRequest.current) return;
      setMessages((current) => append ? mergePrivateMessages(current, result.items) : result.items);
      setMessageCursor(result.next_cursor || "");
      setMessageHasMore(result.has_more);
    } catch (err) {
      if (requestID !== messageRequest.current) return;
      setError(privateReadError(err));
      if (err instanceof APIError && err.code === "invalid_cursor") {
        setMessageCursor("");
        setMessageHasMore(false);
      }
    } finally {
      if (requestID === messageRequest.current) setMessageBusy(false);
    }
  }

  function changeOwner(row: AccountRow | null) {
    conversationRequest.current += 1;
    setOwner(row);
    setConversations([]);
    setConversationCursor("");
    setConversationHasMore(false);
    clearMessageView(true);
    setError("");
    if (row) void loadConversations(row, false);
  }

  function chooseConversation(item: PrivateConversationItem) {
    if (!owner) return;
    setSelectedConversation(item);
    clearMessageView(false);
    void loadMessages(owner, item, false);
  }

  function applyRange() {
    if (!owner) return;
    setConversations([]);
    setConversationCursor("");
    setConversationHasMore(false);
    clearMessageView(true);
    void loadConversations(owner, false);
  }

  function refreshCurrentConversation() {
    if (!owner || !selectedConversation) return;
    void loadMessages(owner, selectedConversation, false);
    void loadConversations(owner, false);
  }

  const targetReady = Boolean(owner && selectedConversation);
  const selectedPeerName = selectedConversation ? peerName(selectedConversation) : "";

  return (
    <PageFrame
      title={t("messages.privateTitle")}
      eyebrow="账号视角 / 私聊记录"
      actions={<ExportRecordsButton
        disabled={!owner}
        title="导出该用户全部私聊"
        target={() => ({ conversation_type: "private_owner", owner_user_id: owner!.ID })}
        scope={() => ({
          subject: `${displayName(owner!)}（${displayPhone(owner!.Phone)}）`,
          coverage: "该用户与全部对端的私聊记录"
        })}
      />}
    >
      {error && <Alert>{error}</Alert>}
      <QueryPanel>
        <div className="message-selector-grid single">
          <UserPicker label="选择账号" value={owner} onChange={changeOwner} />
        </div>
        <div className="toolbar private-range-filter">
          <label><span>开始时间（可选）</span><input type="datetime-local" value={from} onChange={(event) => { setFrom(event.target.value); clearSelection(); }} /></label>
          <label><span>结束时间（可选）</span><input type="datetime-local" value={to} onChange={(event) => { setTo(event.target.value); clearSelection(); }} /></label>
          <button className="btn icon-text" type="button" onClick={applyRange} disabled={!owner || conversationBusy}>
            {conversationBusy ? <Loader2 size={15} className="spin" /> : <Search size={15} />} 应用时间范围
          </button>
        </div>
      </QueryPanel>

      {owner && (
        <section className="private-conversation-panel" aria-label="私聊会话列表">
          <div className="private-conversation-head">
            <div>
              <strong>{displayName(owner)} 的私聊会话</strong>
              <span>按最后活跃时间排列，不展示消息正文摘要。</span>
            </div>
            <Badge>{conversations.length} 个已加载会话</Badge>
          </div>
          <div className="private-conversation-list">
            {conversations.map((item) => (
              <button
                key={item.peer_user_id}
                className={`private-conversation-row ${selectedConversation?.peer_user_id === item.peer_user_id ? "selected" : ""}`}
                type="button"
                onClick={() => chooseConversation(item)}
              >
                <MessagesSquare size={17} />
                <div className="private-conversation-identity">
                  <strong>{peerName(item)}</strong>
                  <span>{displayUsername(item.peer.username) || `用户 ID ${item.peer_user_id}`}</span>
                </div>
                <div><span>最后活跃</span><strong>{formatDate(item.last_message_at) || "-"}</strong></div>
                <div><span>消息数量</span><strong>{item.message_count}</strong></div>
                <ChevronRight size={16} />
              </button>
            ))}
            {!conversationBusy && conversations.length === 0 && <div className="private-conversation-empty">该账号在当前时间范围内没有私聊会话。</div>}
          </div>
          {conversationHasMore && (
            <button className="btn icon-text conversation-load-more" type="button" onClick={() => owner && void loadConversations(owner, true)} disabled={conversationBusy}>
              {conversationBusy ? <Loader2 size={15} className="spin" /> : <ChevronDown size={15} />} 加载更多会话
            </button>
          )}
        </section>
      )}

      {owner && selectedConversation && (
        <>
          <section className="selected-conversation-banner">
            <div>
              <span>当前会话</span>
              <strong>{displayName(owner)} ↔ {selectedPeerName}</strong>
              <small>对端用户 ID：{selectedConversation.peer_user_id}</small>
            </div>
            <ExportRecordsButton
              disabled={!targetReady}
              title="导出当前私聊会话"
              target={() => ({ conversation_type: "private", owner_user_id: owner.ID, peer_user_id: selectedConversation.peer_user_id })}
              scope={() => ({
                subject: `${displayName(owner)} 与 ${selectedPeerName}`,
                coverage: "当前指定私聊会话"
              })}
            />
            {messageHasMore && (
              <button className="btn icon-text" type="button" onClick={() => void loadMessages(owner, selectedConversation, true)} disabled={messageBusy}>
                {messageBusy ? <Loader2 size={15} className="spin" /> : <ChevronDown size={15} />} 加载更多消息
              </button>
            )}
          </section>

          <div className="metric-row">
            <Metric label="已加载消息" value={String(messages.length)} />
            <Metric label="已选消息" value={String(selected.size)} tone={selected.size ? "warn" : "neutral"} />
            <Metric label={t("messages.deleted")} value={String(messages.filter((row) => row.deleted).length)} tone="danger" />
            <Metric label="当前对端" value={selectedPeerName} />
          </div>

          <section className="selection-toolbar" aria-label="私聊消息批量操作">
            <label className="checkline select-page-check">
              <input
                ref={selectAllRef}
                type="checkbox"
                checked={allSelected}
                disabled={!pageIDs.length}
                onChange={(event) => setSelected((current) => selectCurrentPage(current, pageIDs, event.target.checked))}
              />
              全选当前已加载消息
            </label>
            <strong data-selected-count>{selected.size ? `已选 ${selected.size} 条` : "尚未选择消息"}</strong>
            <span className="selection-spacer" />
            <label className="checkline"><input type="checkbox" checked={deleteRevoke} onChange={(event) => setDeleteRevoke(event.target.checked)} /> 同步撤回（双方客户端）</label>
            <ActionButton
              path=""
              label="删除选中消息"
              icon={<Trash2 size={15} />}
              disabled={!targetReady || selectedList.length === 0}
              previewPath={messageActionContracts.privateMessagesDelete.preview}
              executePath={messageActionContracts.privateMessagesDelete.execute}
              payload={() => ({ owner_user_id: owner.ID, peer_user_id: selectedConversation.peer_user_id, message_ids: selectedList, revoke: deleteRevoke })}
              scope={() => ({ title: "本次私聊消息范围", details: [`所属账号 ${owner.ID} / 对端 ${selectedConversation.peer_user_id}`, `选中 ${selectedList.length} 条：${selectedList.join(", ")}`, deleteRevoke ? "语义：同步撤回双方客户端" : "语义：仅所属账号侧软删除"] })}
              onDone={refreshCurrentConversation}
            />
          </section>

          <div className="deletion-semantics" aria-label="删除语义说明">
            <div><ShieldAlert size={16} /><strong>同步撤回</strong><span>软删除并向双方客户端发送删除更新，后台留存仍在。</span></div>
            <div><History size={16} /><strong>仅清本侧</strong><span>只清所属账号的会话视图，不代表后台记录消失。</span></div>
            <div className="danger"><DatabaseZap size={16} /><strong>物理彻底删除</strong><span>清除后台留存、索引和派生记录，不可恢复。</span></div>
          </div>

          <div className="operation-row three-columns">
            <div className="operation-box">
              <div className="operation-title"><History size={15} /> 清整段私聊历史（软删除）</div>
              <input value={maxID} onChange={(event) => { setMaxID(event.target.value); clearSelection(); }} placeholder="max_message_id（留空为整段）" />
              <div className="segmented-options" role="radiogroup" aria-label="私聊清历史方式">
                <label><input type="radio" name="private-history-mode" checked={historyMode === "revoke"} onChange={() => setHistoryMode("revoke")} /> 同步撤回</label>
                <label><input type="radio" name="private-history-mode" checked={historyMode === "local"} onChange={() => setHistoryMode("local")} /> 仅清本侧</label>
              </div>
              <ActionButton
                path=""
                label="预演清历史"
                disabled={!targetReady}
                previewPath={messageActionContracts.privateHistoryDelete.preview}
                executePath={messageActionContracts.privateHistoryDelete.execute}
                payload={() => ({ owner_user_id: owner.ID, peer_user_id: selectedConversation.peer_user_id, ...(maxID.trim() ? { max_message_id: toInt(maxID) } : {}), revoke: historyMode === "revoke" })}
                scope={() => ({ title: "私聊软删除范围", details: [`所属账号 ${owner.ID} / 对端 ${selectedConversation.peer_user_id}`, maxID.trim() ? `截止消息 ${maxID}` : "整段历史", historyMode === "revoke" ? "同步撤回双方客户端" : "仅清所属账号侧"] })}
                onDone={refreshCurrentConversation}
              />
            </div>
            <div className="operation-box high-risk-box">
              <div className="operation-title"><DatabaseZap size={15} /> 彻底删除整段私聊记录</div>
              <p>物理清理消息、更新/差分、分发、回复转发、反应、媒体引用和读/搜索索引。</p>
              <ActionButton
                path=""
                label="高风险：彻底删除"
                icon={<DatabaseZap size={15} />}
                disabled={!targetReady}
                previewPath={messageActionContracts.privateHistoryPurge.preview}
                executePath={messageActionContracts.privateHistoryPurge.execute}
                payload={() => ({ owner_user_id: owner.ID, peer_user_id: selectedConversation.peer_user_id })}
                scope={() => ({ title: "不可恢复的私聊物理删除", details: [`所属账号 ${owner.ID}`, `对端账号 ${selectedConversation.peer_user_id}`, "范围：整段后台留存"] })}
                dangerNotice="这不是同步撤回或仅清本侧。执行后数据库留存与相关索引会被物理删除，且不会向客户端伪装成普通软删除。"
                confirmationText="PURGE PRIVATE HISTORY"
                onDone={refreshCurrentConversation}
              />
            </div>
          </div>

          <div className="table-wrap">
            <table className="data-table message-record-table">
              <thead>
                <tr><th className="selection-column"><span className="sr-only">选择</span></th><th>{t("common.messageId")}</th><th>{t("common.time")}</th><th>{t("common.sender")}</th><th>昵称</th><th>Username</th><th>{t("messages.direction")}</th><th>{t("common.status")}</th><th>{t("messages.body")}</th><th></th></tr>
              </thead>
              <tbody>
                {messages.map((row) => (
                  <tr key={`${row.owner_user_id}-${row.message_id}`} className={selected.has(row.message_id) ? "selected-row" : ""}>
                    <td className="selection-column"><input aria-label={`选择消息 ${row.message_id}`} type="checkbox" checked={selected.has(row.message_id)} onChange={(event) => setSelected((current) => toggleSelection(current, row.message_id, event.target.checked))} /></td>
                    <td className="mono">{row.message_id}</td><td>{formatDate(row.sent_at) || "-"}</td><td className="mono">{row.sender_user_id}</td><td className="sender-name-cell">{senderDisplayName(row.sender)}</td><td className="sender-username-cell">{senderUsername(row.sender)}</td><td>{row.outgoing ? t("messages.outgoing") : t("messages.incoming")}</td>
                    <td>{row.deleted ? <Badge tone="danger">{t("common.deleted")}</Badge> : <Badge>{t("common.survived")}</Badge>}</td>
                    <td className="truncate message-record-content">{row.content || "-"}</td>
                    <td><button className="row-link" onClick={() => navigate(`/messages/private/detail?owner_user_id=${row.owner_user_id}&msg_id=${row.message_id}`)}>{t("common.detail")} <ChevronRight size={14} /></button></td>
                  </tr>
                ))}
                {!messageBusy && messages.length === 0 && <EmptyRow colSpan={10} />}
              </tbody>
            </table>
          </div>
        </>
      )}
    </PageFrame>
  );
}
