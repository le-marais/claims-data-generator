"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");

const { shiftMonth, monthsBetween, monthList, monthEnd, monthName } =
  require("../../internal/infrastructure/web/static/months.js");

test("shiftMonth moves by whole months", () => {
  for (const [month, n, want] of [
    ["2025-01", -1, "2024-12"],
    ["2024-12", 1, "2025-01"],
    ["2026-03", 0, "2026-03"],
    ["2026-03", 12, "2027-03"],
    ["2026-03", -27, "2023-12"],
    ["0099-12", 1, "0100-01"],
  ]) assert.equal(shiftMonth(month, n), want, `${month} ${n}`);
});

test("monthsBetween counts from the first month to the second", () => {
  for (const [a, b, want] of [
    ["2026-03", "2026-03", 0],
    ["2024-12", "2025-01", 1],
    ["2025-01", "2024-12", -1],
    ["2017-01", "2026-12", 119],
  ]) assert.equal(monthsBetween(a, b), want, `${a} to ${b}`);
});

test("monthList holds both ends, latest first", () => {
  for (const [from, to, want] of [
    ["2026-03", "2026-03", ["2026-03"]],
    ["2024-11", "2025-02", ["2025-02", "2025-01", "2024-12", "2024-11"]],
    ["2025-02", "2025-01", []],
  ]) assert.deepEqual(monthList(from, to), want, `${from} to ${to}`);
});

test("monthEnd is the month's last day", () => {
  for (const [month, want] of [
    ["2026-02", "2026-02-28"],
    ["2024-02", "2024-02-29"],
    ["2000-02", "2000-02-29"],
    ["2100-02", "2100-02-28"],
    ["2026-09", "2026-09-30"],
    ["2026-12", "2026-12-31"],
  ]) assert.equal(monthEnd(month), want, month);
});

test("monthName is the short month and the year", () => {
  for (const [month, want] of [
    ["2026-09", "Sep 2026"],
    ["2025-01", "Jan 2025"],
    ["2024-12", "Dec 2024"],
  ]) assert.equal(monthName(month), want, month);
});
