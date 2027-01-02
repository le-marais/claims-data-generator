"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");

const { errorShare, previousError, describeChanges } =
  require("../../internal/infrastructure/web/static/projection.js");

test("errorShare is reserve less actual, as a share of the actual", () => {
  for (const [name, reserve, actual, want] of [
    ["short", 75, 100, -0.25],
    ["over", 150, 100, 0.5],
    ["exact", 100, 100, 0],
    ["a negative reserve", -50, 100, -1.5],
    ["nothing left to pay", 10, 0, null],
    ["less than half a cent of rounding", 10, -1e-9, null],
  ]) assert.equal(errorShare(reserve, actual), want, name);
});

const method = (id, reserve, unavailable = "") => ({ id, reserve, unavailable });
const cover = (section, actual, methods, unavailable = "") =>
  ({ section, unavailable, actual_reserve: actual, methods });

test("previousError is the last run's error for the same cover and method", () => {
  const last = {
    covers: [
      cover("", 100, [method("paid_chain_ladder", 80), method("paid_cape_cod", 0, "needs earned premium")]),
      cover("third_party_injury", 50, [method("paid_chain_ladder", 60)]),
      cover("weather", 0, [method("paid_chain_ladder", 5)]),
      cover("own_damage", 0, [], "needs at least one full accident year before the valuation year"),
    ],
  };
  for (const [name, projection, section, id, want] of [
    ["whole book", last, "", "paid_chain_ladder", -0.2],
    ["a section", last, "third_party_injury", "paid_chain_ladder", 0.2],
    ["no last run at this month", null, "", "paid_chain_ladder", null],
    ["nor at all", undefined, "", "paid_chain_ladder", null],
    ["a section it lacks", last, "hail", "paid_chain_ladder", null],
    ["a method with no result", last, "", "paid_cape_cod", null],
    ["a cover with no result", last, "own_damage", "paid_chain_ladder", null],
    ["a zero actual", last, "weather", "paid_chain_ladder", null],
  ]) assert.equal(previousError(projection, section, id), want, name);
});

// A cut of what /api/fields serves: a plain group, one shown once per section,
// and two fields that share a path and apply to one kind of severity each.
const fieldGroups = [
  { label: "Book", fields: [
    { path: ["book", "growth_factor"], label: "Growth factor" },
    { path: ["book", "sum_insured_median"], label: "Sum insured median" },
  ] },
  { label: "Claims", sections: ["claims", "sections"], fields: [
    { path: ["base_frequency"], label: "Base frequency" },
    { path: ["severity", "median"], label: "Severity median", kind: "lognormal" },
    { path: ["severity", "median"], label: "Severity body median", kind: "lognormal_pareto" },
  ] },
];

const surge = { target: "third_party_injury", factor: 2, from: "2025-01", months_before_end: 0, over_months: 12 };
const growth = { target: "policies", factor: 1.5, from: "2024-07", months_before_end: 0, over_months: 6 };

const run = (edit = () => {}) => {
  const r = {
    seed: "1", from: "2017-01", to: "2026-12", initial_book_size: 20000, origin_basis: "accident",
    params: {
      name: "motor-injury-surge",
      book: { growth_factor: 1.03, sum_insured_median: 20000, excess_choices: [{ value: 0, weight: 1 }] },
      claims: { sections: [
        { name: "weather", base_frequency: 0, severity: { kind: "lognormal", median: 900 } },
        { name: "third_party_injury", base_frequency: 0.01, severity: { kind: "lognormal_pareto", median: 5000 } },
      ] },
      changes_over_time: [structuredClone(surge)],
    },
  };
  edit(r);
  return r;
};

test("describeChanges names each setting that differs", () => {
  for (const [name, before, after, want] of [
    ["no change", run(), run(), []],
    ["seed", run(), run((r) => { r.seed = "2"; }), ["seed 1 -> 2"]],
    ["period", run(), run((r) => { r.to = "2026-09"; }),
      ["period Jan 2017 to Dec 2026 -> Jan 2017 to Sep 2026"]],
    ["book size", run(), run((r) => { r.initial_book_size = 25000; }), ["initial book size 20,000 -> 25,000"]],
    ["origin basis", run(), run((r) => { r.origin_basis = "underwriting"; }),
      ["origin basis accident month -> underwriting month"]],
    ["preset", run(), run((r) => { r.params.name = "motor-personal"; }),
      ["preset motor-injury-surge -> motor-personal"]],
    ["form fields", run(), run((r) => {
      r.params.book.growth_factor = 1.1;
      r.params.book.sum_insured_median = 21500.5;
      r.params.claims.sections[1].severity.median = 6000;
    }), ["growth factor 1.03 -> 1.1", "sum insured median 20,000 -> 21,500.5",
      "third party injury severity body median (claims) 5,000 -> 6,000"]],
    ["excess choices", run(), run((r) => { r.params.book.excess_choices[0].value = 100; }),
      ["excess choices 0 (weight 1) -> 100 (weight 1)"]],
    ["an excess added", run(), run((r) => { r.params.book.excess_choices.push({ value: 1000, weight: 0.5 }); }),
      ["excess choices 0 (weight 1) -> 0 (weight 1), 1,000 (weight 0.5)"]],
    ["no excess choices left", run(), run((r) => { r.params.book.excess_choices = []; }),
      ["excess choices 0 (weight 1) -> none"]],
    ["sections in another order", run(), run((r) => { r.params.claims.sections.reverse(); }), []],
    ["another kind of severity", run(), run((r) => { r.params.claims.sections[0].severity.kind = "lognormal_pareto"; }),
      ["weather severity median (claims) 900 -> none", "weather severity body median (claims) none -> 900"]],
    ["a section the last run lacks", run((r) => { r.params.claims.sections.shift(); }), run(),
      ["weather base frequency (claims) none -> 0", "weather severity median (claims) none -> 900"]],
    ["a section this run lacks", run(), run((r) => { r.params.claims.sections.shift(); }),
      ["weather base frequency (claims) 0 -> none", "weather severity median (claims) 900 -> none"]],
  ]) assert.deepEqual(describeChanges(before, after, fieldGroups), want, name);
});

test("describeChanges describes the changes over time", () => {
  const rows = (...list) => run((r) => { r.params.changes_over_time = list; });
  for (const [name, before, after, want] of [
    ["the surge's factor", rows(surge), rows({ ...surge, factor: 2.5 }),
      ["third party injury claims x 2.0 -> x 2.5"]],
    ["start and ramp", rows(surge), rows({ ...surge, from: "2025-03", over_months: 1 }),
      ["third party injury claims from Jan 2025 -> Mar 2025, over 12 months -> 1 month"]],
    ["added", rows(surge), rows(surge, growth), ["added policies written x 1.5 from Jul 2024 over 6 months"]],
    ["removed", rows(surge), rows(), ["removed third party injury claims x 2.0 from Jan 2025 over 12 months"]],
    ["added to a run without a list", rows(), rows({ ...growth, over_months: 0 }),
      ["added policies written x 1.5 from Jul 2024"]],
    ["another order", rows(surge, growth), rows(growth, surge), []],
    ["another target", rows(growth), rows({ ...growth, target: "weather" }),
      ["added weather claims x 1.5 from Jul 2024 over 6 months", "removed policies written x 1.5 from Jul 2024 over 6 months"]],
    ["one of two on a target", rows(growth, { ...growth, factor: 1, from: "2026-01" }),
      rows(growth, { ...growth, factor: 0.5, from: "2026-01" }),
      ["policies written from Jan 2026 x 1.0 -> x 0.5"]],
    ["a row put before another on its target", rows(growth), rows({ ...growth, factor: 3, from: "2020-01" }, growth),
      ["added policies written x 3.0 from Jan 2020 over 6 months"]],
  ]) assert.deepEqual(describeChanges(before, after, fieldGroups), want, name);
});

test("describeChanges leaves out a change that only moved with the period's end", () => {
  const early = { ...growth, factor: 2, from: "2024-01", over_months: 0 };
  const late = { ...growth, factor: 1, from: "2025-01", over_months: 0 };
  const rows = (to, ...list) => run((r) => { r.to = to; r.params.changes_over_time = list; });
  const before = rows("2026-12", early, late);
  const later = "period Jan 2017 to Dec 2026 -> Jan 2017 to Dec 2027";
  const moved = (row, from) => ({ ...row, from });
  for (const [name, after, want] of [
    ["both moved with it, one onto the other's month",
      rows("2027-12", moved(early, "2025-01"), moved(late, "2026-01")), [later]],
    ["both moved back with it", rows("2025-12", moved(early, "2023-01"), moved(late, "2024-01")),
      ["period Jan 2017 to Dec 2026 -> Jan 2017 to Dec 2025"]],
    ["the earlier one also resized",
      rows("2027-12", { ...early, factor: 3, from: "2025-01" }, moved(late, "2026-01")),
      [later, "policies written x 2.0 -> x 3.0, from Jan 2024 -> Jan 2025"]],
    ["the later one also resized",
      rows("2027-12", moved(early, "2025-01"), { ...late, over_months: 6, from: "2026-01" }),
      [later, "policies written from Jan 2025 -> Jan 2026, over 0 months -> 6 months"]],
    ["one moved by another number of months",
      rows("2027-12", moved(early, "2025-01"), moved(late, "2025-07")),
      [later, "policies written from Jan 2025 -> Jul 2025"]],
  ]) assert.deepEqual(describeChanges(before, after, fieldGroups), want, name);
});

test("describeChanges pairs a repeating pattern whether or not it moved with the period", () => {
  const pattern = (...froms) => froms.map((from, i) =>
    ({ ...growth, factor: i % 2 ? 1 : 1.5, from, over_months: 0 }));
  const rows = (to, list) => run((r) => { r.to = to; r.params.changes_over_time = list; });
  const before = rows("2026-12", pattern("2024-01", "2024-07", "2025-01", "2025-07"));
  const later = "period Jan 2017 to Dec 2026 -> Jan 2017 to Dec 2027";
  const earlier = "period Jan 2017 to Dec 2026 -> Jan 2017 to Dec 2025";
  for (const [name, after, want] of [
    ["moved forward by the pattern's spacing",
      rows("2027-12", pattern("2025-01", "2025-07", "2026-01", "2026-07")), [later]],
    ["moved back by it", rows("2025-12", pattern("2023-01", "2023-07", "2024-01", "2024-07")), [earlier]],
    ["stayed put", rows("2027-12", pattern("2024-01", "2024-07", "2025-01", "2025-07")), [later]],
  ]) assert.deepEqual(describeChanges(before, after, fieldGroups), want, name);
});

test("describeChanges lists six, then counts the rest", () => {
  const edits = [
    (r) => { r.params.name = "motor-personal"; },
    (r) => { r.seed = "2"; },
    (r) => { r.from = "2018-01"; },
    (r) => { r.initial_book_size = 1; },
    (r) => { r.params.changes_over_time[0].factor = 3; },
    (r) => { r.params.book.growth_factor = 1; },
    (r) => { r.params.book.sum_insured_median = 1; },
    (r) => { r.params.claims.sections[0].base_frequency = 1; },
  ];
  const changed = (n) => describeChanges(run(), run((r) => edits.slice(0, n).forEach((e) => e(r))), fieldGroups);
  assert.equal(changed(6).length, 6);
  assert.equal(changed(6).at(-1), "growth factor 1.03 -> 1");
  assert.deepEqual(changed(7), [...changed(6), "and 1 more"]);
  assert.equal(changed(8).at(-1), "and 2 more");
});
