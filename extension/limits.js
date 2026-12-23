// Hints about long days, short rest and missing breaks, for the reminders and the
// pages. The limits come from Kairos (status.limits, in minutes) and are the
// person's to change. They are hints, not legal advice.

const LIMIT_KINDS = ['limit-day', 'limit-break', 'limit-rest', 'limit-week'];

// 12 hours, 30 minutes or 5:45 hours.
function showLength(minutes) {
  if (minutes < 60) return `${minutes} minute${minutes === 1 ? '' : 's'}`;
  if (minutes % 60) return `${formatHours(minutes * 60)} hours`;
  return `${minutes / 60} hour${minutes === 60 ? '' : 's'}`;
}

// The minutes that count toward a break in the running stretch of work, with
// lunch that Kairos takes off by itself.
function breakSoFar({ part }, status, running, lunchInTime) {
  const pauses = [...status.limits.pauses];
  let clocked = 0;
  let last;
  for (const { start, end, minutes } of status.active.breaks) {
    clocked += minutes;
    // Lunch right after a break is one pause with it.
    if (last === start) pauses[pauses.length - 1] += minutes;
    else pauses.push(minutes);
    last = end;
  }
  const taken = (running.lunch + running.breaks) / 60 - clocked;
  pauses.push(Math.round(taken + (lunchInTime ? running.lunchToCome / 60 : 0)));
  return pauses.filter((minutes) => minutes >= Math.max(1, part)).reduce((sum, minutes) => sum + minutes, 0);
}

// Returns the hints that apply now, the most important first, and in how many
// minutes one may be next. line is for the pages, title and message for a reminder.
function checkLimits(status, chosenLunch, now = Date.now()) {
  const { limits, active } = status;
  const hints = [];
  if (!limits || (active && !active.today)) return { hints };
  let next = Infinity;
  const { early, rest, place, overtime } = limits;
  const nextStart = limits.nextStart && Date.parse(limits.nextStart);
  const clock = (time, shift = 0) => showTime(fromMinutes(toMinutes(time.slice(11, 16)) + shift + 1440));

  if (!active) {
    const restedAt = limits.restedAt && Date.parse(limits.restedAt);
    if (nextStart && restedAt > Math.max(now, nextStart)) {
      hints.push({ kind: 'limit-rest', line: `${showLength(rest)} of rest are over at ${clock(limits.restedAt)}` });
    }
    return { hints };
  }

  const running = runningTime(status, chosenLunch);
  const { needed } = dayState(status, chosenLunch);
  const worked = (limits.workedSeconds + running.worked) / 60;
  const source = place ? `This is the usual limit in ${place}, not legal advice.` : 'This is the limit you set.';
  // Someone who works 8 hours every day shouldn't hear about a limit of 8 hours
  // every day, but only when it gets longer than planned.
  const total = (kind, name, minutes, limit, planned, ahead) => {
    const from = Math.max(limit - ahead, planned + 15);
    if (minutes < from) {
      if (!active.onBreakSince) next = Math.min(next, from - minutes);
      return;
    }
    const left = Math.ceil(limit - minutes);
    const normal = overtime && place;
    hints.push({
      kind,
      line: left > 0 ? `${showLength(left)} until ${showLength(limit)} ${name}` : `Over ${showLength(limit)} ${name}`,
      title: left > 0 ? `${showLength(left)} until ${showLength(limit)} of work ${name}` : `More than ${showLength(limit)} of work ${name}`,
      message: normal ? `Longer usually counts as overtime in ${place}. This is a hint, not legal advice.` : source,
    });
  };

  if (limits.day) total('limit-day', 'today', worked, limits.day, needed / 60, early);

  if (limits.breaks && !active.onBreakSince) {
    for (const entry of [...limits.breaks].sort((a, b) => b.after - a.after)) {
      // Someone who leaves before the break is due doesn't need one.
      const from = needed / 60 > entry.after ? entry.after - early
        : Math.max(entry.after - early, Math.min(entry.after, needed / 60 + 15));
      if (worked < from) {
        next = Math.min(next, from - worked);
        continue;
      }
      const lunchInTime = running.untilLunch / 60 <= Math.max(0, entry.after - worked);
      const missing = entry.minutes - breakSoFar(entry, status, running, lunchInTime);
      if (missing <= 0) continue;
      const due = worked <= entry.after;
      hints.push({
        kind: 'limit-break',
        line: due ? `Take a break of ${showLength(missing)} before ${showLength(entry.after)} of work` : `A break of ${showLength(missing)} is missing today`,
        title: `Time for a break of ${showLength(missing)}`,
        message: `${showLength(entry.minutes)} of break belong to more than ${showLength(entry.after)} of work. ${source}`,
      });
      break;
    }
  }

  if (rest) {
    const began = Date.parse(active.start);
    const latest = nextStart && nextStart - rest * 60_000;
    // A usual start that is long before the rest could begin is another kind of shift.
    const from = latest && latest > began ? latest - early * 60_000 : Infinity;
    if (now >= from) {
      const tomorrow = clock(limits.nextStart);
      hints.push({
        kind: 'limit-rest',
        line: now < latest ? `Stop by ${clock(limits.nextStart, -rest)} for ${showLength(rest)} of rest` : `Less than ${showLength(rest)} of rest if you start at ${tomorrow}`,
        title: now < latest ? `Stop by ${clock(limits.nextStart, -rest)} for enough rest` : 'Your rest is getting short',
        message: `That leaves ${showLength(rest)} until your usual start at ${tomorrow}. ${source}`,
      });
      if (now >= latest) hints.at(-1).message = `Starting at ${tomorrow} tomorrow leaves less than ${showLength(rest)} of rest. ${source}`;
    } else {
      if (from < Infinity) next = Math.min(next, (from - now) / 60_000);
      if (!limits.workedSeconds && limits.restedAt && began < Date.parse(limits.restedAt) - 60_000 && running.elapsed < 3600) {
        hints.push({
          kind: 'limit-rest',
          line: `Less than ${showLength(rest)} since you last stopped`,
          title: `Less than ${showLength(rest)} of rest`,
          message: `The rest since you last stopped would have been over at ${clock(limits.restedAt)}. ${source}`,
        });
      }
    }
  }

  if (limits.week) {
    total('limit-week', 'this week', (status.weekSeconds + running.worked) / 60, limits.week, status.goalSeconds / 60, 2 * early);
  }
  return { hints, next: next < Infinity ? next : undefined };
}

// What a day or week in the past was over, for the dashboard.
function describeLimit({ kind, minutes, limit, weeks, worked }) {
  const time = `${formatHours(minutes * 60)} h`;
  if (kind === 'day') return { name: 'Long day', value: time, detail: `limit ${showLength(limit)}` };
  if (kind === 'week') return { name: 'Long week', value: time, detail: `limit ${showLength(limit)}` };
  if (kind === 'average') return { name: `Average of ${weeks} weeks`, value: time, detail: `limit ${showLength(limit)} a week` };
  if (kind === 'rest') return { name: 'Short rest', value: time, detail: `${showLength(limit)} before starting` };
  return { name: 'Short break', value: `${minutes} min`, detail: `${limit} min for ${formatHours(worked * 60)} h of work` };
}
