import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { describe, it } from "node:test";

const privatePage = readFileSync(new URL("../src/pages/MessagesPage.tsx", import.meta.url), "utf8");
const groupPage = readFileSync(new URL("../src/pages/GroupMessagesPage.tsx", import.meta.url), "utf8");
const privateDetail = readFileSync(new URL("../src/pages/MessageDetailPage.tsx", import.meta.url), "utf8");
const groupDetail = readFileSync(new URL("../src/pages/GroupMessageDetailPage.tsx", import.meta.url), "utf8");
const styles = readFileSync(new URL("../src/styles/03-entities-and-actions.css", import.meta.url), "utf8");

describe("message sender metadata columns", () => {
  it("shows sender id, nickname and Username on private messages", () => {
    assert.match(privatePage, /row\.sender_user_id/);
    assert.match(privatePage, />昵称<\/th>/);
    assert.match(privatePage, />Username<\/th>/);
    assert.match(privatePage, /senderDisplayName\(row\.sender\)/);
    assert.match(privatePage, /senderUsername\(row\.sender\)/);
  });

  it("shows the same sender fields on group messages", () => {
    assert.match(groupPage, /row\.SenderUserID/);
    assert.match(groupPage, />昵称<\/th>/);
    assert.match(groupPage, />Username<\/th>/);
    assert.match(groupPage, /senderDisplayName\(row\.sender\)/);
    assert.match(groupPage, /senderUsername\(row\.sender\)/);
  });

  it("adds sender names to both existing detail summaries", () => {
    for (const source of [privateDetail, groupDetail]) {
      assert.match(source, /发送方昵称/);
      assert.match(source, /发送方 Username/);
      assert.match(source, /senderDisplayName\(msg\.sender\)/);
      assert.match(source, /senderUsername\(msg\.sender\)/);
    }
  });

  it("keeps message tables scrollable with non-overlapping minimum widths", () => {
    assert.match(styles, /\.message-record-table \{ min-width: 1080px; \}/);
    assert.match(styles, /\.group-message-record-table \{ min-width: 1320px; \}/);
  });
});
