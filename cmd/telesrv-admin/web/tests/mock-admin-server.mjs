import http from "node:http";

const port = Number(process.env.TZ_ADMIN_MOCK_PORT || 2600);
const previews = new Map();
const requests = [];
let exportJob = null;

const account = (ID, FirstName, LastName, Username) => ({
  ID, Phone: `861380000${ID}`, Username, FirstName, LastName,
  CreatedAt: "2026-07-19T00:00:00Z", UpdatedAt: "2026-07-19T00:00:00Z",
  Frozen: false, Reason: "", Verified: true, PremiumUntil: 0,
  LastActiveAt: "2026-07-19T00:00:00Z", DeviceCount: 1
});

const accounts = [account(1001, "隔离", "账号A", "isolated_a"), account(1002, "隔离", "账号B", "isolated_b")];
const channel = {
  ID: 2001, AccessHash: 10, CreatorUserID: 1001, Title: "隔离验收群", About: "仅用于管理 UI 验收",
  Username: "isolated_acceptance", Broadcast: false, Megagroup: true, Forum: false, Monoforum: false,
  Verified: true, Deleted: false, ParticipantsCount: 2, AdminsCount: 1, KickedCount: 0, BannedCount: 0,
  TopMessageID: 13, PinnedMessageID: 0, PTS: 30, Date: 1784419200,
  CreatedAt: "2026-07-19T00:00:00Z", UpdatedAt: "2026-07-19T00:00:00Z"
};

const photo = JSON.stringify({ kind: "photo", photo: { id: 501, access_hash: 1 } });
const audio = JSON.stringify({ kind: "document", voice: true, document: { id: 502, mime_type: "audio/ogg", object_key: "never-export" } });
const video = JSON.stringify({ kind: "document", video: true, document: { id: 503, mime_type: "video/mp4", object_key: "never-export" } });
const file = JSON.stringify({ kind: "document", document: { id: 504, mime_type: "application/pdf", attributes: [{ kind: "filename", file_name: "验收报告.pdf" }], object_key: "never-export" } });

const privateRows = [
  { OwnerUserID: 1001, BoxID: 41, PrivateMessageID: 401, MessageSenderID: 1001, PeerID: 1002, FromUserID: 1001, Date: 1784419200, Outgoing: true, Body: "图片说明", PTS: 11, Deleted: false, Media: photo },
  { OwnerUserID: 1001, BoxID: 42, PrivateMessageID: 402, MessageSenderID: 1002, PeerID: 1002, FromUserID: 1002, Date: 1784419260, Outgoing: false, Body: "", PTS: 12, Deleted: false, Media: audio },
  { OwnerUserID: 1001, BoxID: 43, PrivateMessageID: 403, MessageSenderID: 1001, PeerID: 1002, FromUserID: 1001, Date: 1784419320, Outgoing: true, Body: "附件", PTS: 13, Deleted: false, Media: file }
];

const privateConversationItems = [
  { peer_user_id: 1002, peer: { id: 1002, username: "isolated_b", first_name: "隔离", last_name: "账号B", display_name: "隔离 账号B" }, last_message_at: "2026-07-19T04:02:00Z", message_count: 3 },
  { peer_user_id: 1003, peer: { id: 1003, username: "isolated_c", first_name: "隔离", last_name: "账号C", display_name: "隔离 账号C" }, last_message_at: "2026-07-18T03:00:00Z", message_count: 1 }
];

const privateMessageItems = [
  { owner_user_id: 1001, peer_user_id: 1002, message_id: 43, sender_user_id: 1001, sender: { id: 1001, display_name: "隔离 账号A", username: "isolated_a" }, sent_at: "2026-07-19T04:02:00Z", outgoing: true, deleted: false, content: "[验收报告.pdf]" },
  { owner_user_id: 1001, peer_user_id: 1002, message_id: 42, sender_user_id: 1002, sender: { id: 1002, display_name: "隔离 账号B", username: "isolated_b" }, sent_at: "2026-07-19T04:01:00Z", outgoing: false, deleted: false, content: "[音频]" },
  { owner_user_id: 1001, peer_user_id: 1002, message_id: 41, sender_user_id: 1001, sender: null, sent_at: "2026-07-19T04:00:00Z", outgoing: true, deleted: false, content: "[图片] 图片说明" }
];

const groupRows = [
  { ChannelID: 2001, ID: 11, SenderUserID: 1001, sender: { id: 1001, display_name: "隔离 账号A", username: "isolated_a" }, FromPeerType: "channel", FromPeerID: 2001, Date: 1784419200, Post: false, Body: "群图片", PTS: 21, Deleted: false, Media: photo, ViewsCount: 2, EditDate: 0, Pinned: false },
  { ChannelID: 2001, ID: 12, SenderUserID: 1002, sender: { id: 1002, display_name: "隔离 账号B", username: "isolated_b" }, FromPeerType: "channel", FromPeerID: 2001, Date: 1784419260, Post: false, Body: "", PTS: 22, Deleted: false, Media: video, ViewsCount: 2, EditDate: 0, Pinned: false },
  { ChannelID: 2001, ID: 13, SenderUserID: 1001, sender: null, FromPeerType: "channel", FromPeerID: 2001, Date: 1784419320, Post: false, Body: "群文件", PTS: 23, Deleted: false, Media: file, ViewsCount: 2, EditDate: 0, Pinned: false }
];

function send(response, status, body, headers = {}) {
  response.writeHead(status, { "Content-Type": "application/json; charset=utf-8", ...headers });
  response.end(typeof body === "string" ? body : JSON.stringify(body));
}

async function readJSON(request) {
  let raw = "";
  for await (const chunk of request) raw += chunk;
  return raw ? JSON.parse(raw) : {};
}

function safeRequestBody(body) {
  const safe = { ...body };
  if (Object.hasOwn(safe, "password")) {
    safe.password_supplied = typeof safe.password === "string";
    safe.password_code_points = typeof safe.password === "string" ? [...safe.password].length : 0;
    delete safe.password;
  }
  if (Object.hasOwn(safe, "confirmation_token")) {
    safe.confirmation_token_supplied = typeof safe.confirmation_token === "string" && safe.confirmation_token.length > 0;
    delete safe.confirmation_token;
  }
  return safe;
}

function commandAction(pathname) {
  return pathname.replace("/api/tz/v1/", "").replaceAll("/", ".");
}

function commandResponse(pathname, body, preview) {
  const action = commandAction(pathname.replace(/\/(preview|execute)$/, ""));
  const ids = body.message_ids ?? [];
  const accountCreate = pathname.includes("/accounts/create/");
  const passwordReset = pathname.includes("/accounts/password/reset/");
  if ((accountCreate || passwordReset) && (typeof body.password !== "string" || [...body.password].length < 8)) {
    return { error: { code: "password_too_short", message: "password must contain at least 8 Unicode code points", retryable: false, details: {} } };
  }
  const affected = accountCreate || passwordReset ? 1 : ids.length || 3;
  if (preview) {
    const token = `mock-token-${body.command_id}`;
    previews.set(body.command_id, { token, path: pathname.replace(/\/preview$/, "/execute"), body });
    return {
      command_id: body.command_id, action, status: "previewed", already_executed: false, dry_run: true,
      affected, message: `隔离预演：将影响 ${affected} 条记录`, confirmation_token: token,
      confirmation_expires_at: new Date(Date.now() + 10 * 60 * 1000).toISOString(),
      details: accountCreate
        ? { phone: body.phone, first_name: body.first_name, last_name: body.last_name, username: body.username, login_allowed: true, registration_mode: "precreated_only" }
        : passwordReset
          ? { user_id: body.user_id, password_changed_at: null, sessions_revoked: false }
          : { target: body.channel_id ? `channel:${body.channel_id}` : `private:${body.owner_user_id}:${body.peer_user_id}`, message_ids: ids, update_scope: body.channel_id ? "channel_pts_fanout" : body.revoke ? "both_participants" : "owner_only" }
    };
  }
  const stored = previews.get(body.command_id);
  if (!stored || stored.token !== body.confirmation_token || stored.path !== pathname) {
    return { error: { code: "confirmation_stale", message: "preview no longer matches current data", retryable: true, details: {} } };
  }
  if (pathname.includes("/purge/") && body.confirm_text !== (pathname.includes("/channels/") ? "PURGE CHANNEL HISTORY" : "PURGE PRIVATE HISTORY")) {
    return { error: { code: "confirmation_invalid", message: "high-risk phrase mismatch", retryable: false, details: {} } };
  }
  return {
    command_id: body.command_id, action, status: "completed", already_executed: false, dry_run: false, affected,
    message: accountCreate ? "隔离内部账号创建完成" : passwordReset ? "隔离账号密码重置完成" : `隔离执行完成：${affected} 条`,
    details: accountCreate
      ? { user_id: 3001, phone: body.phone, first_name: body.first_name, last_name: body.last_name, username: body.username, login_allowed: true, registration_mode: "precreated_only" }
      : passwordReset
        ? { user_id: body.user_id, password_changed_at: new Date().toISOString(), sessions_revoked: false }
        : { isolated_fixture: true }
  };
}

const server = http.createServer(async (request, response) => {
  const url = new URL(request.url, `http://127.0.0.1:${port}`);
  const requestLog = { method: request.method, path: url.pathname, search: url.search };
  requests.push(requestLog);
  if (url.pathname === "/api/session") return send(response, 200, { actor: "isolated-ui-tester" });
  if (url.pathname === "/api/tz/v1/registration-policy") return send(response, 200, { mode: "precreated_only", free_registration: false, precreated_accounts_can_login: true });
  if (url.pathname === "/api/accounts") return send(response, 200, { query: url.searchParams.get("query") || "", limit: 20, rows: accounts, has_more: false, next_before_id: 0, next_before_active_us: 0, listing: true });
  if (url.pathname === "/api/accounts/1001") return send(response, 200, {
    Account: accounts[0], About: "隔离账号详情", LastSeenAt: 1784419200, Verified: true, Support: false, Bot: false,
    StarsBalance: 1000, StarsGranted: true,
    Restriction: { Frozen: false, Since: null, Until: null, AppealURL: "", Reason: "", Actor: "", CommandID: "", UpdatedAt: "2026-07-19T00:00:00Z" },
    HasRestriction: false, Authorizations: [], AuditLogs: []
  });
  if (url.pathname === "/api/channels") return send(response, 200, { query: url.searchParams.get("query") || "", limit: 20, rows: [channel], has_more: false, next_before_id: 0, next_before_updated_us: 0, listing: true });
  if (url.pathname === "/api/messages") return send(response, 200, { owner_user_id: 1001, peer_id: 1002, before_date: 0, before_id: 0, limit: 100, rows: url.searchParams.has("before_id") ? [privateRows[2]] : privateRows });
  if (url.pathname === "/api/tz/v1/private/conversations" && request.method === "GET") {
    const cursor = url.searchParams.get("cursor") || "";
    if (cursor && cursor !== "conversation-cursor-2") return send(response, 400, { error: { code: "invalid_cursor", message: "cursor is invalid", retryable: false, details: {} } });
    return send(response, 200, {
      owner_user_id: Number(url.searchParams.get("owner_user_id")), snapshot_box_id: 43,
      items: cursor ? [privateConversationItems[1]] : [privateConversationItems[0]],
      has_more: !cursor, next_cursor: cursor ? "" : "conversation-cursor-2"
    });
  }
  if (url.pathname === "/api/tz/v1/private/messages" && request.method === "GET") {
    const cursor = url.searchParams.get("cursor") || "";
    if (cursor && cursor !== "message-cursor-2") return send(response, 400, { error: { code: "invalid_cursor", message: "cursor is invalid", retryable: false, details: {} } });
    const peerUserID = Number(url.searchParams.get("peer_user_id"));
    const items = peerUserID === 1002
      ? cursor ? [privateMessageItems[2]] : privateMessageItems.slice(0, 2)
      : [{ owner_user_id: 1001, peer_user_id: peerUserID, message_id: 31, sender_user_id: peerUserID, sender: null, sent_at: "2026-07-18T03:00:00Z", outgoing: false, deleted: false, content: "[视频]" }];
    return send(response, 200, {
      owner_user_id: Number(url.searchParams.get("owner_user_id")), peer_user_id: peerUserID,
      items, has_more: peerUserID === 1002 && !cursor, next_cursor: peerUserID === 1002 && !cursor ? "message-cursor-2" : ""
    });
  }
  if (url.pathname === "/api/messages/groups") return send(response, 200, { channel_id: 2001, before_date: 0, before_id: 0, limit: 100, rows: url.searchParams.has("before_id") ? [groupRows[2]] : groupRows });
  if (url.pathname === "/api/test/requests") return send(response, 200, requests);

  if (url.pathname === "/api/tz/v1/exports" && request.method === "POST") {
    const body = await readJSON(request);
    requestLog.body = safeRequestBody(body);
    exportJob = { export_id: "exp-isolated-1", status: "completed", conversation_type: body.conversation_type, format: body.format || "xlsx", row_count: 3, created_at: new Date().toISOString(), completed_at: new Date().toISOString(), expires_at: new Date(Date.now() + 86_400_000).toISOString(), download_url: null, error_code: null };
    return send(response, 202, exportJob);
  }
  if (url.pathname === "/api/tz/v1/exports/exp-isolated-1") return send(response, 200, exportJob || { export_id: "exp-isolated-1", status: "completed", conversation_type: "private", format: "xlsx", row_count: 3, created_at: new Date().toISOString(), completed_at: new Date().toISOString(), expires_at: new Date(Date.now() + 86_400_000).toISOString(), download_url: null, error_code: null });
  if (url.pathname === "/api/tz/v1/exports/exp-isolated-1/download") {
    const format = exportJob?.format || "xlsx";
    const headers = format === "xlsx"
      ? { "Content-Type": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "Content-Disposition": "attachment; filename=isolated.xlsx" }
      : { "Content-Type": "text/csv; charset=utf-8", "Content-Disposition": "attachment; filename=isolated.csv" };
    const body = format === "xlsx" ? "mock-xlsx-workbook" : "id,content\n41,[图片] 图片说明\n42,[音频]\n43,[验收报告.pdf]\n";
    return send(response, 200, body, headers);
  }

  if (url.pathname.startsWith("/api/tz/v1/") && request.method === "POST") {
    const body = await readJSON(request);
    requestLog.body = safeRequestBody(body);
    const preview = url.pathname.endsWith("/preview");
    const result = commandResponse(url.pathname, body, preview);
    return send(response, result.error?.code === "password_too_short" ? 422 : result.error ? 409 : 200, result);
  }
  send(response, 404, { error: "mock route not found" });
});

server.listen(port, "127.0.0.1", () => process.stdout.write(`TZ_ADMIN_MOCK_READY http://127.0.0.1:${port}\n`));
