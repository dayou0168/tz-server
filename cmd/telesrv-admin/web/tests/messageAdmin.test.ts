import assert from "node:assert/strict";
import { describe, it } from "node:test";
import {
  mediaPlaceholder,
  mergePrivateConversations,
  mergePrivateMessages,
  messageActionContracts,
  messageRecordText,
  privateReadContracts,
  privateRecordIDs,
  selectCurrentPage,
  selectedIDs,
  senderDisplayName,
  senderUsername,
  toggleSelection
} from "../src/messageAdmin.ts";

describe("message media placeholders", () => {
  it("uses the four non-download media representations", () => {
    assert.equal(mediaPlaceholder(JSON.stringify({ kind: "photo", photo: { id: 1 } })), "[图片]");
    assert.equal(mediaPlaceholder(JSON.stringify({ kind: "document", voice: true, document: { mime_type: "audio/ogg" } })), "[音频]");
    assert.equal(mediaPlaceholder(JSON.stringify({ kind: "document", video: true, document: { mime_type: "video/mp4" } })), "[视频]");
    assert.equal(mediaPlaceholder(JSON.stringify({ kind: "document", document: { attributes: [{ kind: "filename", file_name: "quarterly.xlsx" }] } })), "[quarterly.xlsx]");
  });

  it("sanitizes file names and keeps captions without exposing media URLs", () => {
    const media = JSON.stringify({
      kind: "document",
      document: {
        mime_type: "application/pdf",
        attributes: [{ kind: "filename", file_name: "../[secret]\nreport.pdf" }],
        object_key: "private/storage/path"
      }
    });
    assert.equal(messageRecordText("审批件", media), "[secret report.pdf] 审批件");
    assert.ok(!messageRecordText("审批件", media).includes("object_key"));
  });

  it("does not invent a media marker for empty or malformed snapshots", () => {
    assert.equal(messageRecordText("hello", "{}"), "hello");
    assert.equal(messageRecordText("", "not-json"), "-");
  });
});

describe("page selection", () => {
  it("selects and clears only the current page", () => {
    let selected = new Set([99]);
    selected = selectCurrentPage(selected, [3, 2, 1], true);
    assert.deepEqual(selectedIDs(selected), [1, 2, 3, 99]);
    selected = selectCurrentPage(selected, [1, 2, 3], false);
    assert.deepEqual(selectedIDs(selected), [99]);
  });

  it("toggles a row without mutating the previous set", () => {
    const previous = new Set([1]);
    const next = toggleSelection(previous, 2, true);
    assert.deepEqual([...previous], [1]);
    assert.deepEqual(selectedIDs(next), [1, 2]);
  });
});

describe("message sender display", () => {
  it("formats a sender name and username without changing the source value", () => {
    const sender = { id: 1001, display_name: "隔离账号", username: "isolated_user" };
    assert.equal(senderDisplayName(sender), "隔离账号");
    assert.equal(senderUsername(sender), "@isolated_user");
    assert.equal(sender.username, "isolated_user");
  });

  it("uses a dash when sender metadata is absent", () => {
    assert.equal(senderDisplayName(null), "-");
    assert.equal(senderUsername(undefined), "-");
    assert.equal(senderUsername({ id: 1002, display_name: "", username: "" }), "-");
  });
});

describe("frozen admin contract adapter", () => {
  it("keeps private and channel preview/execute paths separate", () => {
    assert.equal(messageActionContracts.privateMessagesDelete.preview, "/api/tz/v1/private/messages/delete/preview");
    assert.equal(messageActionContracts.channelMessagesDelete.preview, "/api/tz/v1/channels/messages/delete/preview");
    assert.equal(messageActionContracts.channelMessagesDelete.execute, "/api/tz/v1/channels/messages/delete/execute");
  });

  it("uses independent irreversible purge routes", () => {
    assert.ok(messageActionContracts.privateHistoryPurge.execute.includes("/purge/execute"));
    assert.ok(messageActionContracts.channelHistoryPurge.execute.includes("/purge/execute"));
    assert.ok(!messageActionContracts.privateHistoryPurge.execute.includes("/delete/"));
  });

  it("uses the frozen owner conversation and private message read routes", () => {
    assert.equal(privateReadContracts.conversations, "/api/tz/v1/private/conversations");
    assert.equal(privateReadContracts.messages, "/api/tz/v1/private/messages");
  });
});

describe("owner-view pagination", () => {
  it("appends conversations without duplicating a peer", () => {
    const first = { peer_user_id: 2, peer: { id: 2, username: "two", first_name: "Two", last_name: "", display_name: "Two" }, last_message_at: "2026-07-19T01:00:00Z", message_count: 3 };
    const duplicate = { ...first, message_count: 4 };
    const second = { peer_user_id: 3, peer: { id: 3, username: "three", first_name: "Three", last_name: "", display_name: "Three" }, last_message_at: "2026-07-18T01:00:00Z", message_count: 1 };
    assert.deepEqual(mergePrivateConversations([first], [duplicate, second]).map((item) => item.peer_user_id), [2, 3]);
  });

  it("appends messages without duplicating IDs and exposes selectable IDs", () => {
    const first = { owner_user_id: 1, peer_user_id: 2, message_id: 10, sender_user_id: 1, sent_at: "2026-07-19T01:00:00Z", outgoing: true, deleted: false, content: "[图片]" };
    const second = { ...first, message_id: 9, content: "[音频]" };
    const merged = mergePrivateMessages([first], [first, second]);
    assert.deepEqual(privateRecordIDs(merged), [10, 9]);
  });
});
