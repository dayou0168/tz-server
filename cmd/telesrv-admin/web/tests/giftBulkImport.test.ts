import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { describe, it } from "node:test";

const pageSource = readFileSync(new URL("../src/pages/GiftsPage.tsx", import.meta.url), "utf8");
const readStoreSource = readFileSync(new URL("../../readstore.go", import.meta.url), "utf8");

describe("official gift bulk import", () => {
  it("keeps the audited validation and confirmation sequence for every gift", () => {
    assert.match(pageSource, /importOfficialGift\(bulkOfficialPayload\(gift, false\)\)/);
    assert.match(pageSource, /importOfficialGift\(bulkOfficialPayload\(gift, true, validation\.command_id\)\)/);
  });

  it("skips imported sources and retains only failed IDs for retry", () => {
    assert.match(pageSource, /importedOfficialIDs\.has\(gift\.source_gift_id\)/);
    assert.match(pageSource, /setBulkSelected\(failed\)/);
    assert.match(pageSource, /row\.OfficialGiftID === gift\.source_gift_id/);
  });

  it("projects the active official source ID from the server catalog", () => {
    assert.match(readStoreSource, /COALESCE\(r\.official_gift_id, 0\)/);
    assert.match(readStoreSource, /OfficialGiftID/);
  });
});
