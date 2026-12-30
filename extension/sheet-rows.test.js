// Run with: node --test extension/sheet-rows.test.js
// All hours here are made up.
const test = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const vm = require('node:vm');

const context = vm.createContext({ TextEncoder });
const load = (name) => readFileSync(`${__dirname}/${name}.js`, 'utf8');
vm.runInContext(`${load('clock')}; ${load('sheet-rows')}; ${load('xlsx')}; Object.assign(this, { sheetRows, writeDate, zip });`, context);

const ALL = { kinds: true, notes: true, entries: false, projects: true, overtime: true };
const session = (start, end, workedSeconds, more) => ({ start, end, nextDay: false, lunchMinutes: 0, breakMinutes: 0, workedSeconds, project: '', note: '', ...more });
const day = (date, sessions, more) => ({ date, targetSeconds: 8 * 3600, sessions, leave: [], ...more });
const leave = (kind, label, seconds, more) => ({ kind, label, seconds, note: '', ...more });
const rows = (days, options, project, overtime) =>
  JSON.parse(JSON.stringify(context.sheetRows({ days, report: { overtime } }, { ...ALL, ...options }, project)));

test('lines add up to the total, also with seconds', () => {
  const days = Array.from({ length: 20 }, (_, i) => day(`2026-11-${String(i + 1).padStart(2, '0')}`, [session('08:00', '16:30', 8 * 3600 + 47, { lunchMinutes: 30 })]));
  const { lines, totals, inexact } = rows(days);
  assert.equal(totals.worked, Math.floor((20 * (8 * 3600 + 47)) / 60));
  assert.ok(lines.every((line) => line.worked === 480 || line.worked === 481));
  assert.equal(inexact, true);
});

test('time between two entries is a break, unless each has its own line', () => {
  const days = [day('2026-11-02', [session('13:00', '17:00', 4 * 3600), session('08:00', '12:00', 3.75 * 3600, { breakMinutes: 15 })])];
  const { lines: [line], inexact } = rows(days);
  assert.deepEqual([line.start, line.end, line.pause, line.worked, inexact], [480, 1020, 75, 465, false]);
  const { lines } = rows(days, { entries: true });
  assert.deepEqual(lines.map(({ start, pause, worked, first }) => [start, pause, worked, first]), [[480, 15, 225, true], [780, 0, 240, false]]);
});

test('work past midnight ends on the next day', () => {
  const { lines: [line] } = rows([day('2026-11-02', [session('22:00', '06:00', 8 * 3600, { nextDay: true })])]);
  assert.deepEqual([line.start, line.end, line.pause, line.worked], [1320, 1800, 0, 480]);
});

test('private things only show when asked for', () => {
  const days = [
    day('2026-11-02', [session('08:00', '12:00', 4 * 3600, { note: 'secret work' })], { leave: [leave('sick', 'Sick leave', 4 * 3600, { note: 'secret doctor' })] }),
    day('2026-11-03', [], { targetSeconds: 0, holiday: { name: 'Secret festival', kind: 'own', off: 1 } }),
    day('2026-11-04', [], { targetSeconds: 0, holiday: { name: 'Public day', kind: 'public', off: 1 } }),
  ];
  const hidden = JSON.stringify(rows(days, { kinds: false, notes: false }));
  assert.doesNotMatch(hidden, /secret|sick/i);
  assert.match(hidden, /Public day/);
  const shown = JSON.stringify(rows(days));
  for (const text of ['secret work', 'secret doctor', 'Sick leave', 'Secret festival']) assert.ok(shown.includes(text), text);
});

test('a project shows only its own work', () => {
  const days = [
    day('2026-11-02', [session('08:00', '10:00', 7200, { project: 'A' }), session('10:00', '12:00', 7200, { project: 'B' })]),
    day('2026-11-03', [session('08:00', '10:00', 7200, { project: 'B' })], { leave: [leave('sick', 'Sick leave', 3600)] }),
  ];
  const { lines, totals } = rows(days, {}, 'A', { changeSeconds: 0, balanceSeconds: 0, until: '2026-11-03' });
  assert.deepEqual(lines.map(({ date, worked }) => [date, worked]), [['2026-11-02', 120]]);
  assert.deepEqual([totals.worked, totals.allLeave, totals.until], [120, 0, undefined]);
});

test('running work is left out and reported', () => {
  const { lines, running } = rows([day('2026-11-02', [session('08:00', '', 0)])]);
  assert.deepEqual([lines[0].start, running], [undefined, ['2026-11-02']]);
});

test('dates in the ways people write them', () => {
  assert.deepEqual(['day', 'month', 'dots', 'slashes', 'american', 'iso'].map((style) => context.writeDate('2026-03-07', style)),
    ['7 Mar 2026', 'Mar 7, 2026', '07.03.2026', '07/03/2026', '03/07/2026', '2026-03-07']);
});

test('imported and previously saved timesheet settings keep only usable choices', () => {
  const clean = (data) => JSON.parse(JSON.stringify(context.sheetOptions(data)));
  for (const bad of [null, [], 42, 'x', { name: {}, paper: 'legal', date: '__proto__', look: 'dark', employers: null, notes: 'false' },
    { date: ['day'], paper: ['a4'], employers: [], signatures: 1, look: {}, extra: true }]) {
    assert.deepEqual(clean(bad), {});
  }
  const valid = { name: 'Sun', employers: { '': 'Studio', 'project Demo': 'Test' }, paper: 'letter', date: 'dots', look: 'plain', entries: false, notes: true };
  assert.deepEqual(clean(valid), valid);
  assert.deepEqual(clean({ employers: { 'project Demo': false, '': 'Studio', other: 7 }, name: 'Sun' }),
    { name: 'Sun', employers: { '': 'Studio' } });
});
