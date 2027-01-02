"use strict";

// What the Projected vs actual tab works out from two projections and the run
// requests behind them. The page loads this as a plain script after changes.js;
// Node loads it for the tests in tools/ui-tests.

if (typeof module !== "undefined") {
  Object.assign(globalThis, require("./months.js"), require("./changes.js"));
}

// A reserve less the actual, as a share of the actual: negative is short. It is
// null when the actual is 0, which floating point can leave a hair away from it.
function errorShare(reserve, actual) {
  return Math.abs(actual) < 0.005 ? null : (reserve - actual) / actual;
}

// A method's error in the last run's projection at the same month. It is null
// when there is none, or it lacks the cover or the method's result.
function previousError(lastProjection, section, methodId) {
  const cover = lastProjection?.covers.find((c) => c.section === section && !c.unavailable);
  const method = cover?.methods.find((m) => m.id === methodId && !m.unavailable);
  return method ? errorShare(method.reserve, cover.actual_reserve) : null;
}

const MAX_CHANGES_LISTED = 6;
const BASIS_LABELS = { accident: "accident month", underwriting: "underwriting month" };
const settingFormat = new Intl.NumberFormat("en-US", { maximumFractionDigits: 20 });

const lowerFirst = (text) => text[0].toLowerCase() + text.slice(1);

// The settings that differ between two run requests, such as
// "seed 1 -> 2": the first six, then a count of the rest. A field only one of
// the runs has is "none" in the other.
function describeChanges(before, after, fieldGroups) {
  const changes = [];
  const compare = (label, show, a, b) => {
    if (a !== b) changes.push(`${label} ${show(a)} -> ${show(b)}`);
  };
  const number = (v) => (v === undefined ? "none" : settingFormat.format(v));
  const period = (r) => `${monthName(r.from)} to ${monthName(r.to)}`;
  const excesses = (r) => r.params.book.excess_choices
    .map((c) => `${number(c.value)} (weight ${number(c.weight)})`).join(", ") || "none";

  compare("preset", String, before.params.name, after.params.name);
  compare("seed", String, before.seed, after.seed);
  compare("period", String, period(before), period(after));
  compare("initial book size", number, before.initial_book_size, after.initial_book_size);
  compare("origin basis", (v) => BASIS_LABELS[v], before.origin_basis, after.origin_basis);
  changes.push(...describeRows(before.params.changes_over_time ?? [], after.params.changes_over_time ?? [],
    monthsBetween(before.to, after.to)));
  for (const group of fieldGroups) {
    for (const [was, is, name] of groupOwners(before.params, after.params, group)) {
      for (const field of group.fields) {
        const label = lowerFirst(field.label);
        compare(name ? `${name} ${label} (${lowerFirst(group.label)})` : label, number,
          fieldValue(was, field), fieldValue(is, field));
      }
    }
  }
  compare("excess choices", String, excesses(before), excesses(after));

  const rest = changes.length - MAX_CHANGES_LISTED;
  return rest > 0 ? [...changes.slice(0, MAX_CHANGES_LISTED), `and ${rest} more`] : changes;
}

// The objects a group's field paths start from, before and after, with the
// section's name in words where the group is shown once per section. Sections
// are matched by name, as another preset may order them differently.
function groupOwners(before, after, group) {
  if (!group.sections) return [[before, after, ""]];
  const sections = (params) => group.sections.reduce((o, k) => o[k], params);
  const was = sections(before), is = sections(after);
  const names = new Set([...is, ...was].map((s) => s.name));
  const named = (list, name) => list.find((s) => s.name === name);
  return [...names].map((name) => [named(was, name), named(is, name), lowerFirst(sectionLabel(name))]);
}

// A field's value, or undefined when its owner is missing or it does not apply
// to the owner's kind of severity.
function fieldValue(owner, field) {
  if (!owner || (field.kind && field.kind !== owner.severity.kind)) return undefined;
  return field.path.reduce((o, k) => o?.[k], owner);
}

const factorText = (v) => `x ${Number.isInteger(v) ? v.toFixed(1) : v}`;
const rampText = (months) => `${months} month${months === 1 ? "" : "s"}`;

function rowText(r) {
  const ramp = r.over_months ? ` over ${rampText(r.over_months)}` : "";
  return `${lowerFirst(changeTargetLabel(r.target))} ${factorText(r.factor)} from ${monthName(r.from)}${ramp}`;
}

// Pairs rows before and after on one target, one pass for each test of
// sameness, and returns the pairs (a row after -> its row before) and the rows
// before that are left.
function pairRows(before, after, passes) {
  const unpaired = [...before];
  const pairs = new Map();
  for (const same of passes) {
    for (const row of after) {
      const i = pairs.has(row) ? -1 : unpaired.findIndex((b) => b.target === row.target && same(b, row));
      if (i >= 0) pairs.set(row, unpaired.splice(i, 1)[0]);
    }
  }
  return { pairs, unpaired };
}

// How the changes over time differ. Rows pair up when they are the same or
// differ only by a start that moved as far as the period's last month did
// (toMoved months), then by target and start month, then by target alone, so a
// changed or moved row reads as one change and not as one removed and another
// added. Identical rows pair first, unless taking the moved ones first leaves
// fewer rows over, as when a repeating pattern moved by its own spacing. A row
// that only moved with the period needs no sentence: the period's change says
// it.
function describeRows(before, after, toMoved) {
  const alike = (b, a) => b.factor === a.factor && b.over_months === a.over_months;
  const movedWithPeriod = (b, a) => alike(b, a) && monthsBetween(b.from, a.from) === toMoved;
  const identical = (b, a) => alike(b, a) && b.from === a.from;
  const left = (passes) => pairRows(before, after, passes).unpaired.length;
  const exact = [identical, movedWithPeriod];
  const shifted = [movedWithPeriod, identical];
  const { pairs, unpaired } = pairRows(before, after,
    [...(left(shifted) < left(exact) ? shifted : exact), (b, a) => b.from === a.from, () => true]);

  const changes = [];
  for (const row of after) {
    const was = pairs.get(row);
    if (!was) {
      changes.push(`added ${rowText(row)}`);
      continue;
    }
    if (movedWithPeriod(was, row)) continue;
    const parts = [];
    if (was.factor !== row.factor) parts.push(`${factorText(was.factor)} -> ${factorText(row.factor)}`);
    if (was.from !== row.from) parts.push(`from ${monthName(was.from)} -> ${monthName(row.from)}`);
    if (was.over_months !== row.over_months) parts.push(`over ${rampText(was.over_months)} -> ${rampText(row.over_months)}`);
    if (!parts.length) continue;
    // The start month tells apart two rows on one target.
    const alone = after.filter((r) => r.target === row.target).length === 1;
    const start = alone || was.from !== row.from ? "" : ` from ${monthName(row.from)}`;
    changes.push(`${lowerFirst(changeTargetLabel(row.target))}${start} ${parts.join(", ")}`);
  }
  return [...changes, ...unpaired.map((r) => `removed ${rowText(r)}`)];
}

if (typeof module !== "undefined") {
  module.exports = { errorShare, previousError, describeChanges };
}
