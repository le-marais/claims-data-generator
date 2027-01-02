"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");

const { rowsFromPreset, newRow, shiftRows, changeProblem, sectionLabel } =
  require("../../internal/infrastructure/web/static/changes.js");

// The surge demo's row as the preset serves it.
const surge = { target: "third_party_injury", factor: 2.5, from: "", months_before_end: 24, over_months: 12 };

const row = (target, from, over = 0) => ({ target, factor: 2, from, months_before_end: 0, over_months: over });

test("rowsFromPreset gives every row a real from month", () => {
  for (const [name, changes, to, want] of [
    ["surge demo", [surge], "2026-12", ["2025-01"]],
    ["earlier To", [surge], "2026-09", ["2024-10"]],
    ["last month", [{ ...surge, months_before_end: 1 }], "2026-12", ["2026-12"]],
    ["a month of its own", [{ ...surge, from: "2019-03", months_before_end: 0 }], "2026-12", ["2019-03"]],
    ["no changes", [], "2026-12", []],
    ["null, as a preset without changes is served", null, "2026-12", []],
  ]) {
    const rows = rowsFromPreset(changes, to);
    assert.deepEqual(rows.map((r) => r.from), want, name);
    for (const r of rows) assert.equal(r.months_before_end, 0, name);
  }
  assert.deepEqual(rowsFromPreset([surge], "2026-12"),
    [{ target: "third_party_injury", factor: 2.5, from: "2025-01", months_before_end: 0, over_months: 12 }]);
  assert.equal(surge.from, "", "the preset is not altered");
});

test("newRow starts a year before the period ends, or with a shorter period", () => {
  for (const [name, from, to, want] of [
    ["a long period", "2017-01", "2026-12", "2026-01"],
    ["a year", "2026-01", "2026-12", "2026-01"],
    ["a short one", "2026-07", "2026-12", "2026-07"],
    ["From half typed", "", "2026-12", "2026-01"],
  ]) assert.equal(newRow(from, to).from, want, name);
});

test("shiftRows moves every row as far as To moved", () => {
  const rows = [row("policies", "2025-01"), row("third_party_injury", "2024-06")];
  for (const [oldTo, newTo, want] of [
    ["2026-12", "2026-09", ["2024-10", "2024-03"]],
    ["2026-12", "2027-12", ["2026-01", "2025-06"]],
    ["2026-12", "2026-12", ["2025-01", "2024-06"]],
  ]) assert.deepEqual(shiftRows(rows, oldTo, newTo).map((r) => r.from), want, `${oldTo} to ${newTo}`);
  assert.equal(rows[0].from, "2025-01", "the rows passed in are not altered");
});

test("changeProblem names the first row outside the period or overlapping another", () => {
  const injury = "third_party_injury";
  for (const [name, rows, want] of [
    ["no rows", [], ""],
    ["first and last month", [row("policies", "2017-01"), row(injury, "2026-12", 12)], ""],
    ["before From", [row(injury, "2016-12")],
      "Change 1 (Third party injury claims) starts Dec 2016, outside the period Jan 2017 to Dec 2026."],
    ["after To", [row("policies", "2020-01"), row("policies", "2027-01")],
      "Change 2 (Policies written) starts Jan 2027, outside the period Jan 2017 to Dec 2026."],
    ["ramp overlapped", [row("policies", "2020-01", 12), row("policies", "2020-12")],
      "Change 2 (Policies written) overlaps change 1."],
    ["two steps in one month", [row("policies", "2020-01"), row("policies", "2020-01")],
      "Change 2 (Policies written) overlaps change 1."],
    ["the later start is named", [row("policies", "2020-06"), row("policies", "2020-01", 12)],
      "Change 1 (Policies written) overlaps change 2."],
    ["straight after a ramp", [row("policies", "2020-01", 12), row("policies", "2021-01")], ""],
    ["another target", [row("policies", "2020-01", 12), row(injury, "2020-06")], ""],
    ["a row with no month yet", [row("policies", ""), row("policies", "2020-01")], ""],
  ]) assert.equal(changeProblem(rows, "2017-01", "2026-12"), want, name);
});

test("sectionLabel is the section's name in words", () => {
  assert.equal(sectionLabel("third_party_property"), "Third party property");
});
