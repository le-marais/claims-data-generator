"use strict";

// Month arithmetic on "YYYY-MM" strings, the form the API uses. The page loads
// this as a plain script; Node loads it for the tests in tools/ui-tests.

const MONTH_NAMES = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

function monthParts(month) {
  const [year, number] = month.split("-").map(Number);
  return { year, number };
}

function formatMonth(year, number) {
  return `${String(year).padStart(4, "0")}-${String(number).padStart(2, "0")}`;
}

// The month n months after the given one; n may be negative.
function shiftMonth(month, n) {
  const { year, number } = monthParts(month);
  const index = year * 12 + number - 1 + n;
  return formatMonth(Math.floor(index / 12), (index % 12) + 1);
}

// The number of months from a to b, negative when b is earlier than a.
function monthsBetween(a, b) {
  const from = monthParts(a), to = monthParts(b);
  return (to.year - from.year) * 12 + to.number - from.number;
}

// Every month from one to the other, both included, latest first.
function monthList(from, to) {
  return Array.from({ length: Math.max(0, monthsBetween(from, to) + 1) }, (_, i) => shiftMonth(to, -i));
}

// The month's last day, as "YYYY-MM-DD".
function monthEnd(month) {
  const { year, number } = monthParts(month);
  const leap = year % 4 === 0 && (year % 100 !== 0 || year % 400 === 0);
  const days = [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31];
  return `${month}-${days[number - 1]}`;
}

// The month in words, such as "Sep 2026".
function monthName(month) {
  const { year, number } = monthParts(month);
  return `${MONTH_NAMES[number - 1]} ${year}`;
}

if (typeof module !== "undefined") {
  module.exports = { shiftMonth, monthsBetween, monthList, monthEnd, monthName };
}
