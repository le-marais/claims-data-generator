"use strict";

// The rows of the "Changes over time" editor. A row is
// {target, factor, from, months_before_end, over_months}, as the API takes it,
// with from always a real "YYYY-MM" month and months_before_end 0. The page
// loads this as a plain script after months.js; Node loads it for the tests in
// tools/ui-tests.

if (typeof module !== "undefined") Object.assign(globalThis, require("./months.js"));

// A section's name in words, such as "Third party injury".
function sectionLabel(name) {
  const text = name.replaceAll("_", " ");
  return text[0].toUpperCase() + text.slice(1);
}

// What a change applies to, in words.
function changeTargetLabel(target) {
  return target === "policies" ? "Policies written" : `${sectionLabel(target)} claims`;
}

// A preset's changes, dated against the period's last month. A start of m
// months before the end is m - 1 months before that month.
function rowsFromPreset(changes, to) {
  return (changes ?? []).map((c) => ({
    target: c.target,
    factor: c.factor,
    from: c.from || shiftMonth(to, 1 - c.months_before_end),
    months_before_end: 0,
    over_months: c.over_months,
  }));
}

// The row the editor adds: a ramp over the last 12 months of the period, or from
// its start when it is shorter. from is "" while it is half typed.
function newRow(from, to) {
  const start = shiftMonth(to, -11);
  const clamped = from && monthsBetween(start, from) > 0 ? from : start;
  return { target: "policies", factor: 1.5, from: clamped, months_before_end: 0, over_months: 12 };
}

// The rows moved by as many months as the period's last month moved.
function shiftRows(rows, oldTo, newTo) {
  const months = monthsBetween(oldTo, newTo);
  return rows.map((r) => ({ ...r, from: shiftMonth(r.from, months) }));
}

// A sentence naming the first row that starts outside the period or overlaps
// another on its target, or "". It follows the server's rules: a change holds
// its start month and the following over_months - 1, and of two that share a
// month the later start is the one at fault. A row with no month yet is left
// to the form's own validation.
function changeProblem(rows, from, to) {
  const name = (i) => `Change ${i + 1} (${changeTargetLabel(rows[i].target)})`;
  for (const [i, r] of rows.entries()) {
    if (r.from && (monthsBetween(from, r.from) < 0 || monthsBetween(r.from, to) < 0)) {
      return `${name(i)} starts ${monthName(r.from)}, outside the period ${monthName(from)} to ${monthName(to)}.`;
    }
  }
  for (const [i, r] of rows.entries()) {
    for (const [j, other] of rows.slice(0, i).entries()) {
      if (!r.from || !other.from || r.target !== other.target) continue;
      const apart = monthsBetween(other.from, r.from); // negative when r starts first
      const first = apart < 0 ? r : other;
      if (Math.abs(apart) < Math.max(first.over_months, 1)) {
        const [late, early] = apart < 0 ? [j, i] : [i, j];
        return `${name(late)} overlaps change ${early + 1}.`;
      }
    }
  }
  return "";
}

if (typeof module !== "undefined") {
  module.exports = { rowsFromPreset, newRow, shiftRows, changeProblem, changeTargetLabel, sectionLabel };
}
