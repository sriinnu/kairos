// Finds the working days in a timesheet. It gets the words of each page with
// their places, so it knows nothing about PDF, and it only looks at what is
// under the headings it knows. Times are minutes from midnight.

const HEADINGS = {
  date: ['datum', 'date', 'work date', 'tag/datum', 'day/date'],
  start: ['kommt', 'kommen', 'beginn', 'von', 'arbeitsbeginn', 'dienstbeginn', 'start', 'start time', 'in', 'in time',
    'time in', 'clock in', 'punch in', 'from', 'lunch in', 'begin'],
  end: ['geht', 'gehen', 'ende', 'bis', 'arbeitsende', 'dienstende', 'end', 'end time', 'finish', 'out', 'out time',
    'time out', 'clock out', 'punch out', 'to', 'lunch out'],
  pause: ['pause', 'pausen', 'ruhepause', 'break', 'breaks', 'lunch', 'meal', 'unpaid break'],
  worked: ['s-ist', 'ist', 'iststunden', 'ist-stunden', 'istzeit', 'stunden', 'std', 'arbeitszeit', 'netto', 'gesamt',
    'summe', 'total', 'hours', 'hrs', 'total hours', 'hours worked', 'daily total', 'worked', 'work hours', 'duration'],
  code: ['abw', 'abwesenheit', 'abwesenheitsgrund', 'fehlgrund', 'art', 'absence', 'code', 'pay code', 'status', 'type', 'leave'],
  note: ['bemerkung', 'bemerkungen', 'anmerkung', 'kommentar', 'note', 'notes', 'remark', 'remarks', 'comment', 'comments'],
};

// What the usual codes and words mean: how Kairos keeps it, and its name. Only time
// off lowers the overtime balance, so paid absences are vacation or sick leave.
const MEANINGS = [
  [['ur', 'url', 'urlaub', 'u', 'vacation', 'vac', 'pto', 'annual leave', 'al', 'pl', 'l', 'leave'], 'vacation', 'Vacation'],
  [['kr', 'krank', 'k', 'krankenstand', 'krankheit', 'sick', 'sick leave', 'sl'], 'sick', 'Sick leave'],
  [['ft', 'feiertag', 'f', 'holiday', 'public holiday', 'hol', 'ph', 'h'], 'holiday', 'Public holiday'],
  [['ar', 'arzt', 'arztbesuch', 'doctor', 'doctor visit'], 'sick', 'Doctor visit'],
  [['zg', 'za', 'zeitausgleich', 'gleitzeit', 'comp time', 'comp', 'toil'], 'time_off', 'Time off in lieu'],
  [['su', 'sonderurlaub', 'special leave'], 'vacation', 'Special leave'],
  [['pflege', 'pflegefreistellung', 'care leave'], 'sick', 'Care leave'],
  [['dr', 'dienstreise', 'business trip', 'on duty', 'od'], 'work', 'Business trip'],
  [['ho', 'homeoffice', 'home office', 'wfh', 'remote'], 'work', 'Home office'],
  [['p', 'present', 'anwesend'], 'work', 'Present'],
  [['wo', 'weekly off', 'off', 'frei', 'wochenende', 'weekend', 'a', 'absent'], 'skip', 'Not working'],
];
const WEEKDAYS = [['so', 'su', 'sun'], ['mo', 'mon'], ['di', 'tu', 'tue'], ['mi', 'we', 'wed'], ['do', 'th', 'thu'], ['fr', 'fri'], ['sa', 'sat']];
const MAX_LUNCH = 180;

const plain = (text) => text.toLowerCase().replace(/\(.*?\)/g, '').replace(/[.:]+$/, '').replace(/\s+/g, ' ').trim();
const headingOf = (text) => Object.keys(HEADINGS).find((kind) => HEADINGS[kind].includes(plain(text)));

// Undefined when the word is not one Kairos knows.
function meaningOf(code) {
  const [, kind, label] = MEANINGS.find(([words]) => words.includes(plain(code))) ?? [];
  return kind && { kind, label };
}

// Joins the words of a page into rows, top to bottom, and words that stand
// close together into one cell.
function rowsOf(words) {
  const rows = [];
  for (const word of words.filter(({ text }) => text.trim()).sort((a, b) => a.y - b.y)) {
    const row = rows.at(-1);
    if (row && word.y - row.y < word.height * 0.5) row.cells.push({ ...word });
    else rows.push({ y: word.y, cells: [{ ...word }] });
  }
  for (const row of rows) {
    const cells = [];
    for (const word of row.cells.sort((a, b) => a.x - b.x)) {
      const last = cells.at(-1);
      const gap = last && word.x - last.x - last.width;
      if (last && gap < word.height * 0.35) {
        last.text += (gap > word.height * 0.1 && !/\s$/.test(last.text) ? ' ' : '') + word.text;
        last.width = word.x + word.width - last.x;
      } else {
        cells.push(word);
      }
    }
    row.cells = cells.map((cell) => ({ ...cell, text: cell.text.trim() }));
  }
  return rows;
}

// Takes a cell apart at these word groups. A PDF often has neighbors as one text.
function splitCell(cell, groups) {
  let from = 0;
  return groups.map((group) => {
    const at = cell.text.indexOf(group, from);
    from = at + group.length;
    const share = cell.width / cell.text.length;
    return { ...cell, text: group, x: cell.x + at * share, width: group.length * share };
  });
}
function splitHeading(cell) {
  const words = cell.text.split(/\s+/);
  const groups = [];
  while (words.length) {
    // The most words that are a heading together, or else one word.
    let count = words.length;
    while (count > 1 && !headingOf(words.slice(0, count).join(' '))) count--;
    groups.push(words.splice(0, count).join(' '));
  }
  // An unknown heading of several words stays whole.
  return groups.some(headingOf) ? splitCell({ ...cell, text: cell.text.replace(/\s+/g, ' ') }, groups) : [cell];
}
function splitNumbers(cell) {
  const words = cell.text.split(/\s+/);
  return words.length > 1 && words.every((word) => /^[-+]?[\d.,:]+$/.test(word)) ? splitCell(cell, words) : [cell];
}

// The columns if this row holds the headings.
function columnsOf(row) {
  const columns = row.cells.flatMap(splitHeading).map((cell) => ({ ...cell, kind: headingOf(cell.text) }));
  const has = (kind) => columns.some((column) => column.kind === kind);
  return has('date') && ((has('start') && has('end')) || has('worked') || has('code')) ? columns : undefined;
}

// Numbers are often aligned right and words left, so any edge may be the one
// that lines up with the heading.
function distance(cell, column) {
  return Math.min(
    Math.abs(cell.x - column.x),
    Math.abs(cell.x + cell.width - column.x - column.width),
    Math.abs(cell.x + cell.width / 2 - column.x - column.width / 2),
  );
}

function clockMinutes(text) {
  const [, hours, minutes, half] = text.match(/^(\d{1,2})[:.](\d\d)\s*([ap])?\.?(?:m\.?)?$/i) ?? [];
  if (!hours || hours > 24 || minutes > 59) return undefined;
  return (half ? (hours % 12) + (/p/i.test(half) ? 12 : 0) : Number(hours)) * 60 + Number(minutes);
}
// 8,25 and 8.25 are hours; 8:15 is hours and minutes.
function lengthMinutes(text) {
  const clock = text.match(/^(\d{1,2}):(\d\d)$/);
  if (clock) return clock[1] * 60 + Number(clock[2]);
  const number = text.match(/^(\d{1,2}(?:[.,]\d+)?)\s*(?:h|hrs?|std)?\.?$/i);
  return number ? Number(number[1].replace(',', '.')) * 60 : undefined;
}
// A break of 30 is minutes, one of 0,5 is hours.
function pauseMinutes(text) {
  const minutes = text.match(/^(\d{1,3})\s*(?:min\.?)?$/i);
  if (minutes && Number(minutes[1]) > 4) return Number(minutes[1]);
  return lengthMinutes(text);
}

// Dates

const isoDate = (year, month, day) => {
  const date = new Date(Date.UTC(year, month - 1, day));
  return date.getUTCMonth() === month - 1 && date.getUTCDate() === day ? date.toISOString().slice(0, 10) : undefined;
};
const DATE = /(?<!\d)(?:(\d{4})-(\d\d)-(\d\d)|(\d{1,2})([./-])(\d{1,2})(?:\5(\d{4}|\d\d)?)?)(?![\d:])/;

function parseDate(text) {
  const [, year, month, day, first, , second, short] = text.match(DATE) ?? [];
  if (year) return { year: Number(year), month: Number(month), day: Number(day) };
  if (!first) return undefined;
  return { first: Number(first), second: Number(second), year: short && Number(short.length === 2 ? `20${short}` : short) };
}

// Puts the day and month in order. 03/04 can be either, so the whole sheet
// decides: a number above 12 or the weekdays, and AM and PM for the rest.
function isMonthFirst(dates, usesHalves) {
  const loose = dates.filter(({ first }) => first);
  if (loose.some(({ first }) => first > 12)) return false;
  if (loose.some(({ second }) => second > 12)) return true;
  const fits = (monthFirst) => loose.filter(({ first, second, year, weekday }) => {
    const date = year && isoDate(year, monthFirst ? first : second, monthFirst ? second : first);
    return date && weekday === new Date(date).getUTCDay();
  }).length;
  const [american, european] = [fits(true), fits(false)];
  return american === european ? usesHalves : american > european;
}

function weekdayOf(text) {
  const word = text.match(/[a-zäöü]+/i)?.[0].toLowerCase();
  if (!word) return undefined;
  const index = WEEKDAYS.findIndex((names) => names.includes(word.slice(0, 3)) || (word.length === 2 && names.includes(word)));
  if (index >= 0) return index;
  // Montag, Dienstag and so on.
  const long = ['sonntag', 'montag', 'dienstag', 'mittwoch', 'donnerstag', 'freitag', 'samstag'].indexOf(word);
  return long < 0 ? undefined : long;
}

// The dates the sheet says it covers, to add the year that its rows leave out.
function periodOf(texts, monthFirst) {
  const dates = [];
  for (const text of texts) {
    for (const [match] of text.matchAll(new RegExp(DATE, 'g'))) {
      const { year, month, day, first, second } = parseDate(match);
      if (year) dates.push(isoDate(year, month ?? (monthFirst ? first : second), day ?? (monthFirst ? second : first)));
    }
  }
  const known = dates.filter(Boolean).sort();
  return known.length ? { from: known[0], to: known.at(-1) } : undefined;
}

// Reads the sheet. Returns { days } or, if it can't, { reason }.
function readTimesheet(pages) {
  if (!pages.some((words) => words.some(({ text }) => text.trim()))) return { reason: 'scan' };
  let columns;
  let found = false;
  const texts = [];
  const lines = []; // what each row has under the headings
  for (const words of pages) {
    const rows = rowsOf(words);
    texts.push(...rows.map((row) => row.cells.map((cell) => cell.text).join(' ')));
    const top = rows.findIndex(columnsOf);
    // Later pages may go on without headings.
    if (top >= 0) columns = columnsOf(rows[top]);
    if (!columns) continue;
    found = true;
    for (const row of rows.slice(top + 1)) {
      const line = columns.map(() => '');
      for (const cell of row.cells.flatMap(splitNumbers)) {
        const index = columns.reduce((best, column, i) => (distance(cell, column) < distance(cell, columns[best]) ? i : best), 0);
        line[index] = `${line[index]} ${cell.text}`.trim();
      }
      const all = (kind) => columns.flatMap((column, i) => (column.kind === kind && line[i] ? [line[i]] : []));
      // In and out can come more than once in a row, so keep them in order.
      const times = columns.flatMap((column, i) => {
        const minutes = ['start', 'end'].includes(column.kind) ? clockMinutes(line[i]) : undefined;
        return minutes === undefined ? [] : [{ kind: column.kind, minutes }];
      });
      // A weekday may have a column of its own.
      const beside = line.map((text) => (/^[a-zäöü]{2,10}\.?$/i.test(text) ? weekdayOf(text) : undefined)).find((day) => day !== undefined);
      const date = all('date').map(parseDate).find(Boolean);
      lines.push({
        date: date && { ...date, weekday: weekdayOf(all('date')[0]) ?? beside },
        times,
        halves: line.some((text) => /\d\s*[ap]\.?m/i.test(text)),
        pause: all('pause').map(pauseMinutes).find((minutes) => minutes !== undefined),
        worked: all('worked').map(lengthMinutes).find((minutes) => minutes !== undefined),
        code: all('code')[0] ?? '',
        note: all('note').join(' '),
      });
    }
  }
  if (!found) return { reason: 'headings' };

  const dated = lines.filter((line) => line.date).map((line) => line.date);
  const monthFirst = isMonthFirst(dated, lines.some((line) => line.halves));
  const period = periodOf(texts, monthFirst);
  const days = [];
  let day;
  for (const line of lines) {
    if (line.date) {
      const date = dateOf(line.date, monthFirst, period, days.at(-1)?.date);
      if (!date) return { reason: 'year' };
      day = days.at(-1)?.date === date ? days.at(-1) : undefined;
      if (!day) {
        day = { date, rows: [], entries: [], problems: [] };
        if (line.date.weekday !== undefined && line.date.weekday !== new Date(date).getUTCDay()) {
          day.problems.push('The weekday doesn\'t fit this date');
        }
        days.push(day);
      }
      day.rows.push(line);
    } else if (day && line.times.length) {
      day.rows.push(line);
    }
  }
  for (const one of days) finishDay(one);
  const used = days.filter((one) => one.entries.length);
  return used.length ? { days: used } : { reason: 'empty' };
}

function dateOf(date, monthFirst, period, previous) {
  const month = date.month ?? (monthFirst ? date.first : date.second);
  const day = date.day ?? (monthFirst ? date.second : date.first);
  if (date.year) return isoDate(date.year, month, day);
  if (!period) return undefined;
  const years = [];
  for (let year = Number(period.from.slice(0, 4)); year <= Number(period.to.slice(0, 4)); year++) {
    const one = isoDate(year, month, day);
    if (one && one >= period.from && one <= period.to) years.push(one);
  }
  // A period of a year has its first day twice; the rows run in order.
  return years.find((one) => !previous || one >= previous) ?? years[0];
}

function finishDay(day) {
  const { rows } = day;
  let printed; // minutes the sheet gives for the whole day
  for (const [index, row] of rows.entries()) {
    const pairs = pairTimes(row.times);
    const noteMeaning = row.note && meaningOf(row.note);
    const code = row.code || (noteMeaning ? row.note : '');
    const note = noteMeaning && !row.code ? '' : row.note;
    // The first row carries the total when the times are on the rows below it.
    if (index === 0 && (!pairs.length || pairs.length > 1 || rows.length === 1)) printed = row.worked;
    if (!pairs.length && code && meaningOf(code)?.kind !== 'skip') {
      // Work without times can't be saved, so only absences count here.
      if (meaningOf(code)?.kind !== 'work') day.entries.push({ code, note, minutes: row.worked || undefined });
    }
    for (const pair of pairs) {
      const entry = { ...pair, code, note, minutes: pairs.length === 1 ? row.worked : undefined };
      if (entry.end !== undefined) {
        entry.nextDay = entry.end < entry.start;
        if (row.pause !== undefined && pair === longest(pairs)) entry.lunch = row.pause;
        else if (entry.minutes !== undefined) entry.lunch = Math.round(spanOf(entry) - entry.minutes);
      }
      day.entries.push(entry);
    }
  }
  const timed = day.entries.filter((entry) => entry.end !== undefined);
  // Only the day has a total: what is missing from it was lunch.
  if (printed !== undefined && timed.length && timed.every((entry) => entry.lunch === undefined)) {
    for (const entry of timed) entry.lunch = 0;
    longest(timed).lunch = Math.round(timed.reduce((total, entry) => total + spanOf(entry), 0) - printed);
  }
  if (timed.some((entry) => entry.lunch < 0 || entry.lunch > Math.max(0, Math.min(MAX_LUNCH, spanOf(entry))))) {
    day.problems.push('The times don\'t fit the hours on the sheet');
    for (const entry of timed) if (entry.lunch < 0 || entry.lunch > MAX_LUNCH) entry.lunch = undefined;
  } else if (printed !== undefined && timed.length === day.entries.length && timed.every((entry) => entry.lunch !== undefined)) {
    const total = timed.reduce((sum, entry) => sum + spanOf(entry) - entry.lunch, 0);
    if (Math.abs(total - printed) > 2) day.problems.push('The times don\'t add up to the hours on the sheet');
  }
  if (day.entries.some((entry) => entry.start !== undefined && entry.end === undefined)) day.problems.push('No end time');
  if (day.entries.some((entry) => entry.start === undefined && entry.end !== undefined)) day.problems.push('No start time');
  day.printed = printed;
  delete day.rows;
}

const spanOf = ({ start, end }) => end - start + (end < start ? 1440 : 0);
const longest = (entries) => entries.reduce((best, entry) => (spanOf(entry) > spanOf(best) ? entry : best));

function pairTimes(times) {
  const pairs = [];
  for (const { kind, minutes } of times) {
    const last = pairs.at(-1);
    if (kind === 'end' && last && last.end === undefined) last.end = minutes;
    else pairs.push(kind === 'start' ? { start: minutes } : { end: minutes });
  }
  return pairs;
}
