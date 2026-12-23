// Remembers when nobody used the computer, and turns that into questions about a
// forgotten start, break or end. Nothing here changes hours: background.js asks,
// and Kairos only gets what the person clicks.
//
// It is kept in chrome.storage.local "away", on this computer only:
//   seen      when the computer was last known to be in use, while a session runs
//   open      the time away that is still going on: { from, kind }
//   past      times away since the session began: { from, to, kind }
//   firstUse  when the computer was first used today
//   answered  times the person said something about: { from, to }
//   asked     keys of the questions that already popped up
// Times are in milliseconds. A kind is locked, idle, asleep or closed (the browser).

const MINUTE = 60000;
const HOUR = 60 * MINUTE;
// Without mouse or keyboard for this long, the browser reports idle.
const IDLE_AFTER = 5 * MINUTE;
// While a session runs, "seen" is renewed every minute. A longer gap means that
// the computer slept or the browser was closed.
const GAP = 3 * MINUTE;
// Reading on paper or a call looks the same as idle, so that takes longer to ask.
const ASK_AFTER = { locked: 10 * MINUTE, asleep: 10 * MINUTE, idle: 20 * MINUTE };

const clockTime = (time) => fromMinutes(new Date(time).getHours() * 60 + new Date(time).getMinutes());
// A day begins at four, so that working past midnight isn't a new day.
function dayStart(now) {
  const start = new Date(now);
  if (start.getHours() < 4) start.setDate(start.getDate() - 1);
  return start.setHours(4, 0, 0, 0);
}

// Returns "away" after the browser reported the state active, idle or locked.
// started is set when the browser has just been opened, and reopened when it was
// closed since the last report.
function recordUse(away, state, now, { started = false, reopened = false } = {}) {
  const next = { ...away, past: [...(away.past ?? [])] };
  if (!next.open && next.seen && now - next.seen > GAP) {
    next.open = { from: next.seen, kind: reopened ? 'closed' : 'asleep' };
  }
  if (state !== 'active') {
    next.open ??= { from: state === 'idle' ? now - IDLE_AFTER : now, kind: state };
    return next;
  }
  const today = dayStart(now);
  if (!(next.firstUse >= today) && (next.open ? next.open.from < today : started)) next.firstUse = now;
  if (next.open && now - next.open.from >= 5 * MINUTE) {
    // A quick look at the screen doesn't end the time away.
    const last = next.past.at(-1);
    if (last?.kind === next.open.kind && next.open.from - last.to < 2 * MINUTE) next.past[next.past.length - 1] = { ...last, to: now };
    else next.past.push({ ...next.open, to: now });
  }
  delete next.open;
  if (next.seen) next.seen = now;
  return next;
}

// Starts or stops watching with the session, and forgets what is no longer needed.
function followSession(away, active, now) {
  const next = { ...away };
  if (!active) delete next.seen;
  else if (!next.open) next.seen ??= now;
  const since = Math.min(dayStart(now), active ? Date.parse(active.start) : Infinity);
  next.past = (away.past ?? []).filter(({ to }) => to > since);
  next.answered = (away.answered ?? []).filter(({ to }) => to > since);
  next.asked = (away.asked ?? []).filter((key) => Number(key.split(' ')[1]) > since);
  if (!(next.firstUse >= dayStart(now))) delete next.firstUse;
  return next;
}

// The parts of a time that none of the others cover.
function without(time, others) {
  return others.reduce((parts, other) => parts.flatMap((part) => {
    if (other.to <= part.from || other.from >= part.to) return [part];
    return [{ ...part, to: other.from }, { ...part, from: other.to }].filter(({ from, to }) => to > from);
  }), [time]);
}

const describeAway = ({ kind, from, to }) => `${{
  locked: 'Your computer was locked',
  asleep: 'Your computer was asleep',
  idle: 'Your computer wasn\'t used',
  closed: 'Your browser was closed',
}[kind]} from ${showTime(clockTime(from))} to ${showTime(clockTime(to))}.`;

// Returns the open questions, oldest first. yes, other and no are the answers, as
// texts for the buttons; other is only there for a possible end today.
function awaySuggestions(status, away, chosenLunch, now = Date.now()) {
  if (!away) return [];
  const { active } = status;
  const answered = away.answered ?? [];
  const question = (kind, time, title, message, yes, no = 'I was working', other) =>
    ({ key: `${kind} ${time.from}`, kind, from: time.from, to: time.to, title, message, yes, no, other });

  if (!active) {
    const { firstUse } = away;
    if (!status.targetSeconds || status.sessions.length || !(firstUse >= dayStart(now)) || now - firstUse < 10 * MINUTE) return [];
    if (answered.some(({ from }) => from === firstUse)) return [];
    // Long before the usual time it was probably not for work.
    const early = toMinutes(status.usualStart) - toMinutes(clockTime(firstUse));
    if (early > 90 || early < -240) return [];
    const at = showTime(clockTime(firstUse));
    return [question('start', { from: firstUse, to: firstUse }, `Did you start work at ${at}?`,
      'That is when this computer was first used today.', `Start at ${at}`, 'No')];
  }

  const start = Date.parse(active.start);
  const planned = status.settings.days[(new Date(start).getDay() + 6) % 7].hours || 8;
  // A long time away after most of the day's hours is rather the end than a break.
  const maybeEnd = ({ from, to }) => to - from >= 1.5 * HOUR && from - start >= 0.75 * planned * HOUR;
  const past = (away.past ?? []).filter(({ to }) => to > start).map((time) => ({ ...time, from: Math.max(time.from, start) }));

  if (!active.today) {
    // Kairos takes an end time as the first one after the start.
    const times = past.flatMap((time) => without(time, answered)).filter(({ from }) => from > start && from < start + 24 * HOUR);
    const end = times.find(maybeEnd) ?? times.find(({ from, to }) => to - from >= 4 * HOUR);
    if (!end) return [];
    const at = showTime(clockTime(end.from));
    const weekday = new Date(end.from).toLocaleDateString('en-GB', { weekday: 'long' });
    return [question('end', end, `Did you end work at ${at}?`,
      `On ${weekday} your computer was in use until ${at}. Kairos has been running since then.`, `End at ${at}`)];
  }

  const at = (time) => new Date(start).setHours(0, toMinutes(time), 0, 0);
  const breaks = active.breaks.map((pause) => ({ from: at(pause.start), to: pause.end ? at(pause.end) : now }));
  const times = past.flatMap((time) => without(time, [...breaks, ...answered]));

  // The usual lunch comes off anyway. The time away that fits it best was lunch,
  // and only matters if it was longer.
  const clocked = active.breaks.filter(({ kind, end }) => kind === 'lunch' && end).reduce((sum, { minutes }) => sum + minutes, 0);
  const owed = ((chosenLunch ?? active.lunchMinutes) - clocked) * MINUTE;
  const lunchFrom = Date.parse(active.lunchFrom);
  const overlap = ({ from, to }, first, last) => Math.min(to, last) - Math.max(from, first);
  const lunch = owed > 0 ? times
    .filter((time) => time.kind !== 'closed' && !maybeEnd(time) && overlap(time, lunchFrom - HOUR, lunchFrom + owed + HOUR) > 0)
    .sort((a, b) => Math.max(0, overlap(b, lunchFrom, lunchFrom + owed)) - Math.max(0, overlap(a, lunchFrom, lunchFrom + owed))
      || (b.to - b.from) - (a.to - a.from))[0] : undefined;

  return times.flatMap((time) => {
    const message = describeAway(time);
    const length = time.to - time.from;
    if (maybeEnd(time)) {
      const end = showTime(clockTime(time.from));
      return [question('end', time, `Did you end work at ${end}?`, message, `End at ${end}`, undefined, 'It was a break')];
    }
    if (!(length >= ASK_AFTER[time.kind])) return [];
    if (time !== lunch) return [question('break', time, 'Was that a break?', message, 'Yes, a break')];
    if (length - owed < 10 * MINUTE) return [];
    return [question('lunch', time, 'Was all of that lunch?',
      `${message} Kairos takes off ${Math.round(owed / MINUTE)} min.`, 'Yes, all lunch')];
  });
}

// What to send to Kairos for an answer: yes, other or no. Nothing for no.
function awayRequest({ kind, from, to }, answer, status, chosenLunch) {
  if (answer === 'no') return undefined;
  if (kind === 'start') return { action: 'start', at: clockTime(from), project: status.projects[0] ?? '' };
  const { id } = status.active;
  if (kind === 'end' && answer === 'yes') return { action: 'stop', id, at: clockTime(from), lunchMinutes: chosenLunch ?? -1 };
  return { action: 'addBreak', id, break: { kind: kind === 'lunch' ? 'lunch' : 'break', start: clockTime(from), end: clockTime(to) } };
}
