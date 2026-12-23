// Decides when to remind the person. background.js shows the reminders; the
// switches are on the Settings tab, in chrome.storage.local "reminders".

const REMINDERS = { leave: true, start: true, end: true, limit: true, away: true };
// How long after the usual start, and after the end of the planned hours.
const LATE_START = 15;
const LATE_END = 60;

// Hints about work time limits come first. They can apply for hours, so one that
// was seen today makes room for the others. applies lists those kinds.
function checkReminders(status, chosenLunch, switches, seen = [], now = new Date()) {
  const usual = checkUsual(status, chosenLunch, switches, now);
  if (!{ ...REMINDERS, ...switches }.limit) return usual;
  const { hints, next } = checkLimits(status, chosenLunch, now.getTime());
  const applies = status.active ? hints.map((hint) => hint.kind) : [];
  const due = status.active && hints.find((hint) => !seen.includes(hint.kind));
  // Two at once would be too much, so the other one waits a minute.
  const soonest = Math.min(next ?? Infinity, usual.next ?? Infinity, due && usual.due ? 1 : Infinity);
  return { due: due || usual.due, next: soonest < Infinity ? soonest : undefined, applies };
}

// Returns the reminder that is due now, or undefined, and in how many minutes
// something may be due next.
function checkUsual(status, chosenLunch, switches, now) {
  const wanted = { ...REMINDERS, ...switches };
  const { active, sessions } = status;
  const minutes = now.getHours() * 60 + now.getMinutes() + now.getSeconds() / 60;

  if (active && !active.today) {
    return { due: wanted.end && {
      kind: 'end',
      title: 'Did you forget to end work?',
      message: `Kairos has been running since ${active.start.slice(0, 10)}, ${showTime(active.start.slice(11, 16))}. Enter when you stopped.`,
    } };
  }
  if (active) {
    // Nobody wants to hear about leaving on a break, or on a day without a plan.
    const { today, needed, minutesLeft } = dayState(status, chosenLunch);
    if (needed < 60 || active.onBreakSince) return {};
    if (minutesLeft > 0) return { next: minutesLeft };
    const over = (today - needed) / 60;
    if (over >= LATE_END) {
      return { due: wanted.end && {
        kind: 'end',
        title: 'Are you still working?',
        message: `Your planned hours were done ${formatHours(over * 60)} ago. End work if you have left.`,
      } };
    }
    return {
      next: LATE_END - over,
      due: wanted.leave && {
        kind: 'leave',
        title: 'You can leave now',
        message: `You have worked ${formatHours(today)} today, without lunch and breaks.`,
      },
    };
  }
  if (!status.targetSeconds || sessions.length) return {};
  const start = toMinutes(status.usualStart) + LATE_START;
  if (minutes < start) return { next: start - minutes };
  // In the afternoon it is more likely a day off than a late start.
  if (minutes > start + 240) return {};
  return { due: wanted.start && {
    kind: 'start',
    title: 'Did you start work?',
    message: `You usually start around ${showTime(status.usualStart)}. Kairos is not running yet.`,
  } };
}
