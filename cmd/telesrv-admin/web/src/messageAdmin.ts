import type { GroupMessageRow, MessageRow, MessageSender, PrivateConversationItem, PrivateMessageItem } from "./types";

export type MessageActionContract = {
  preview: string;
  execute: string;
};

export const messageActionContracts = {
  privateMessagesDelete: {
    preview: "/api/tz/v1/private/messages/delete/preview",
    execute: "/api/tz/v1/private/messages/delete/execute"
  },
  privateHistoryDelete: {
    preview: "/api/tz/v1/private/history/delete/preview",
    execute: "/api/tz/v1/private/history/delete/execute"
  },
  channelMessagesDelete: {
    preview: "/api/tz/v1/channels/messages/delete/preview",
    execute: "/api/tz/v1/channels/messages/delete/execute"
  },
  channelHistoryDelete: {
    preview: "/api/tz/v1/channels/history/delete/preview",
    execute: "/api/tz/v1/channels/history/delete/execute"
  },
  privateHistoryPurge: {
    preview: "/api/tz/v1/private/history/purge/preview",
    execute: "/api/tz/v1/private/history/purge/execute"
  },
  channelHistoryPurge: {
    preview: "/api/tz/v1/channels/history/purge/preview",
    execute: "/api/tz/v1/channels/history/purge/execute"
  }
} satisfies Record<string, MessageActionContract>;

export const exportContract = {
  create: "/api/tz/v1/exports",
  status: (exportID: string) => `/api/tz/v1/exports/${encodeURIComponent(exportID)}`,
  download: (exportID: string) => `/api/tz/v1/exports/${encodeURIComponent(exportID)}/download`
};

export const privateReadContracts = {
  conversations: "/api/tz/v1/private/conversations",
  messages: "/api/tz/v1/private/messages"
} as const;

export function senderDisplayName(sender?: MessageSender | null): string {
  return sender?.display_name?.trim() || "-";
}

export function senderUsername(sender?: MessageSender | null): string {
  const username = sender?.username?.trim() || "";
  if (!username) return "-";
  return username.startsWith("@") ? username : `@${username}`;
}

export function toggleSelection(selected: ReadonlySet<number>, id: number, checked: boolean): Set<number> {
  const next = new Set(selected);
  if (checked) next.add(id);
  else next.delete(id);
  return next;
}

export function selectCurrentPage(selected: ReadonlySet<number>, pageIDs: number[], checked: boolean): Set<number> {
  const next = new Set(selected);
  for (const id of pageIDs) {
    if (checked) next.add(id);
    else next.delete(id);
  }
  return next;
}

export function selectedIDs(selected: ReadonlySet<number>): number[] {
  return [...selected].sort((left, right) => left - right);
}

type JSONRecord = Record<string, unknown>;

function record(value: unknown): JSONRecord | null {
  return value && typeof value === "object" && !Array.isArray(value) ? value as JSONRecord : null;
}

function mediaRecord(raw: string): JSONRecord | null {
  if (!raw.trim() || raw.trim() === "{}" || raw.trim() === "null") return null;
  try {
    const parsed = record(JSON.parse(raw));
    if (!parsed || !String(parsed.kind ?? "").trim()) return null;
    return parsed;
  } catch {
    return null;
  }
}

function documentFileName(media: JSONRecord): string {
  const document = record(media.document);
  if (!document) return "";
  const direct = typeof document.file_name === "string" ? document.file_name : "";
  const attributes = Array.isArray(document.attributes) ? document.attributes : [];
  const fromAttribute = attributes
    .map(record)
    .find((item) => item?.kind === "filename" && typeof item.file_name === "string")?.file_name;
  return typeof fromAttribute === "string" ? fromAttribute : direct;
}

function safeFileName(value: string): string {
  const name = value.split(/[\\/]/).pop()?.replace(/[\r\n\[\]]+/g, " ").trim() ?? "";
  return name.slice(0, 160);
}

export function mediaPlaceholder(raw: string): string {
  const media = mediaRecord(raw);
  if (!media) return "";
  const kind = String(media.kind ?? "").toLowerCase();
  if (kind === "photo") return "[图片]";
  if (kind !== "document") return "[文件名]";

  const document = record(media.document);
  const mimeType = String(document?.mime_type ?? "").toLowerCase();
  const attributes = Array.isArray(document?.attributes) ? document.attributes.map(record).filter(Boolean) as JSONRecord[] : [];
  const isAudio = media.voice === true || mimeType.startsWith("audio/") || attributes.some((item) => item.kind === "audio");
  if (isAudio) return "[音频]";
  const isVideo = media.video === true || media.round === true || mimeType.startsWith("video/") || attributes.some((item) => item.kind === "video");
  if (isVideo) return "[视频]";
  const fileName = safeFileName(documentFileName(media));
  return `[${fileName || "文件名"}]`;
}

export function messageRecordText(body: string, media: string): string {
  const placeholder = mediaPlaceholder(media);
  const text = body.trim();
  if (placeholder && text) return `${placeholder} ${text}`;
  return placeholder || text || "-";
}

export function privateMessageIDs(rows: MessageRow[]): number[] {
  return rows.map((row) => row.BoxID);
}

export function privateRecordIDs(rows: PrivateMessageItem[]): number[] {
  return rows.map((row) => row.message_id);
}

export function mergePrivateConversations(current: PrivateConversationItem[], next: PrivateConversationItem[]): PrivateConversationItem[] {
  const seen = new Set<number>();
  return [...current, ...next].filter((item) => {
    if (seen.has(item.peer_user_id)) return false;
    seen.add(item.peer_user_id);
    return true;
  });
}

export function mergePrivateMessages(current: PrivateMessageItem[], next: PrivateMessageItem[]): PrivateMessageItem[] {
  const seen = new Set<number>();
  return [...current, ...next].filter((item) => {
    if (seen.has(item.message_id)) return false;
    seen.add(item.message_id);
    return true;
  });
}

export function groupMessageIDs(rows: GroupMessageRow[]): number[] {
  return rows.map((row) => row.ID);
}
