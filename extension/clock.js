// Time formats and the live numbers of today, for every page of the extension.
// status is Kairos's answer; chosenLunch is the lunch in minutes that was set by
// hand for the running session (chrome.storage.local "lunch"), or undefined.

const formatHours = (seconds) => {
  const minutes = Math.floor(Math.max(0, seconds) / 60);
  return `${Math.floor(minutes / 60)}:${String(minutes % 60).padStart(2, '0')}`;
};
// A difference, such as +1:15 or −0:30.
const formatDifference = (seconds) => {
  if (Math.abs(seconds) < 60) return '0:00';
  return `${seconds < 0 ? '−' : '+'}${formatHours(Math.abs(seconds))}`;
};
const toMinutes = (time) => Number(time.slice(0, 2)) * 60 + Number(time.slice(3, 5));
const fromMinutes = (minutes) => formatHours((minutes % 1440) * 60).padStart(5, '0');

// Times are kept as 17:30 and shown as 5:30 PM where people write them like that.
let hours12 = false;
function useFormat(format) {
  hours12 = format.hours12;
}
function showTime(time) {
  if (!hours12 || !time) return time;
  const hour = Number(time.slice(0, 2));
  return `${hour % 12 || 12}${time.slice(2)} ${hour < 12 ? 'AM' : 'PM'}`;
}
// Reads 8, 820, 8.20, 17:30, 5:30 pm or 5p as HH:MM, or returns undefined.
function readTime(text) {
  const match = /^(\d{1,2})(?:[:.h ]?(\d{2}))?\s*(?:([ap])\.?\s*(?:m\.?)?)?$/i.exec(text.trim());
  if (!match) return undefined;
  let hours = Number(match[1]);
  const minutes = Number(match[2] ?? 0);
  const half = match[3]?.toLowerCase();
  if (half && (hours < 1 || hours > 12)) return undefined;
  if (half) hours = (hours % 12) + (half === 'p' ? 12 : 0);
  return hours < 24 && minutes < 60 ? `${String(hours).padStart(2, '0')}:${String(minutes).padStart(2, '0')}` : undefined;
}

// Splits the running session into work, lunch and other breaks, in seconds, the
// way Kairos will when it ends. lunchToCome is lunch that is not taken off yet.
// A session from an earlier day was probably forgotten, so it doesn't count
// until it is ended.
function runningTime(status, chosenLunch) {
  const { active } = status;
  if (!active?.today) return { elapsed: 0, worked: 0, lunch: 0, breaks: 0, pause: 0, lunchToCome: 0, untilLunch: 0 };
  const since = (time) => Math.max(0, (Date.now() - Date.parse(time)) / 1000);
  const elapsed = since(active.start);
  const pause = active.onBreakSince ? since(active.onBreakSince) : 0;
  const length = (entry) => (entry.end ? entry.minutes * 60 : pause);
  const total = (kind) => active.breaks
    .filter((entry) => entry.kind === kind)
    .reduce((sum, entry) => sum + length(entry), 0);
  const lunchFrom = (Date.parse(active.lunchFrom) - Date.parse(active.start)) / 1000;
  const lunchLength = (chosenLunch ?? active.lunchMinutes) * 60;
  // A break that is still going on counts as lunch while it is lunchtime.
  const current = active.breaks.at(-1);
  const pauseAtLunch = pause && current.kind === 'break'
    ? Math.max(0, Math.min(elapsed, lunchFrom + lunchLength) - Math.max(elapsed - pause, lunchFrom)) : 0;
  const asLunch = Math.min(pauseAtLunch, Math.max(0, lunchLength - total('lunch')));
  const clockedLunch = total('lunch') + asLunch;
  const breaks = total('break') - asLunch;
  const present = Math.max(0, elapsed - clockedLunch - breaks);
  const lunchLeft = Math.max(0, lunchLength - clockedLunch);
  // The rest of lunch comes off the work after lunchFrom, not off breaks.
  const pausedSince = active.breaks.reduce((sum, entry) => {
    let from = (toMinutes(entry.start) - toMinutes(active.start.slice(11, 16))) * 60;
    if (from < 0) from += 86400;
    return sum + Math.max(0, from + length(entry) - Math.max(from, lunchFrom));
  }, 0);
  const deducted = Math.max(0, Math.min(lunchLeft, elapsed - lunchFrom - pausedSince));
  return {
    elapsed,
    breaks,
    pause,
    worked: present - deducted,
    lunch: clockedLunch + deducted,
    lunchToCome: lunchLeft - deducted,
    untilLunch: Math.max(0, lunchFrom - elapsed),
  };
}

// What is still to work in a week of Kairos's weekPlan, and how much of it falls
// on each day from today on. Days keep their share of the plan, so a short Friday
// stays short. The hours of a day include what was already worked on it.
function restOfWeek(plan, week, today, runningSeconds) {
  const workedOn = (date) => (week.find((day) => day.date === date)?.workedSeconds ?? 0) + (date === today ? runningSeconds : 0);
  const worked = week.reduce((sum, day) => sum + workedOn(day.date), 0);
  const left = Math.max(0, plan.goalSeconds - worked);
  const share = (days) => {
    const total = days.reduce((sum, day) => sum + day.seconds, 0);
    const hours = left + days.reduce((sum, day) => sum + workedOn(day.date), 0);
    return days.map((day) => ({ date: day.date, seconds: (hours * day.seconds) / total }));
  };
  const ahead = plan.days.filter((day) => day.date >= today);
  let days = share(ahead);
  // Today is done when more was worked than its share.
  if (days[0]?.date === today && workedOn(today) >= days[0].seconds) days = share(ahead.slice(1));
  // More than 12 hours a day is no advice, such as in a week that began before Kairos.
  const possible = days.every((day) => day.seconds <= 12 * 3600);
  return { worked, left, days: left < 60 || !possible ? [] : days };
}

// The holiday on a day of a week from Kairos, unless it is worked like any other.
const freeHoliday = (week, date) => {
  const { holiday } = week.find((entry) => entry.date === date) ?? {};
  return holiday?.off ? holiday : undefined;
};

// Whether the planned hours of a day or a week are worked, with leave counted.
const isDone = (worked, leave, planned) => planned > 0 && worked >= 60 && worked + leave >= planned;

// Work on a day of leave gives leave back, vacation first and sick leave last, as
// in the tracker package. Kairos does it for ended sessions, and this for the
// running one. Returns today's leave and what was given back.
const GIVE_BACK = { vacation: 0, time_off: 2, sick: 3 };
function liveLeave(status, runningSeconds) {
  const planned = status.week.find((day) => day.date === status.date).targetSeconds;
  const sum = (list, key) => list.reduce((total, entry) => total + entry[key], 0);
  // Work at the very time of leave, such as a visit to the doctor, counts as work.
  const { active } = status;
  const from = active?.today && runningSeconds > 0 ? toMinutes(active.start.slice(11, 16)) : 1440;
  const now = new Date();
  const until = now.getHours() * 60 + now.getMinutes();
  const today = status.leave.map((entry) => {
    if (!entry.start) return entry;
    const within = (first, last) => Math.max(0, Math.min(last, toMinutes(entry.end)) - Math.max(first, toMinutes(entry.start)));
    let both = within(from, until);
    if (both) for (const pause of active.breaks) both -= within(toMinutes(pause.start), pause.end ? toMinutes(pause.end) : until);
    return both > 0 ? { ...entry, seconds: Math.max(0, entry.seconds - both * 60) } : entry;
  });
  const flexible = today.filter((entry) => !entry.fixed)
    .sort((a, b) => (GIVE_BACK[a.kind] ?? 1) - (GIVE_BACK[b.kind] ?? 1));
  // Overtime begins here, and nothing has to be worked beyond the second.
  const full = Math.max(0, planned - sum(today.filter((entry) => entry.fixed), 'seconds'));
  const needed = Math.max(0, full - sum(flexible, 'bookedSeconds'));
  const room = Math.max(0, full - status.todaySeconds - runningSeconds);
  let left = planned && runningSeconds > 0 ? Math.max(0, sum(flexible, 'seconds') - room) : 0;
  const parts = new Map();
  for (const entry of flexible) {
    const part = Math.min(left, entry.seconds);
    if (part > 0) parts.set(entry.id, part);
    left -= part;
  }
  const leave = today.map((entry) => (parts.has(entry.id) ? { ...entry, seconds: entry.seconds - parts.get(entry.id), fullDay: false } : entry));
  const used = sum(leave, 'seconds');
  return { planned, full, needed, back: sum(status.leave, 'seconds') - used, leave, used, booked: sum(flexible, 'bookedSeconds') };
}

// A week and its plan from Kairos, with the leave that the running session gives back.
function liveWeek(status, week, plan, runningSeconds) {
  const { back, leave } = liveLeave(status, runningSeconds);
  if (back < 60 || !week.some((day) => day.date === status.date)) return { week, plan };
  let counted = 0;
  const off = plan.off.map((entry) => {
    const less = status.leave.reduce((sum, { kind, label, seconds }, i) =>
      (kind === entry.kind && label === entry.label ? sum + seconds - leave[i].seconds : sum), 0);
    counted += less;
    return { ...entry, seconds: entry.seconds - less };
  }).filter((entry) => entry.seconds >= 60);
  return {
    week: week.map((day) => (day.date === status.date ? { ...day, leaveSeconds: day.leaveSeconds - back } : day)),
    plan: { ...plan, off, goalSeconds: plan.goalSeconds + counted },
  };
}

// What today looks like right now: the hours, and what to say about them.
// minutesLeft is how long until the person can leave, while they are working.
// balance is the overtime until yesterday with what is already over today.
function dayState(status, chosenLunch) {
  const { active, todaySeconds, weekSeconds } = status;
  const running = runningTime(status, chosenLunch);
  const { elapsed, worked } = running;
  const today = todaySeconds + worked;
  const week = weekSeconds + worked;
  const nowMinutes = active?.today ? toMinutes(active.start.slice(11, 16)) + elapsed / 60 : undefined;

  // Without leave, needed and full are both the hours of the day.
  const { planned, full, needed, used, booked } = liveLeave(status, worked);
  const over = Math.max(0, today - full);
  const balance = status.balance.seconds + over;

  let note;
  let parts = '';
  let minutesLeft = 0;
  if (active && !active.today) {
    note = 'Enter when you stopped that day.';
  } else if (needed < 60) {
    const holiday = freeHoliday(status.week, status.date);
    note = holiday ? `Free today: ${holiday.name}`
      : !status.leave.length ? 'No hours planned today.'
      : over >= 60 ? `${formatHours(over)} over on a day of leave` : 'You have leave today.';
    if (active && planned && over < 60) parts = 'Hours you work aren\'t taken as leave';
  } else if (today >= needed) {
    note = active ? 'You can leave now' : 'Day done';
    if (over >= 60 || !booked) note += `, ${formatHours(over)} over`;
    else if (active) parts = 'Hours you work longer aren\'t taken as leave';
  } else if (active) {
    const workLeft = needed - today;
    // There is no lunch to add when the day is done before it.
    const lunchToCome = workLeft > running.untilLunch ? running.lunchToCome : 0;
    minutesLeft = (workLeft + lunchToCome) / 60;
    note = `You can leave at ${showTime(fromMinutes(Math.floor(nowMinutes + minutesLeft + 0.01)))}`;
    parts = [
      `${formatHours(needed)} work`,
      running.lunch + lunchToCome >= 60 && `${formatHours(running.lunch + lunchToCome)} lunch`,
      running.breaks >= 60 && `${formatHours(running.breaks)} breaks`,
    ].filter(Boolean).join(' + ');
  } else {
    note = `of ${formatHours(needed)} today`;
  }
  return { running, today, week, nowMinutes, note, parts, minutesLeft, balance, needed, done: isDone(today, used, planned) };
}
