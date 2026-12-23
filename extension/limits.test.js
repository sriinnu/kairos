// Run with: node --test extension/limits.test.js
// All hours here are made up.
process.env.TZ = 'UTC';
const test = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const vm = require('node:vm');

let clock;
class FakeDate extends Date {
  constructor(...args) { super(...(args.length ? args : [clock])); }
  static now() { return clock; }
}
const context = vm.createContext({ Date: FakeDate });
const code = ['clock.js', 'limits.js', 'reminders.js'].map((name) => readFileSync(`${__dirname}/${name}`, 'utf8')).join('\n');
vm.runInContext(`${code}; Object.assign(this, { checkLimits, checkReminders });`, context);

const AUSTRIA = { day: 720, week: 3600, rest: 660, breaks: [{ after: 360, minutes: 30, part: 10 }] };
const JAPAN = { day: 480, week: 2400, breaks: [{ after: 360, minutes: 45, part: 1 }, { after: 480, minutes: 60, part: 1 }], overtime: true };

// A Wednesday that began at start, with planned hours and lunch at 12:00.
function working(start, limits, { planned = 8.25, lunch = 30, breaks = [], weekHours = 0, ...more } = {}) {
  const targetSeconds = planned * 3600;
  return {
    date: '2026-01-14', todaySeconds: 0, weekSeconds: weekHours * 3600, goalSeconds: 38.5 * 3600, targetSeconds,
    week: [{ date: '2026-01-14', targetSeconds, workedSeconds: 0, leaveSeconds: 0 }], leave: [], sessions: [{}], balance: { seconds: 0 }, usualStart: '08:00',
    active: {
      id: 'a', start: `2026-01-14T${start}:00Z`, today: true, lunchMinutes: lunch,
      lunchFrom: '2026-01-14T12:00:00Z', breaks, onBreakSince: null,
    },
    limits: { early: 30, place: 'Austria', workedSeconds: 0, pauses: [], restedAt: null, nextStart: '2026-01-15T08:00:00Z', ...limits, ...more },
  };
}
function lines(status, time) {
  clock = Date.parse(`2026-01-14T${time}:00Z`);
  return Array.from(context.checkLimits(status, undefined, clock).hints, ({ line }) => line);
}
const next = (status, time) => {
  lines(status, time);
  return Math.round(context.checkLimits(status, undefined, clock).next);
};

test('a long day is announced half an hour before', () => {
  const status = working('06:00', { ...AUSTRIA, rest: 0 });
  assert.deepEqual(lines(status, '17:59'), []);
  assert.equal(next(status, '17:00'), 60);
  assert.deepEqual(lines(status, '18:00'), ['30 minutes until 12 hours today']);
  assert.deepEqual(lines(status, '18:31'), ['Over 12 hours today']);
});

test('planned hours at the limit bring no hint every day', () => {
  const status = working('08:00', { day: 480, overtime: true }, { planned: 8 });
  assert.deepEqual(lines(status, '16:35'), []);
  assert.deepEqual(lines(status, '16:46'), ['Over 8 hours today']);
  assert.match(context.checkLimits(status, undefined, clock).hints[0].message, /overtime/);
});

test('a break is due before six hours, unless lunch comes in time', () => {
  assert.deepEqual(lines(working('08:00', AUSTRIA), '13:45'), []);
  // No lunch on this day.
  const status = working('08:00', AUSTRIA, { lunch: 0 });
  assert.deepEqual(lines(status, '13:29'), []);
  assert.deepEqual(lines(status, '13:30'), ['Take a break of 30 minutes before 6 hours of work']);
  assert.deepEqual(lines(status, '14:01'), ['A break of 30 minutes is missing today']);
  // A short Friday ends before the break is due.
  assert.deepEqual(lines(working('08:00', AUSTRIA, { lunch: 0, planned: 5.5 }), '13:35'), []);
  assert.deepEqual(lines(working('08:00', AUSTRIA, { lunch: 0, planned: 5.5 }), '13:46'), ['Take a break of 30 minutes before 6 hours of work']);
});

test('short pauses do not count, and nobody hears about a break during one', () => {
  const pause = (start, end, minutes) => ({ kind: 'break', start, end, minutes });
  const breaks = [pause('09:00', '09:05', 5), pause('10:00', '10:20', 20)];
  assert.deepEqual(lines(working('08:00', AUSTRIA, { lunch: 0, breaks }), '14:10'), ['Take a break of 10 minutes before 6 hours of work']);
  const resting = working('08:00', AUSTRIA, { lunch: 0, breaks: [{ kind: 'break', start: '13:50', end: '', minutes: 0 }] });
  resting.active.onBreakSince = '2026-01-14T13:50:00Z';
  assert.deepEqual(lines(resting, '13:55'), []);
});

test('a longer day needs a longer break', () => {
  const status = working('08:00', { ...JAPAN, day: 0, week: 0 }, { lunch: 45, planned: 7.5 });
  assert.deepEqual(lines(status, '16:20'), []);
  assert.deepEqual(lines(status, '16:35'), ['Take a break of 15 minutes before 8 hours of work']);
});

test('earlier entries of the same stretch count', () => {
  const status = working('13:00', { ...AUSTRIA, rest: 0 }, { lunch: 0, workedSeconds: 5 * 3600, pauses: [45] });
  assert.deepEqual(lines(status, '14:30'), []);
  assert.deepEqual(lines(status, '19:30'), ['30 minutes until 12 hours today']);
});

test('says when to stop for enough rest, and when the last one was short', () => {
  const status = working('13:00', AUSTRIA, { lunch: 0, breaks: [{ kind: 'break', start: '17:00', end: '17:30', minutes: 30 }] });
  assert.deepEqual(lines(status, '20:29'), []);
  assert.deepEqual(lines(status, '20:30'), ['Stop by 21:00 for 11 hours of rest']);
  assert.deepEqual(lines(status, '21:05'), ['Less than 11 hours of rest if you start at 08:00']);
  // Nothing is planned tomorrow.
  assert.deepEqual(lines(working('13:00', AUSTRIA, { lunch: 0, breaks: status.active.breaks, nextStart: null }), '21:05'), []);
  assert.deepEqual(lines(working('08:00', AUSTRIA, { restedAt: '2026-01-14T09:30:00Z' }), '08:10'), ['Less than 11 hours since you last stopped']);
  const before = { ...working('08:00', AUSTRIA, { restedAt: '2026-01-14T09:30:00Z', nextStart: '2026-01-14T08:00:00Z' }), active: null };
  assert.deepEqual(lines(before, '07:30'), ['11 hours of rest are over at 09:30']);
});

test('the week is announced an hour before', () => {
  assert.deepEqual(lines(working('08:00', AUSTRIA, { weekHours: 56.9 }), '10:00'), []);
  assert.deepEqual(lines(working('08:00', AUSTRIA, { weekHours: 57 }), '10:00'), ['1 hour until 60 hours this week']);
});

test('is quiet without limits and for a session from another day', () => {
  const forgotten = working('08:00', AUSTRIA);
  forgotten.active.today = false;
  assert.deepEqual(lines(forgotten, '23:00'), []);
  const none = working('08:00', AUSTRIA);
  delete none.limits;
  assert.deepEqual(lines(none, '23:00'), []);
});

test('a hint that was seen makes room for the usual reminders', () => {
  const status = working('08:00', AUSTRIA, { lunch: 0 });
  clock = Date.parse('2026-01-14T16:20:00Z');
  const due = (switches, seen) => context.checkReminders(status, undefined, switches, seen, new FakeDate(clock)).due?.kind;
  assert.equal(due({}, []), 'limit-break');
  assert.equal(due({}, ['limit-break']), 'leave');
  assert.equal(due({ limit: false }, []), 'leave');
});
