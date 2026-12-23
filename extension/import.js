// Reads a PDF timesheet, shows what was found, and saves it once the person has
// checked it. timesheet.js finds the days; clock.js has the time formats.

const $ = (id) => document.getElementById(id);
const PAGES = ['choose', 'review', 'done', 'setup'];
// The kinds of leave come from Kairos, because people can add their own.
let KINDS = {};
let LEAVE = [];

let status;
let days = []; // as timesheet.js gives them, with take, known and row
let codes = new Map(); // code on the sheet: { kind, label, count }
let missingTimes = []; // of leave that Kairos has already: { id, start, end, date, label, seconds, take }
let added; // what the last import saved, to undo it

const formatDate = (date, options) =>
  new Date(`${date}T00:00Z`).toLocaleDateString('en-GB', { ...options, timeZone: 'UTC' });
const longDate = (date) => formatDate(date, { day: 'numeric', month: 'long', year: 'numeric' });
const plural = (count, word) => `${count.toLocaleString('en-GB')} ${word}${count === 1 ? '' : 's'}`;
const sum = (list, value) => list.reduce((total, item) => total + value(item), 0);

function element(tag, className, ...children) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  node.append(...children);
  return node;
}
function show(page) {
  for (const id of PAGES) $(id).hidden = id !== page;
  window.scrollTo(0, 0);
}
function showError(message) {
  $('error').textContent = message;
  if (message) $('error').scrollIntoView({ block: 'nearest' });
}

async function ask(request) {
  const reply = await chrome.runtime.sendMessage(request);
  if (reply.notConnected) {
    show('setup');
    throw new Error('');
  }
  if (reply.error) throw new Error(`${reply.error[0].toUpperCase()}${reply.error.slice(1)}.`);
  if (reply.status) {
    status = reply.status;
    useFormat(status.format);
    LEAVE = status.leaveTypes.map(({ id }) => id);
    KINDS = {
      work: 'Work', ...Object.fromEntries(status.leaveTypes.map(({ id, name }) => [id, name])), holiday: 'Public holiday', skip: 'Leave it out',
    };
  }
  return reply;
}

// Reading

const REASONS = {
  scan: 'This PDF is a picture, so there is no text to read. A PDF saved straight from your time system works; a scan doesn\'t.',
  headings: 'Kairos found no table with a date column and times or hours in it. Column names in English and German work. Sheets with the days across the top can\'t be read yet.',
  year: 'The dates on this sheet have no year, and Kairos couldn\'t find the period it covers.',
  empty: 'Kairos found the table, but no day with times or leave in it.',
};

async function wordsOf(file) {
  const pdf = await import('./vendor/pdf.min.mjs');
  pdf.GlobalWorkerOptions.workerSrc = 'vendor/pdf.worker.min.mjs';
  const task = pdf.getDocument({ data: new Uint8Array(await file.arrayBuffer()), verbosity: 0 });
  try {
    const sheet = await task.promise;
    const pages = [];
    for (let number = 1; number <= sheet.numPages; number++) {
      const page = await sheet.getPage(number);
      const { transform } = page.getViewport({ scale: 1 });
      const { items } = await page.getTextContent();
      pages.push(items.filter((item) => item.str).map((item) => {
        const [, , c, d, x, y] = pdf.Util.transform(transform, item.transform);
        return { text: item.str, x, y, width: item.width, height: item.height || Math.hypot(c, d) };
      }));
    }
    return pages;
  } finally {
    await task.destroy();
  }
}

async function read(file) {
  showError('');
  $('drop-title').textContent = `Reading ${file.name}`;
  try {
    const pages = await wordsOf(file).catch((error) => {
      throw new Error(error.name === 'PasswordException'
        ? 'This PDF is locked with a password. Save a copy without one and try again.'
        : 'This file can\'t be opened as a PDF.');
    });
    const result = readTimesheet(pages);
    if (result.reason) throw new Error(REASONS[result.reason]);
    await ask({ action: 'status' });
    days = result.days;
    await prepare();
    $('source').textContent = `${file.name}, ${longDate(days[0].date)} to ${longDate(days.at(-1).date)}`;
    $('times-done').textContent = '';
    renderReview();
    show('review');
  } catch (error) {
    showError(error.message);
  } finally {
    $('drop-title').textContent = 'Choose a PDF or drop it here';
    $('file').value = '';
  }
}

// Finds out what Kairos has already, and fills in what the sheet leaves open.
async function prepare() {
  const { timesheetCodes = {} } = await chrome.storage.local.get('timesheetCodes');
  codes = new Map();
  for (const entry of days.flatMap((day) => day.entries)) {
    if (!entry.code) continue;
    if (!codes.has(entry.code)) {
      const known = meaningOf(entry.code);
      codes.set(entry.code, { usual: known?.kind, kind: timesheetCodes[entry.code] ?? known?.kind ?? '', label: known?.label ?? '', count: 0 });
    }
    codes.get(entry.code).count++;
  }

  const recorded = new Map();
  for (let year = Number(days[0].date.slice(0, 4)); year <= Number(days.at(-1).date.slice(0, 4)); year++) {
    const { dashboard } = await ask({ action: 'dashboard', unit: 'year', date: `${year}-06-01` });
    for (const day of dashboard.days) recorded.set(day.date, day);
  }
  for (const day of days) {
    const own = recorded.get(day.date);
    day.holiday = Boolean(own?.holiday);
    day.known = Boolean(own && (own.sessions.length || own.leave.length))
      || (day.holiday && day.entries.every((entry) => kindOf(entry) === 'holiday'));
    fillLunch(day);
    day.take = !day.known && !day.problems.length;
  }
  missingTimes = days.flatMap((day) => findMissingTimes(day, recorded.get(day.date)?.leave ?? []));
}

// Leave that was imported or typed in without its times, when the sheet has them
// for the same kind and length on that day.
function findMissingTimes(day, leave) {
  const open = leave.filter((entry) => !entry.start && !entry.fullDay);
  return day.entries.flatMap((entry) => {
    const times = timesOf(entry);
    if (!times) return [];
    const index = open.findIndex(({ label, bookedSeconds }) =>
      label === KINDS[kindOf(entry)] && Math.abs(bookedSeconds / 60 - minutesOf(entry, day.date)) <= 1);
    if (index < 0) return [];
    const [{ id, label, note, bookedSeconds }] = open.splice(index, 1);
    return [{ id, ...times, date: day.date, label, note, seconds: bookedSeconds, take: true }];
  });
}

// A sheet without breaks or hours says nothing about lunch, so the usual one
// from Settings is used for work that goes on over lunchtime.
function fillLunch(day) {
  const { days: plan, lunchStart, lunchEnd } = status.settings;
  const [from, to] = [toMinutes(lunchStart), toMinutes(lunchEnd)];
  const hasLunch = plan[(new Date(day.date).getUTCDay() + 6) % 7].lunch;
  for (const entry of day.entries) {
    if (entry.start === undefined || entry.lunch !== undefined) continue;
    const end = entry.nextDay ? entry.end + 1440 : entry.end;
    entry.lunch = hasLunch && entry.start < from && end > to ? to - from : 0;
    if (entry.lunch) day.filled = true;
  }
}

// What an entry is

const kindOf = (entry) => (entry.code ? codes.get(entry.code).kind : 'work');
const isTimed = (entry) => entry.start !== undefined && entry.end !== undefined;
// The clock times of leave. Kairos drops them for a full day.
const timesOf = (entry) => (LEAVE.includes(kindOf(entry)) && isTimed(entry) && entry.start < entry.end
  ? { start: fromMinutes(entry.start), end: fromMinutes(entry.end) } : undefined);
const workedIn = (entry) => (isTimed(entry) ? spanOf(entry) - (entry.lunch ?? 0) : 0);
function minutesOf(entry, date) {
  const kind = kindOf(entry);
  if (kind === 'work') return workedIn(entry);
  if (!kind || kind === 'skip' || kind === 'holiday') return 0;
  const planned = status.settings.days[(new Date(date).getUTCDay() + 6) % 7].hours * 60;
  return Math.round(entry.minutes ?? (isTimed(entry) ? workedIn(entry) : planned));
}
function noteOf(entry) {
  const code = codes.get(entry.code);
  let label = '';
  // The name in English, or the code itself once it was given another meaning.
  if (code) label = code.kind === code.usual ? code.label : entry.code;
  if (Object.values(KINDS).includes(label)) label = '';
  return [label, entry.note].filter(Boolean).join(', ').slice(0, 500);
}
// What still has to be filled in before the day can be saved.
function missingOf(day) {
  for (const entry of day.entries) {
    const kind = kindOf(entry);
    if (!kind) return `Choose what ${entry.code} means above`;
    if (kind !== 'work') continue;
    if (entry.start === undefined) return entry.end === undefined ? 'No times' : 'No start time';
    if (entry.end === undefined) return day.date === status.date ? 'No end time yet, because this is today' : 'No end time';
    if (workedIn(entry) < 0) return 'Lunch is longer than the time at work';
  }
  return '';
}
const isTaken = (day) =>
  day.take && !day.known && !missingOf(day) && day.entries.some((entry) => kindOf(entry) !== 'skip');
const problemsOf = (day) => (day.known ? [] : [...new Set([missingOf(day), ...day.problems.filter((text) => !/^No (start|end) time/.test(text))])].filter(Boolean));

// Showing it

function renderReview() {
  $('only-problems').checked = false;
  renderCodes();
  renderMonths();
  renderTotals();
  renderTimes();
}

function renderTimes() {
  $('times-section').hidden = !missingTimes.length;
  const label = () => {
    const count = missingTimes.filter(({ take }) => take).length;
    $('add-times').textContent = count ? `Add times to ${count === 1 ? '1 entry' : `${count} entries`}` : 'Nothing chosen';
    $('add-times').disabled = !count;
  };
  $('times').replaceChildren(...missingTimes.map((entry) => {
    const take = element('input', '');
    Object.assign(take, { type: 'checkbox', checked: entry.take });
    take.addEventListener('change', () => {
      entry.take = take.checked;
      label();
    });
    return element('li', '',
      element('label', 'check', take, formatDate(entry.date, { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric' })),
      element('span', '', [entry.label, entry.note].filter(Boolean).join(', ')),
      element('span', 'muted', formatHours(entry.seconds)),
      element('strong', '', `${showTime(entry.start)} to ${showTime(entry.end)}`));
  }));
  label();
}

function renderCodes() {
  $('codes-section').hidden = !codes.size;
  $('codes').replaceChildren(...[...codes].map(([name, code]) => {
    const select = element('select', '');
    if (!code.usual) select.append(new Option('Choose', '', false, !code.kind));
    select.append(...Object.entries(KINDS).map(([kind, label]) => new Option(label, kind, false, kind === code.kind)));
    const row = element('label', code.kind ? '' : 'missing',
      element('b', '', name),
      element('span', '', code.label || 'Not known', element('small', '', plural(code.count, 'time'))),
      select);
    select.addEventListener('change', async () => {
      code.kind = select.value;
      row.classList.toggle('missing', !code.kind);
      renderMonths();
      renderTotals();
      const { timesheetCodes = {} } = await chrome.storage.local.get('timesheetCodes');
      await chrome.storage.local.set({ timesheetCodes: { ...timesheetCodes, [name]: code.kind } });
    });
    return row;
  }));
}

function renderMonths() {
  const open = new Set([...document.querySelectorAll('#months details[open]')].map((node) => node.dataset.month));
  const onlyProblems = $('only-problems').checked;
  const months = Map.groupBy(days.filter((day) => !onlyProblems || problemsOf(day).length), (day) => day.date.slice(0, 7));
  $('months').replaceChildren(...[...months].map(([month, list]) => {
    const text = element('span', 'muted');
    const node = element('details', '', element('summary', '', element('strong', '', formatDate(`${month}-01`, { month: 'long', year: 'numeric' })), text));
    node.dataset.month = month;
    const label = () => {
      const problems = list.filter((day) => problemsOf(day).length).length;
      const known = list.filter((day) => day.known).length;
      text.textContent = [
        `${plural(list.filter(isTaken).length, 'day')} to import`,
        known && `${known} already in Kairos`,
        problems && `${problems} to check`,
      ].filter(Boolean).join(', ');
    };
    label();
    // A year has hundreds of fields, so a month is filled when it is opened.
    const fill = () => node.children.length < 2 && node.append(element('ul', '', ...list.map((day) => dayRow(day, label))));
    node.addEventListener('toggle', () => node.open && fill());
    if (open.has(month) || onlyProblems || months.size === 1) {
      fill();
      node.open = true;
    }
    return node;
  }));
  if (!months.size) $('months').append(element('p', 'muted', 'Nothing to check.'));
}

function dayRow(day, changed) {
  const take = element('input', '');
  take.type = 'checkbox';
  const total = element('span', 'total');
  const problem = element('p', 'problem');
  const update = () => {
    take.disabled = day.known || Boolean(missingOf(day));
    take.checked = isTaken(day);
    row.classList.toggle('off', !take.checked && !missingOf(day));
    const minutes = sum(day.entries, (entry) => minutesOf(entry, day.date));
    total.textContent = minutes ? formatHours(minutes * 60) : '';
    problem.textContent = problemsOf(day).join('. ');
    problem.hidden = !problem.textContent;
    changed();
    renderTotals();
  };
  take.addEventListener('change', () => {
    day.take = take.checked;
    update();
  });
  const row = element('li', '',
    element('label', 'check', take, formatDate(day.date, { weekday: 'short', day: 'numeric', month: 'short' })),
    element('div', 'entries', ...day.entries.map((entry) => entryLine(day, entry, update))),
    total, problem);
  if (day.known) row.append(element('p', 'known', 'Already in Kairos, so it stays as it is'));
  else if (day.filled) row.append(element('p', 'known', 'The sheet shows no lunch. This is yours from Settings.'));
  update();
  return row;
}

function entryLine(day, entry, update) {
  const kind = kindOf(entry);
  const note = noteOf(entry);
  if (kind !== 'work') {
    const tag = element('span', `tag ${kind || 'skip'}`, KINDS[kind] ?? entry.code);
    const times = timesOf(entry);
    const hours = kind && kind !== 'skip' && kind !== 'holiday' ? formatHours(minutesOf(entry, day.date) * 60) : '';
    return element('div', 'entry', tag, element('span', 'muted', [times && `${showTime(times.start)} to ${showTime(times.end)}`, hours, note].filter(Boolean).join(', ')));
  }
  const field = (key, label) => {
    const input = element('input', entry[key] === undefined ? 'missing' : '');
    input.value = entry[key] === undefined ? '' : showTime(fromMinutes(entry[key]));
    input.placeholder = 'hh:mm';
    input.setAttribute('aria-label', `${label}, ${longDate(day.date)}`);
    input.addEventListener('change', () => {
      const time = readTime(input.value);
      entry[key] = time && toMinutes(time);
      if (time) input.value = showTime(time);
      input.classList.toggle('missing', !time);
      if (isTimed(entry)) entry.nextDay = entry.end < entry.start;
      after.textContent = afterText();
      day.take = true;
      update();
    });
    return input;
  };
  const lunch = element('input', 'lunch');
  Object.assign(lunch, { type: 'number', min: 0, max: 600, value: entry.lunch ?? 0 });
  lunch.setAttribute('aria-label', `Lunch in minutes, ${longDate(day.date)}`);
  lunch.addEventListener('change', () => {
    entry.lunch = Math.max(0, Math.round(lunch.valueAsNumber || 0));
    lunch.value = entry.lunch;
    day.take = true;
    update();
  });
  const afterText = () => [entry.nextDay && 'ended the next day', note].filter(Boolean).join(', ');
  const after = element('span', 'muted', afterText());
  return element('div', 'entry', field('start', 'Start'), 'to', field('end', 'End'), lunch, 'min lunch', after);
}

function renderTotals() {
  const taken = days.filter(isTaken);
  const entries = taken.flatMap((day) => day.entries.map((entry) => ({ kind: kindOf(entry), minutes: minutesOf(entry, day.date), date: day.date })));
  const of = (test) => entries.filter(({ kind }) => test(kind));
  const count = (list) => new Set(list.map(({ date }) => date)).size;
  const figure = (label, value, detail, color) => {
    const node = element('dd', 'value', value);
    if (color) node.style.setProperty('--color', color);
    return element('div', '', element('dt', '', label), node, element('dd', 'detail', detail));
  };
  const hours = (list) => formatHours(sum(list, ({ minutes }) => minutes) * 60);
  const work = of((kind) => kind === 'work');
  const figures = [figure('Work', hours(work), `on ${plural(count(work), 'day')}`, 'var(--worked)')];
  for (const type of LEAVE) {
    const list = of((kind) => kind === type);
    if (list.length) figures.push(figure(KINDS[type], hours(list), `on ${plural(count(list), 'day')}`, 'var(--leave)'));
  }
  const holidays = of((kind) => kind === 'holiday');
  if (holidays.length) figures.push(figure('Public holidays', String(count(holidays)), count(holidays) === 1 ? 'day' : 'days', 'var(--holiday)'));
  $('figures').replaceChildren(...figures);

  const known = days.filter((day) => day.known).length;
  const problems = days.filter((day) => problemsOf(day).length).length;
  $('only-problems').closest('label').hidden = !problems && !$('only-problems').checked;
  $('summary').textContent = [
    known && `${plural(known, 'day')} already in Kairos ${known === 1 ? 'stays' : 'stay'} as ${known === 1 ? 'it is' : 'they are'}.`,
    problems && `${plural(problems, 'day')} to check.`,
  ].filter(Boolean).join(' ');
  $('import').textContent = taken.length ? `Import ${plural(taken.length, 'day')}` : 'Nothing to import';
  $('import').disabled = !taken.length;
}

// Saving

async function save() {
  showError('');
  const work = [];
  const leave = [];
  const holidays = [];
  const taken = days.filter(isTaken);
  for (const day of taken) {
    for (const entry of day.entries) {
      const kind = kindOf(entry);
      const { date } = day;
      if (kind === 'work') {
        work.push({
          date, start: fromMinutes(entry.start), end: fromMinutes(entry.end), nextDay: Boolean(entry.nextDay), lunchMinutes: entry.lunch ?? 0, note: noteOf(entry),
        });
      } else if (kind === 'holiday') {
        if (!day.holiday && !holidays.some((holiday) => holiday.date === date)) holidays.push({ date, name: 'Public holiday' });
      } else if (LEAVE.includes(kind)) {
        leave.push({ date, type: kind, minutes: minutesOf(entry, date), note: noteOf(entry), ...timesOf(entry) });
      }
    }
  }
  $('import').disabled = true;
  try {
    ({ imported: added } = await ask({ action: 'import', import: { work, leave, holidays } }));
    $('done-figure').textContent = plural(taken.length, 'day');
    $('done-text').textContent = `imported, from ${longDate(taken[0].date)} to ${longDate(taken.at(-1).date)}.`;
    $('show').href = `dashboard.html#calendar/month/${taken.at(-1).date}`;
    $('undo').disabled = false;
    show('done');
  } catch (error) {
    showError(error.message && `${error.message} Nothing was saved.`);
    $('import').disabled = false;
  }
}

$('import').addEventListener('click', save);
$('undo').addEventListener('click', async () => {
  showError('');
  const { sessions, leave } = added;
  const count = (sessions?.length ?? 0) + (leave?.length ?? 0);
  if (!await confirmDelete(`Delete the ${(count === 1 ? 'one entry' : `${count} entries`)} of this import?`, `They were ${$('done-text').textContent} What was there before stays.`)) return;
  $('undo').disabled = true;
  try {
    const { deletion } = await ask({ action: 'undoImport', undo: added });
    await prepare();
    renderReview();
    show('review');
    if (deletion) {
      offerUndo(`Deleted ${(count === 1 ? 'one entry' : `${count} entries`)}`, async () => {
        try {
          await ask({ action: 'undoDelete', deletion });
          $('undo').disabled = false;
          show('done');
        } catch (error) {
          showError(error.message);
        }
      });
    }
  } catch (error) {
    showError(error.message);
    $('undo').disabled = false;
  }
});
$('add-times').addEventListener('click', async () => {
  showError('');
  $('add-times').disabled = true;
  const chosen = missingTimes.filter(({ take }) => take);
  try {
    const { before } = await ask({ action: 'addLeaveTimes', leaveTimes: chosen.map(({ id, start, end }) => ({ id, start, end })) });
    missingTimes = missingTimes.filter(({ take }) => !take);
    renderTimes();
    $('times-done').textContent = `${plural(chosen.length, 'time')} added. A copy from before is in ${before}`;
  } catch (error) {
    showError(error.message && `${error.message} Nothing was changed.`);
    $('add-times').disabled = false;
  }
});
$('only-problems').addEventListener('change', renderMonths);
$('other').addEventListener('click', () => {
  showError('');
  show('choose');
});
$('file').addEventListener('change', () => $('file').files[0] && read($('file').files[0]));
for (const type of ['dragover', 'dragleave', 'drop']) {
  // Anywhere on the page, because a browser opens a file that misses the field.
  document.addEventListener(type, (event) => {
    event.preventDefault();
    $('drop').classList.toggle('over', type === 'dragover');
    const [file] = type === 'drop' ? event.dataTransfer.files : [];
    if (file && !$('choose').hidden) read(file);
  });
}

// Shows how to connect Kairos right away instead of after choosing a file.
ask({ action: 'status' }).catch((error) => showError(error.message));
