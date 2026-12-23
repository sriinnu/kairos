// Run with: node --test extension/away.test.js
// All hours here are made up.
process.env.TZ = 'UTC';
const test = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const vm = require('node:vm');

const context = vm.createContext({});
const code = ['clock.js', 'away.js'].map((name) => readFileSync(`${__dirname}/${name}`, 'utf8')).join('\n');
vm.runInContext(`${code}; Object.assign(this, { recordUse, followSession, awaySuggestions, awayRequest });`, context);
const { recordUse, followSession, awaySuggestions, awayRequest } = context;

// Wednesday 14 January 2026.
const at = (time, day = 14) => Date.parse(`2026-01-${day}T${time}:00Z`);
const away = (from, to, kind = 'locked') => ({ from: at(from), to: at(to), kind });
const days = [8.25, 8.25, 8.25, 8.25, 5.5, 0, 0].map((hours) => ({ hours }));
const working = (breaks = [], start = '2026-01-14T08:10:00Z') => ({
  date: '2026-01-14', targetSeconds: 29700, sessions: [{}], settings: { days }, usualStart: '08:10', projects: [],
  active: { id: 'a', start, today: start.startsWith('2026-01-14'), lunchMinutes: 30, lunchFrom: '2026-01-14T12:00:00Z', breaks },
});
const notStarted = { ...working(), active: null, sessions: [] };
const ask = (status, past, now, more = {}, lunch = undefined) =>
  Array.from(awaySuggestions(status, { past, ...more }, lunch, at(now)), ({ kind, title }) => `${kind}: ${title}`);

test('asks about a break after ten minutes locked, and later when only unused', () => {
  assert.deepEqual(ask(working(), [away('14:10', '14:35')], '14:35'), ['break: Was that a break?']);
  assert.deepEqual(ask(working(), [away('14:10', '14:18')], '14:18'), []);
  assert.deepEqual(ask(working(), [away('14:10', '14:28', 'idle')], '14:28'), []);
  assert.deepEqual(ask(working(), [away('14:10', '14:31', 'idle')], '14:31'), ['break: Was that a break?']);
  assert.deepEqual(ask(working(), [away('14:10', '14:50', 'closed')], '14:50'), []);
});

test('a usual lunch is no question, a long one is asked once', () => {
  assert.deepEqual(ask(working(), [away('12:02', '12:35')], '12:35'), []);
  assert.deepEqual(ask(working(), [away('12:40', '13:12')], '13:12'), []);
  assert.deepEqual(ask(working(), [away('12:00', '13:00')], '13:00'), ['lunch: Was all of that lunch?']);
  assert.deepEqual(ask(working(), [away('12:00', '13:00')], '13:00', {}, 60), []);
  assert.deepEqual(ask(working(), [away('10:00', '10:15'), away('12:00', '12:30'), away('14:00', '14:20')], '15:00').length, 2);
  const lunch = [{ kind: 'lunch', start: '12:00', end: '12:30', minutes: 30 }];
  assert.deepEqual(ask(working(lunch), [away('12:01', '12:30'), away('13:00', '13:20')], '13:20'), ['break: Was that a break?']);
});

test('clocked breaks and answered times are not asked again', () => {
  const clocked = [{ kind: 'break', start: '14:08', end: '14:36', minutes: 28 }];
  assert.deepEqual(ask(working(clocked), [away('14:10', '14:35')], '15:00'), []);
  assert.deepEqual(ask(working([{ kind: 'break', start: '14:08', end: '', minutes: 0 }]), [away('14:10', '14:35')], '14:35'), []);
  const past = [away('14:10', '14:35')];
  assert.deepEqual(ask(working(), past, '15:00', { answered: [away('14:10', '14:35')] }), []);
});

test('time before the session is no break', () => {
  assert.deepEqual(ask(working(), [away('07:00', '08:05'), away('07:30', '08:15')], '09:00'), []);
});

test('a long time away late in the day may be the end', () => {
  const [question] = awaySuggestions(working(), { past: [away('17:05', '20:10')] }, undefined, at('20:10'));
  assert.equal(question.title, 'Did you end work at 17:05?');
  assert.equal(question.other, 'It was a break');
  const request = (answer) => JSON.parse(JSON.stringify(awayRequest(question, answer, working()) ?? null));
  assert.deepEqual(request('yes'), { action: 'stop', id: 'a', at: '17:05', lunchMinutes: -1 });
  assert.deepEqual(request('other'), { action: 'addBreak', id: 'a', break: { kind: 'break', start: '17:05', end: '20:10' } });
  assert.equal(request('no'), null);
});

test('a session left running overnight gets the last use of that day', () => {
  const status = working([], '2026-01-13T08:10:00Z');
  const lunch = { from: at('12:00', 13), to: at('12:40', 13), kind: 'locked' };
  const night = { from: at('17:12', 13), to: at('08:05'), kind: 'closed' };
  const [question, more] = awaySuggestions(status, { past: [lunch, night] }, undefined, at('08:06'));
  assert.equal(question.title, 'Did you end work at 17:12?');
  assert.match(question.message, /Tuesday/);
  assert.equal(more, undefined);
  // Without a long time away, such as on a night shift, there is nothing to suggest.
  assert.equal(awaySuggestions(status, { past: [lunch] }, undefined, at('03:00')).length, 0);
});

test('a forgotten start gets the first use of the day', () => {
  assert.deepEqual(ask(notStarted, [], '08:30', { firstUse: at('08:07') }), ['start: Did you start work at 08:07?']);
  assert.deepEqual(ask(notStarted, [], '08:30', { firstUse: at('05:30') }), []);
  assert.deepEqual(ask({ ...notStarted, targetSeconds: 0 }, [], '08:30', { firstUse: at('08:07') }), []);
  assert.deepEqual(ask(notStarted, [], '08:30', { firstUse: at('08:07'), answered: [away('08:07', '08:07')] }), []);
});

const run = (away, ...events) => events.reduce((state, [use, time, day, options]) => recordUse(state, use, at(time, day), options), away);

test('records locks, idle time, sleep and a closed browser', () => {
  const watched = { seen: at('14:09') };
  const past = (state) => JSON.parse(JSON.stringify(state.past));
  assert.deepEqual(past(run(watched, ['locked', '14:10'], ['active', '14:35'])), [away('14:10', '14:35')]);
  assert.deepEqual(past(run({ seen: at('14:14') }, ['idle', '14:15'], ['locked', '14:20'], ['active', '14:35'])), [away('14:10', '14:35', 'idle')]);
  assert.deepEqual(past(run(watched, ['active', '14:40'])), [away('14:09', '14:40', 'asleep')]);
  assert.deepEqual(past(run(watched, ['locked', '14:40'], ['active', '14:41'])), [away('14:09', '14:41', 'asleep')]);
  assert.deepEqual(past(run(watched, ['active', '14:40', 14, { reopened: true }])), [away('14:09', '14:40', 'closed')]);
  // A quick look in between.
  assert.deepEqual(past(run(watched, ['locked', '14:10'], ['active', '14:20'], ['locked', '14:21'], ['active', '14:35'])), [away('14:10', '14:35')]);
  assert.deepEqual(past(run(watched, ['locked', '14:10'], ['active', '14:12'])), []);
});

test('notices the first use of a day', () => {
  assert.equal(run({}, ['locked', '17:00', 13], ['active', '08:07'], ['locked', '10:00'], ['active', '10:20']).firstUse, at('08:07'));
  assert.equal(run({}, ['active', '08:07', 14, { started: true }]).firstUse, at('08:07'));
  // Turned on in the middle of the day.
  assert.equal(run({}, ['locked', '10:00'], ['active', '10:20']).firstUse, undefined);
});

test('forgets what is older than the session and today', () => {
  const old = { from: at('12:00', 12), to: at('12:30', 12), kind: 'locked' };
  const kept = followSession({ past: [old, away('10:00', '10:20')], asked: [`break ${old.from}`], seen: at('10:20') }, null, at('11:00'));
  assert.equal(kept.past.length, 1);
  assert.equal(kept.asked.length, 0);
  assert.equal(kept.seen, undefined);
});
