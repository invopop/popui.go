const assert = require("node:assert/strict");
const { readFileSync } = require("node:fs");
const { test } = require("node:test");
const { runInNewContext } = require("node:vm");

// Loads popui.js against a minimal browser and returns window.popui.
function popui() {
  const window = { addEventListener() {} };
  runInNewContext(readFileSync(`${__dirname}/../assets/popui.js`, "utf8"), {
    window,
    document: { addEventListener() {}, querySelectorAll: () => [], getElementById: () => null },
    CSS: { supports: () => true },
    MutationObserver: class { observe() {} },
    navigator: {},
    Intl,
    Date,
    console,
    setTimeout,
    clearTimeout,
  });
  return window.popui;
}

// The same cases as relativeTimeCases in comment_test.go, so the text
// popui.js writes matches what the server rendered.
const cases = [
  [0, "now"],
  [59, "now"],
  [-30, "now"],
  [60, "1 minute ago"],
  [330, "5 minutes ago"],
  [3600, "1 hour ago"],
  [23 * 3600, "23 hours ago"],
  [24 * 3600, "yesterday"],
  [47 * 3600, "yesterday"],
  [48 * 3600, "2 days ago"],
  [-3 * 3600, "in 3 hours"],
  [-30 * 3600, "tomorrow"],
];

test("formatRelativeTime matches the server's English text", () => {
  const { formatRelativeTime } = popui();
  const now = new Date(2026, 4, 20, 12, 0, 0);
  for (const [ago, want] of cases) {
    assert.equal(formatRelativeTime(new Date(now.getTime() - ago * 1000), now, "en"), want, `${ago}s ago`);
  }
  assert.equal(formatRelativeTime(new Date(2026, 4, 9, 9), now, "en"), "May 9");
  assert.equal(formatRelativeTime(new Date(2025, 2, 16, 9), now, "en"), "Mar 16, 2025");
});

test("formatRelativeTime follows the page's language", () => {
  const { formatRelativeTime } = popui();
  const now = new Date(2026, 4, 20, 12, 0, 0);
  assert.equal(formatRelativeTime(new Date(now.getTime() - 3600 * 1000), now, "es"), "hace 1 hora");
});
