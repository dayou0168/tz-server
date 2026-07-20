import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { describe, it } from "node:test";

const exportSource = readFileSync(new URL("../src/components/ExportRecordsButton.tsx", import.meta.url), "utf8");
const privatePageSource = readFileSync(new URL("../src/pages/MessagesPage.tsx", import.meta.url), "utf8");
const groupPageSource = readFileSync(new URL("../src/pages/GroupMessagesPage.tsx", import.meta.url), "utf8");
const typesSource = readFileSync(new URL("../src/types.ts", import.meta.url), "utf8");

describe("chat record export formats", () => {
  it("makes Excel the primary explicit export format", () => {
    assert.match(exportSource, /useState<ExportFormat>\("xlsx"\)/);
    assert.match(exportSource, /reason: reason\.trim\(\), format/);
    assert.match(exportSource, /导出 Excel/);
    assert.match(exportSource, /value="xlsx">Excel 工作簿（\.xlsx，默认）/);
  });

  it("keeps CSV as a secondary file-type option", () => {
    assert.match(exportSource, /<option value="csv">CSV 文件（\.csv）<\/option>/);
    assert.match(exportSource, /创建\{format === "xlsx" \? " Excel" : " CSV"\}导出/);
    assert.match(typesSource, /export type ExportFormat = "xlsx" \| "csv"/);
  });

  it("uses the task format for download labels and file extensions", () => {
    assert.match(exportSource, /const format = job\.format \|\| "xlsx"/);
    assert.match(exportSource, /download=\{downloadFilename\(job, selectedTarget\)\}/);
    assert.match(exportSource, /job\.format === "csv" \? " CSV" : " Excel"/);
  });

  it("shows human-readable target, coverage, time range and file type", () => {
    assert.match(exportSource, /aria-label="导出范围"/);
    assert.match(exportSource, /<span>对象<\/span>/);
    assert.match(exportSource, /<span>范围<\/span>/);
    assert.match(exportSource, /<span>时间<\/span>/);
    assert.match(exportSource, /<span>文件<\/span>/);
    assert.match(privatePageSource, /该用户与全部对端的私聊记录/);
    assert.match(privatePageSource, /当前指定私聊会话/);
    assert.match(groupPageSource, /当前群聊的聊天记录/);
  });
});
