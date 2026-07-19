import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { describe, it } from "node:test";

const pageSource = readFileSync(new URL("../src/pages/MessagesPage.tsx", import.meta.url), "utf8");
const exportSource = readFileSync(new URL("../src/components/ExportRecordsButton.tsx", import.meta.url), "utf8");

describe("private messages account view", () => {
  it("uses one account picker and automatically loads owner conversations", () => {
    assert.equal((pageSource.match(/<UserPicker/g) ?? []).length, 1);
    assert.match(pageSource, /loadConversations\(row, false\)/);
    assert.match(pageSource, /api\.privateConversations/);
    assert.match(pageSource, /api\.privateMessages/);
  });

  it("keeps conversation rows metadata-only", () => {
    assert.match(pageSource, /last_message_at/);
    assert.match(pageSource, /message_count/);
    assert.doesNotMatch(pageSource, /item\.content|item\.body|item\.media/);
  });

  it("offers owner-wide and single-conversation exports", () => {
    assert.match(pageSource, /conversation_type: "private_owner"/);
    assert.match(pageSource, /conversation_type: "private"/);
    assert.match(exportSource, /conversation_type: "private_owner"/);
  });

  it("handles opaque cursor failures without exposing cursor inputs", () => {
    assert.match(pageSource, /invalid_cursor/);
    assert.match(pageSource, /cursor", conversationCursor/);
    assert.match(pageSource, /cursor", messageCursor/);
    assert.doesNotMatch(pageSource, /placeholder=.*cursor/i);
  });
});
