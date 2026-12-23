// The full page. Kairos answers through background.js, as for the popup, so
// there is no server. Formats and today's live numbers come from clock.js.

const $ = (id) => document.getElementById(id);
const VIEWS = ['overview', 'calendar', 'entries', 'patterns'];
const USUAL_LUNCH = -1;
const DAY_MINUTES = 1440;

let status;
let chosenLunch; // minutes of lunch set by hand for the running session
let data; // the dashboard answer for the chosen period
let balanceWeeks; // the running overtime balance after each week
let averageBefore; // worked seconds a day in the period before, if there were any
let day; // the day that is open in the side panel
let editing; // the entry in the work form; without an id it is a new one
const place = { view: 'overview', unit: 'week', date: undefined };

// Formatting

const formatDate = (date, options) =>
  new Date(`${date}T00:00Z`).toLocaleDateString('en-GB', { ...options, timeZone: 'UTC' });
const longDate = (date) => formatDate(date, { weekday: 'long', day: 'numeric', month: 'long' });
// 0 is the day that weeks start on, which is a setting.
const weekday = (date) => (new Date(`${date}T00:00Z`).getUTCDay() - status.format.firstDay + 7) % 7;
const shiftDate = (date, days) => {
  const shifted = new Date(`${date}T00:00Z`);
  shifted.setUTCDate(shifted.getUTCDate() + days);
  return shifted.toISOString().slice(0, 10);
};
const sum = (list, value) => list.reduce((total, item) => total + value(item), 0);
const average = (list) => (list.length ? sum(list, (value) => value) / list.length : 0);
const plural = (count, word) => `${count} ${word}${count === 1 ? '' : 's'}`;
const nameOfDay = (i, length) => formatDate(shiftDate('2024-01-07', status.format.firstDay + i), { weekday: length }); // from a Sunday
const showSpan = (start, end) => `${showTime(start)} to ${showTime(end)}`;
const showMinutes = (minutes) => showTime(fromMinutes(Math.round(minutes)));
const showHour = (minutes) => (hours12 ? showTime(fromMinutes(minutes)).replace(':00', '') : fromMinutes(minutes));

function element(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}
function button(className, text, action) {
  const node = element('button', className, text);
  node.type = 'button';
  node.addEventListener('click', action);
  return node;
}

// Talking to Kairos. Requests wait for each other, so answers arrive in order.

let queue = Promise.resolve();
function ask(request) {
  const answer = queue.then(() => send(request));
  queue = answer.catch(() => {});
  return answer;
}
function showError(message) {
  $('error').textContent = message;
  $('day-error').textContent = message;
}
async function send(request) {
  showError('');
  let reply;
  try {
    reply = await chrome.runtime.sendMessage(request);
  } catch (error) {
    reply = { error: error.message };
  }
  if (reply.notConnected) {
    for (const id of [...VIEWS, 'top', 'tools', 'about']) $(id).hidden = true;
    $('setup').hidden = false;
    return undefined;
  }
  if (reply.error) {
    showError(`${reply.error[0].toUpperCase()}${reply.error.slice(1)}.`);
    return undefined;
  }
  if (reply.status) {
    status = reply.status;
    useFormat(status.format);
    // A keypad has no letters for AM and PM.
    for (const input of document.querySelectorAll('.time')) input.inputMode = hours12 ? 'text' : 'numeric';
    const { lunch } = await chrome.storage.local.get('lunch');
    chosenLunch = status.active && lunch?.id === status.active.id ? lunch.minutes : undefined;
    renderToday();
  }
  return reply;
}

// Changes something and shows the result everywhere. True if it worked.
async function change(request) {
  const reply = await ask(request);
  if (!reply) return false;
  if (reply.day) renderDay(reply.day);
  await load();
  return true;
}

let latestLoad = 0;
async function load() {
  const load = ++latestLoad;
  $(place.view).classList.add('loading');
  const reply = await ask({ action: 'dashboard', unit: place.unit, date: place.date });
  const before = reply && await ask({ action: 'report', unit: place.unit, date: reply.dashboard.report.previous });
  const overtime = before && await ask({ action: 'balance' });
  if (load !== latestLoad) return;
  for (const view of VIEWS) $(view).classList.remove('loading');
  if (!overtime) return;
  balanceWeeks = overtime.balance.weeks ?? [];
  data = reply.dashboard;
  const { days, workedSeconds } = before.report.total;
  averageBefore = days ? workedSeconds / days : undefined;
  render();
}

// Where we are: the address keeps it, so reloading and going back work.

function go(changes) {
  Object.assign(place, changes);
  const hash = `#${place.view}/${place.unit}/${place.date}`;
  if (location.hash === hash) load();
  else location.hash = hash;
}
function readAddress() {
  const [view, unit, date] = location.hash.slice(1).split('/');
  if (VIEWS.includes(view)) place.view = view;
  if (['week', 'month', 'year'].includes(unit)) place.unit = unit;
  place.date = /^\d{4}-\d\d-\d\d$/.test(date) ? date : status.date;
}
function showPlace() {
  for (const view of VIEWS) $(view).hidden = view !== place.view;
  $('top').classList.toggle('small', place.view !== 'overview');
  for (const tab of $('nav').children) {
    if (tab.dataset.view === place.view) tab.setAttribute('aria-current', 'page');
    else tab.removeAttribute('aria-current');
  }
  document.querySelector(`[name="unit"][value="${place.unit}"]`).checked = true;
}
window.addEventListener('hashchange', async () => {
  readAddress();
  showPlace();
  await load();
});

$('nav').addEventListener('click', (event) => {
  const { view } = event.target.dataset;
  if (view) go({ view });
});
$('unit').addEventListener('change', (event) => go({ unit: event.target.value }));
$('previous').addEventListener('click', () => data && go({ date: data.report.previous }));
$('next').addEventListener('click', () => data && go({ date: data.report.next }));
$('this-period').addEventListener('click', () => go({ date: status.date }));
$('period').addEventListener('click', () => $('date').showPicker());
$('date').addEventListener('change', () => $('date').value && go({ date: $('date').value }));
$('import').addEventListener('click', () => { location.href = 'import.html'; });
$('move').addEventListener('click', () => { location.href = 'move.html'; });
if (navigator.platform.startsWith('Mac')) {
  $('setup-text').textContent = 'Run this once in Terminal. Then reload this page.';
  $('setup-command').textContent = 'sh ~/Kairos/setup.sh';
  $('setup-linux').hidden = true;
}
$('add').addEventListener('click', () => openDay(status.date));

// Details on hover, or on focus with the keyboard. The first line is a heading.

function showTip(event) {
  const target = event.target.closest?.('[data-tip]');
  const tip = $('tip');
  if (!target || (event.type === 'focusin' && !target.matches(':focus-visible'))) {
    tip.hidePopover();
    return;
  }
  const [heading, ...lines] = target.dataset.tip.split('\n');
  tip.replaceChildren(element('strong', '', heading), ...lines.map((line) => element('div', '', line)));
  // Showing it again puts it above a dialog that was opened later.
  tip.hidePopover();
  tip.showPopover();
  const box = target.getBoundingClientRect();
  const left = box.left + box.width / 2 - tip.offsetWidth / 2;
  tip.style.left = `${Math.max(8, Math.min(left, document.documentElement.clientWidth - tip.offsetWidth - 8))}px`;
  const above = box.top - tip.offsetHeight - 8;
  tip.style.top = `${Math.max(8, above >= 8 ? above : Math.min(box.bottom + 8, window.innerHeight - tip.offsetHeight - 8))}px`;
}
document.addEventListener('pointerover', showTip);
document.addEventListener('focusin', showTip);
for (const type of ['focusout', 'pointerdown', 'scroll']) {
  document.addEventListener(type, () => $('tip').hidePopover(), { passive: true });
}

// What a day or an entry says

const liveWorked = (date) => (date === status.date ? dayState(status, chosenLunch).running.worked : 0);
const workedOn = (entry) => entry.workedSeconds + liveWorked(entry.date);
const isFree = (entry) => !entry.targetSeconds;
const doneOn = (entry) => isDone(workedOn(entry), entry.leaveSeconds, entry.targetSeconds);

function describeDay(entry) {
  const worked = workedOn(entry);
  const difference = worked + entry.leaveSeconds - entry.targetSeconds;
  return [
    longDate(entry.date),
    entry.holiday && describeHoliday(entry.holiday),
    `${formatHours(worked)} worked${entry.targetSeconds ? ` of ${formatHours(entry.targetSeconds)}` : ''}`,
    ...entry.leave.map(describeLeave),
    ...entry.sessions.map((session) => [`${showTime(session.start)} to ${endOf(session)}`, session.project].filter(Boolean).join(', ')),
    doneOn(entry) && 'Planned hours done',
    entry.date < status.date && entry.targetSeconds && describeDifference(difference),
  ].filter(Boolean).join('\n');
}
const holidayClass = (holiday) => (holiday.kind === 'own' ? 'holiday own' : 'holiday');
const describeHoliday = ({ name, off }) =>
  `${name}${{ 0: ', a normal work day', 1: '' }[off] ?? ', half a day free'}`;
function describeDifference(seconds) {
  if (Math.abs(seconds) < 60) return 'Exactly as planned';
  return `${formatHours(Math.abs(seconds))} ${seconds > 0 ? 'more' : 'less'} than planned`;
}
// A full day of leave on a free day, such as a holiday, uses nothing.
const isNeeded = (leave) => leave.seconds > 0;
// Leave can be worked instead, and then only the rest is used.
const workedInstead = (leave) => !leave.fullDay && leave.bookedSeconds - leave.seconds >= 60;
const lengthOf = (leave) => (workedInstead(leave)
  ? `${formatHours(leave.seconds)} of ${formatHours(leave.bookedSeconds)}` : formatHours(leave.seconds));
const describeLeave = (leave) =>
  `${leave.label}, ${leave.fullDay ? 'full day' : leave.start ? showSpan(leave.start, leave.end) : lengthOf(leave)}`;
const endOf = (session) => (session.end ? `${showTime(session.end)}${session.nextDay ? ' next day' : ''}` : 'now');
const describeBreak = (pause) =>
  `${pause.kind === 'lunch' ? 'Lunch' : 'Break'} ${showTime(pause.start)} to ${pause.end ? `${showTime(pause.end)}, ${pause.minutes} min` : 'now'}`;

// Places a session and its breaks on the minutes of its day. Past midnight the
// minutes go on counting.
function minutesOf(session, nowMinutes) {
  const start = toMinutes(session.start);
  const end = session.end ? toMinutes(session.end) + (session.nextDay ? DAY_MINUTES : 0) : nowMinutes ?? start;
  const later = (time) => toMinutes(time) + (toMinutes(time) < start ? DAY_MINUTES : 0);
  return {
    session,
    start,
    end: Math.max(start, end),
    gaps: session.breaks.map((pause) => ({
      start: later(pause.start), end: pause.end ? later(pause.end) : Math.max(start, end),
    })),
  };
}
function workedIn({ session, start, end }) {
  return (end - start - session.lunchMinutes - session.breakMinutes) * 60;
}
function describeSession(block) {
  const { session } = block;
  return [
    `${showTime(session.start)} to ${endOf(session)}`,
    session.project,
    session.end && `${formatHours(workedIn(block))} worked`,
    session.end && session.lunchMinutes && `${session.lunchMinutes} min lunch`,
    ...session.breaks.filter((pause) => pause.kind === 'break' || !session.end).map(describeBreak),
    session.note,
  ].filter(Boolean).join('\n');
}
const nowOn = (date) => (date === status.date ? dayState(status, chosenLunch).nowMinutes : undefined);
const blocksOf = (entry) => entry.sessions
  .filter((session) => session.end || nowOn(entry.date) !== undefined)
  .map((session) => minutesOf(session, nowOn(entry.date)));
// Leave with times, such as a visit to the doctor, on the minutes of its day.
const timedLeave = (entry) => entry.leave.filter((leave) => leave.start)
  .map((leave) => ({ leave, start: toMinutes(leave.start), end: toMinutes(leave.end) }));

// Draws work, and leave with times, on a scale of hours that covers at least
// 8:00 to 18:00.
function drawStrip(strip, blocks, { labels = true, leaveAt, leave = [], done = false } = {}) {
  const all = [...blocks, ...leave];
  const from = Math.floor(Math.min(480, ...all.map((block) => block.start)) / 120) * 120;
  const to = Math.ceil(Math.max(1080, leaveAt ?? 0, ...all.map((block) => block.end)) / 120) * 120;
  const bar = (className, start, end) => {
    const node = element('i', className);
    node.style.left = `${((start - from) / (to - from)) * 100}%`;
    if (end !== undefined) node.style.width = `${(Math.max(0, end - start) / (to - from)) * 100}%`;
    return node;
  };
  const nodes = [element('i', 'track')];
  for (const block of blocks) {
    const work = bar('work', block.start, block.end);
    if (labels) work.dataset.tip = describeSession(block);
    nodes.push(work, ...block.gaps.map((gap) => bar('gap', gap.start, gap.end)));
  }
  for (const block of leave) {
    const node = bar('leave', block.start, block.end);
    if (labels) node.dataset.tip = `${describeLeave(block.leave)}\n${formatHours(block.leave.seconds)}`;
    nodes.push(node);
  }
  if (leaveAt) nodes.push(bar('leave-at', leaveAt));
  if (labels) {
    for (let minutes = from; minutes <= to; minutes += 120) {
      const label = element('span', '', `${hours12 ? (minutes / 60) % 12 || 12 : (minutes / 60) % 24}`);
      label.style.left = `${((minutes - from) / (to - from)) * 100}%`;
      nodes.push(label);
    }
  }
  strip.classList.toggle('done', done);
  strip.setAttribute('aria-hidden', 'true');
  strip.replaceChildren(...nodes);
}

// Today

function renderToday() {
  const { active } = status;
  const forgotten = Boolean(active && !active.today);
  const onBreak = active?.onBreakSince && active.breaks.at(-1);
  const since = showTime(active?.start.slice(11, 16));
  if (!active) $('state').textContent = 'Not working';
  else if (forgotten) $('state').textContent = `Still running since ${formatDate(active.start.slice(0, 10), { weekday: 'long' })}, ${since}`;
  else if (onBreak) $('state').textContent = `${onBreak.kind === 'lunch' ? 'At lunch' : 'On a break'} since ${showTime(onBreak.start)}`;
  else $('state').textContent = `Working since ${since}`;
  if (active?.project) $('state').textContent += `, ${active.project}`;
  $('state').classList.toggle('on', Boolean(active));

  $('projects').replaceChildren(...status.projects.map((name) => new Option(name)));
  $('project-row').hidden = forgotten || !status.projects.length;
  $('project').value = active?.project ?? '';
  $('project-switch').hidden = true;
  $('back').hidden = !onBreak || forgotten;
  $('break-buttons').hidden = !active || forgotten || Boolean(onBreak);
  $('submit').className = $('back').hidden ? 'primary' : 'secondary';
  $('at').value = '';
  $('at').required = forgotten;
  $('at-row').hidden = !forgotten;
  $('at-label').textContent = active ? 'Stopped at' : 'Started at';
  $('at-toggle').hidden = forgotten;
  $('at-toggle').textContent = active ? 'Stopped earlier?' : 'Forgot to start? Enter the time';
  tick();
}

function tick() {
  if (!status) return;
  const { active } = status;
  const { running, today, week, nowMinutes, note, parts, minutesLeft, balance, done } = dayState(status, chosenLunch);
  $('worked-today').textContent = formatHours(today);
  $('note').textContent = note;
  $('note').classList.toggle('ticked', done);
  $('parts').textContent = parts;
  const [limit] = checkLimits(status, chosenLunch).hints;
  $('limit-hint').hidden = !limit;
  $('limit-hint').textContent = limit?.line ?? '';
  $('back').textContent = `Back to work, ${formatHours(running.pause)} so far`;
  labelSubmit();
  $('mini').textContent = [$('state').textContent, formatHours(today), active && note].filter(Boolean).join(' · ');
  document.title = active?.today ? `${formatHours(today)} · Kairos` : 'Kairos';

  const blocks = status.sessions.filter((session) => session.end || nowMinutes !== undefined)
    .map((session) => minutesOf(session, nowMinutes));
  const leaveAt = minutesLeft > 0 ? nowMinutes + minutesLeft : undefined;
  // Redrawing would close the details under the pointer.
  if (!$('today-strip').matches(':hover')) drawStrip($('today-strip'), blocks, { leaveAt, done });

  const live = liveWeek(status, status.week, status.weekPlan, running.worked);
  const goalSeconds = status.goalSeconds + live.plan.goalSeconds - status.weekPlan.goalSeconds;
  $('week-worked').textContent = `${formatHours(week)} this week`;
  $('week-goal').textContent = `of ${formatHours(goalSeconds)}`;
  $('week-left').textContent = week < goalSeconds
    ? `${formatHours(Math.ceil((goalSeconds - week) / 60) * 60)} left`
    : `${formatHours(week - goalSeconds)} over`;
  $('balance').firstElementChild.textContent = formatDifference(balance);
  $('balance').dataset.tip = describeBalance();
  const weekDone = isDone(week, 0, goalSeconds);
  $('week-left').classList.toggle('ticked', weekDone);
  $('week-meter').classList.toggle('done', weekDone);
  // Past the goal, the bar is the whole week and its end is what is over.
  const [reached, over] = $('week-meter').children;
  reached.style.width = `${!goalSeconds ? 100 : weekDone ? (goalSeconds / week) * 100 : (week / goalSeconds) * 100}%`;
  over.style.width = weekDone ? `${(1 - goalSeconds / week) * 100}%` : 0;
}

function describeBalance() {
  const { since, openingMinutes, emptyDays } = status.balance;
  return [
    'Overtime balance',
    `Since ${formatDate(since, { day: 'numeric', month: 'long', year: 'numeric' })}`,
    openingMinutes && `${formatDifference(openingMinutes * 60)} carried over`,
    emptyDays && `${plural(emptyDays, 'planned day')} without an entry, counted as minus`,
    'You can change where it starts in Settings',
  ].filter(Boolean).join('\n');
}

function labelSubmit() {
  const at = timeIn('at');
  $('submit').textContent = `${status.active ? 'End work' : 'Start work'}${at ? ` at ${showTime(at)}` : ''}`;
}
$('at').addEventListener('change', labelSubmit);
$('at-toggle').addEventListener('click', () => {
  $('at-row').hidden = false;
  $('at-toggle').hidden = true;
  $('at').focus();
});
for (const node of document.querySelectorAll('[data-break]')) {
  node.addEventListener('click', () => change({ action: 'startBreak', break: { kind: node.dataset.break } }));
}
$('back').addEventListener('click', () => change({ action: 'endBreak' }));
$('clock').addEventListener('submit', (event) => {
  event.preventDefault();
  const at = timeIn('at');
  change(status.active
    ? { action: 'stop', id: status.active.id, at, lunchMinutes: chosenLunch ?? USUAL_LUNCH }
    : { action: 'start', at, project: $('project').value.trim() });
});
$('project').addEventListener('input', () => {
  $('project-switch').hidden = !status.active || $('project').value.trim() === status.active.project;
});
function switchProject() {
  change({
    action: 'switchProject',
    id: status.active.id,
    project: $('project').value.trim(),
    whole: false,
    lunchMinutes: chosenLunch ?? USUAL_LUNCH,
  });
}
$('project-switch').addEventListener('click', switchProject);
$('project').addEventListener('keydown', (event) => {
  // Enter would end the work.
  if (event.key !== 'Enter' || !status.active) return;
  event.preventDefault();
  if (!$('project-switch').hidden) switchProject();
});

// The chosen period

// Work on a day of leave gives leave back. Kairos counts that for ended work, and
// this for the running session.
function updateToday() {
  const today = data.days.find((entry) => entry.date === status.date);
  if (!today) return;
  const { leave, used } = liveLeave(status, liveWorked(status.date));
  today.leave = leave;
  today.leaveSeconds = used;
}

function render() {
  updateToday();
  showPlace();
  $('period').textContent = data.report.label;
  $('date').value = place.date;
  $('this-period').disabled = status.date >= data.from && status.date <= data.to;
  ({ overview: renderOverview, calendar: renderCalendar, entries: renderEntries, patterns: renderPatterns })[place.view]();
}

const inMonths = (days) => Object.values(Object.groupBy(days, (entry) => entry.date.slice(0, 7)));
const inWeeks = (days) => Object.values(Object.groupBy(days, (entry) => shiftDate(entry.date, -weekday(entry.date))));

function renderOverview() {
  const { days } = data;
  renderFigures();
  drawHours();
  drawBalance();
  renderProjects();
  drawTimes($('times'), place.unit === 'year' ? inWeeks(days).map(usualWeek) : days.map(timesOfDay));
  $('times-title').textContent = place.unit === 'year' ? 'When you worked, average for each week' : 'When you worked';
  renderLeave();
  renderLimits();
}

function renderFigures() {
  const { days, report } = data;
  const worked = sum(days, workedOn);
  // Days off lower the hours to work in a week. The plan next to the chart shows how.
  const plan = report.weekPlan?.off.length
    ? liveWeek(status, days, report.weekPlan, liveWorked(status.date)).plan : undefined;
  const planned = sum(days, (entry) => entry.targetSeconds);
  const leave = sum(days, (entry) => entry.leaveSeconds);
  // The running day is not over, so it would pull the average down.
  const daily = report.total.days ? report.total.workedSeconds / report.total.days : undefined;
  const left = plan ? plan.goalSeconds - worked : planned - worked - leave;
  const reached = left < 60 && worked >= 60;

  const figure = (name, value, detail, ticked) => {
    const node = element('div');
    const term = element('dt', '', name);
    node.append(term, element('dd', 'value', value), element('dd', ticked ? 'detail ticked' : 'detail', detail));
    return node;
  };
  const figures = [
    figure('Worked', formatHours(worked), `on ${plural(days.filter((entry) => workedOn(entry) > 0).length, 'day')}`),
    // The overtime says how a finished period went.
    figure(plan ? 'To work' : 'Planned', formatHours(plan ? plan.goalSeconds : planned), (data.to < status.date && !reached) || !planned
      ? `on ${plural(plan ? plan.days.length : days.filter((entry) => entry.targetSeconds).length, 'day')}`
      : left >= 60 ? `${formatHours(Math.ceil(left / 60) * 60)} to go` : plan && !plan.goalSeconds ? 'all days are off' : 'reached',
    reached && planned > 0),
  ];
  if (report.overtime) {
    const { changeSeconds, balanceSeconds, until } = report.overtime;
    figures.push(figure('Overtime', formatDifference(changeSeconds),
      `balance ${formatDifference(balanceSeconds)} on ${formatDate(until, { day: 'numeric', month: 'short' })}`));
  }
  if (daily !== undefined) {
    const difference = averageBefore === undefined ? 0 : daily - averageBefore;
    figures.push(figure('Average day', formatHours(daily), averageBefore === undefined ? 'finished days'
      : Math.abs(difference) < 60 ? `same as the ${place.unit} before`
        : `${formatHours(Math.abs(difference))} ${difference > 0 ? 'longer' : 'shorter'} than the ${place.unit} before`));
  }
  if (leave) figures.push(figure('Leave', formatHours(leave), report.leave.map((type) => type.label.toLowerCase()).join(', ')));
  if (report.total.lunchSeconds + report.total.breakSeconds) {
    figures.push(figure('Lunch and breaks', formatHours(report.total.lunchSeconds + report.total.breakSeconds),
      `${formatHours(report.total.lunchSeconds)} lunch, ${formatHours(report.total.breakSeconds)} breaks`));
  }
  $('figures').replaceChildren(...figures);
  $('plan-section').hidden = !plan;
  if (plan) drawPlan(plan);
}

// Shows how days off change the hours to work in a week, in the words of the popup.
function drawPlan(plan) {
  const { worked, left, days } = restOfWeek(plan, data.days, status.date, liveWorked(status.date));
  const line = (className, name, value) => {
    const row = element('div', className);
    row.append(element('dt', '', name), element('dd', '', value));
    return row;
  };
  const weekdayOf = (date) => formatDate(date, { weekday: 'short' });
  const roundUp = (seconds) => formatHours(Math.ceil(seconds / 60) * 60);
  const lines = [line('', 'Planned', formatHours(plan.plannedSeconds))];
  for (const { kind, label, seconds, dates } of plan.off) {
    const row = line(`off ${kind}`, `${label}, ${dates.map(weekdayOf).join(', ')}`, `−${formatHours(seconds)}`);
    if (kind === 'time_off') row.dataset.tip = 'Time off\nNothing to work, but it uses up overtime';
    lines.push(row);
  }
  lines.push(line('total', 'To work', formatHours(plan.goalSeconds)), line('', 'Worked', formatHours(worked)));
  const allOff = !plan.goalSeconds && worked < 60;
  if (data.to >= status.date && !allOff) {
    lines.push(worked >= plan.goalSeconds ? line('total ticked-name', 'Over this week', formatHours(worked - plan.goalSeconds))
      : line('total', 'Still to work', roundUp(left)));
    if (days.length && data.from <= status.date) {
      const each = element('div', 'each');
      const texts = days.length === 1
        ? [`All of it ${days[0].date === status.date ? 'today' : `on ${formatDate(days[0].date, { weekday: 'long' })}`}`]
        : days.map(({ date, seconds }) => `${date === status.date ? 'Today' : weekdayOf(date)} ${roundUp(seconds)}`);
      each.append(...texts.map((text) => element('dd', '', text)));
      each.dataset.tip = 'To reach the hours of the week\nToday includes what you have already worked';
      lines.push(each);
    }
  }
  $('plan').replaceChildren(...lines);
}

// Draws columns on a scale. Each column has a name, a tip, an action and marks,
// and a mark has a class and reaches from a value to another.
function drawColumns(plot, columns, { from = 0, to, step, format, down = false }) {
  const position = (value) => `${((value - from) / (to - from)) * 100}%`;
  const edge = down ? 'top' : 'bottom';
  const scale = element('div', 'area scale');
  const area = element('div', 'area');
  for (let value = from; value <= to; value += step) {
    const label = element('span', '', format(value));
    label.style[edge] = position(value);
    if (down) label.style.translate = '0 -50%';
    const line = element('div', value === 0 && from < 0 ? 'grid zero' : 'grid');
    line.style[edge] = position(value);
    scale.append(label);
    area.append(line);
  }
  const body = element('div', 'columns');
  const names = element('div', `names${columns.length > 14 ? ' dense' : ''}`);
  for (const column of columns) {
    const node = button(column.now ? 'now' : '', undefined, column.open);
    node.dataset.tip = column.tip;
    node.setAttribute('aria-label', column.tip.replaceAll('\n', ', '));
    for (const mark of column.marks) {
      const bar = element(mark.line ? 'b' : 'i', mark.kind);
      bar.style[edge] = position(mark.from);
      if (!mark.line) bar.style.height = `calc(${((mark.to - mark.from) / (to - from)) * 100}% - ${mark.space ?? 0}px)`;
      if (mark.space) bar.style[`margin${down ? 'Top' : 'Bottom'}`] = `${mark.space}px`;
      if (mark.text) bar.append(...mark.text);
      node.append(bar);
    }
    body.append(node);
    names.append(element('span', [column.now && 'now', column.off && 'off', column.ticked && 'ticked'].filter(Boolean).join(' '), column.name));
  }
  area.append(body);
  plot.replaceChildren(scale, area, names);
}

function columnName(entry) {
  if (place.unit === 'week') return formatDate(entry.date, { weekday: 'short', day: 'numeric' });
  return String(Number(entry.date.slice(8)));
}

function drawHours() {
  const { days } = data;
  const bars = place.unit === 'year'
    ? inMonths(days).map((month) => {
      const { date } = month[0];
      const total = (value) => sum(month, value);
      const [worked, leave, planned] = [total(workedOn), total((d) => d.leaveSeconds), total((d) => d.targetSeconds)];
      return {
        name: formatDate(date, { month: 'short' }),
        now: status.date.startsWith(date.slice(0, 7)),
        tip: [formatDate(date, { month: 'long', year: 'numeric' }), `${formatHours(worked)} worked`,
          leave && `${formatHours(leave)} leave`, `${formatHours(planned)} planned`,
          isDone(worked, leave, planned) && 'Planned hours done',
          month.at(-1).date < status.date && describeDifference(worked + leave - planned)].filter(Boolean).join('\n'),
        open: () => go({ unit: 'month', date }),
        worked, leave, planned, done: isDone(worked, leave, planned),
      };
    })
    : days.map((entry) => ({
      name: columnName(entry),
      now: entry.date === status.date,
      off: isFree(entry),
      tip: describeDay(entry),
      open: () => openDay(entry.date),
      worked: workedOn(entry), leave: entry.leaveSeconds, planned: entry.targetSeconds, holiday: entry.holiday,
      done: doneOn(entry),
    }));

  const longest = Math.max(3600, ...bars.map((bar) => Math.max(bar.worked + bar.leave, bar.planned))) / 3600;
  const step = [1, 2, 4, 5, 10, 20, 25, 50, 100].find((size) => longest / size <= 6) ?? 200;
  drawColumns($('hours'), bars.map((bar) => {
    // What is over the plan goes on top, also above leave.
    const above = Math.min(bar.worked, bar.worked + bar.leave - bar.planned);
    const over = bar.done && above >= 60 ? above : 0;
    const [work, withLeave, all] = [bar.worked - over, bar.worked - over + bar.leave, bar.worked + bar.leave].map((seconds) => seconds / 3600);
    const base = bar.worked - over >= 60;
    return {
      ...bar,
      marks: [
        base && { kind: `${bar.done ? 'done' : 'work'}${bar.leave || over ? '' : ' end'}`, from: 0, to: work },
        bar.leave >= 60 && { kind: `leave${over ? '' : ' end'}`, from: work, to: withLeave, space: base ? 2 : 0 },
        over && { kind: 'over end', from: withLeave, to: all, space: withLeave ? 2 : 0 },
        // A free holiday has no hours, so this only marks the day.
        bar.holiday?.off && all < 1 / 60 && { kind: `${holidayClass(bar.holiday)} end`, from: 0, to: step / 4 },
        bar.planned && { kind: 'target', line: true, from: bar.planned / 3600 },
      ].filter(Boolean),
    };
  }), { to: Math.ceil(longest / step) * step, step, format: (value) => `${value} h` });

  $('hours-title').textContent = place.unit === 'year' ? 'Hours each month' : 'Hours each day';
  const done = bars.some((bar) => bar.done);
  drawKey($('hours-key'), [(!done || bars.some((bar) => bar.worked >= 60 && !bar.done)) && 'Worked', done && 'Hours done',
    $('hours').querySelector('.over') && 'Over the plan', bars.some((bar) => bar.leave) && 'Leave', ...(place.unit === 'year' ? [] : holidayNames(days)), 'Planned']);
}

function holidayNames(days) {
  const has = (kind) => days.some((entry) => entry.holiday?.off && entry.holiday.kind === kind);
  return [has('public') && 'Holiday', has('own') && 'Own holiday'];
}
function drawKey(key, names) {
  const classes = { 'Own holiday': 'own', 'Hours done': 'done', 'Over the plan': 'over' };
  key.hidden = names.filter(Boolean).length < 2;
  key.replaceChildren(...names.filter(Boolean).map((name) => element('span', classes[name] ?? name.toLowerCase(), name)));
}

// The projects cover finished work, as the report does.
function renderProjects() {
  const { projects, total } = data.report;
  $('projects-section').hidden = !projects.length;
  const longest = Math.max(1, ...projects.map((row) => row.workedSeconds));
  $('project-table').tBodies[0].replaceChildren(...projects.map((project) => {
    const row = element('tr');
    const bar = element('i');
    bar.style.width = `${(project.workedSeconds / longest) * 100}%`;
    const bars = element('td');
    bars.append(bar);
    row.append(element('td', '', project.label), bars, element('td', 'number', String(project.days)),
      element('td', 'number', formatHours(project.workedSeconds)),
      element('td', 'number', `${Math.round((project.workedSeconds / Math.max(1, total.workedSeconds)) * 100)}%`));
    return row;
  }));
}

// The balance after each week of the year, as a line around zero.
function drawBalance() {
  const year = data.to.slice(0, 4);
  // A week belongs to the year that its Thursday is in.
  const weeks = balanceWeeks.filter((week) => shiftDate(week.monday, 3).startsWith(year));
  $('balance-section').hidden = !weeks.length;
  if (!weeks.length) return;
  $('balance-title').textContent = `Overtime balance in ${year}`;
  const hours = weeks.map((week) => week.seconds / 3600);
  const [low, high] = [Math.min(0, ...hours), Math.max(0, ...hours)];
  const step = [1, 2, 5, 10, 20, 50, 100].find((size) => (high - low) / size <= 4) ?? 200;
  const from = Math.floor(low / step) * step;
  const to = Math.max(from + step, Math.ceil(high / step) * step);
  let month;
  drawColumns($('balance-chart'), weeks.map((week, i) => {
    const name = formatDate(week.monday, { month: 'short' });
    const first = name !== month;
    month = name;
    return {
      name: weeks.length <= 8 ? formatDate(week.monday, { day: 'numeric', month: 'short' }) : first ? name : '',
      now: place.unit !== 'year' && week.monday <= data.to && shiftDate(week.monday, 6) >= data.from,
      tip: `${week.label}\nBalance ${formatDifference(week.seconds)}\n${formatDifference(week.changeSeconds)} this week`,
      open: () => go({ unit: 'week', date: week.monday }),
      marks: i === weeks.length - 1 ? [{ kind: 'last', line: true, from: hours[i] }] : [],
    };
  }), { from, to, step, format: (value) => `${value < 0 ? '−' : ''}${Math.abs(value)} h` });

  const x = (i) => ((i + 0.5) / hours.length) * 100;
  const y = (value) => ((to - value) / (to - from)) * 100;
  const line = hours.map((value, i) => `${x(i)} ${y(value)}`).join(' L ');
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('viewBox', '0 0 100 100');
  svg.setAttribute('preserveAspectRatio', 'none');
  for (const [name, d] of [['fill', `M ${x(0)} ${y(0)} L ${line} L ${x(hours.length - 1)} ${y(0)} Z`], ['line', `M ${line}`]]) {
    const path = document.createElementNS('http://www.w3.org/2000/svg', 'path');
    path.setAttribute('class', name);
    path.setAttribute('d', d);
    svg.append(path);
  }
  const area = $('balance-chart').querySelector('.columns').parentElement;
  area.insertBefore(svg, area.querySelector('.columns'));
}

function timesOfDay(entry) {
  return {
    name: columnName(entry), now: entry.date === status.date, off: isFree(entry),
    tip: describeDay(entry), open: () => openDay(entry.date), blocks: blocksOf(entry), leave: timedLeave(entry),
  };
}

function usualTimes(days) {
  const worked = days.map(blocksOf).filter((blocks) => blocks.length);
  if (!worked.length) return undefined;
  return {
    start: average(worked.map((blocks) => Math.min(...blocks.map((block) => block.start)))),
    end: average(worked.map((blocks) => Math.max(...blocks.map((block) => block.end)))),
  };
}

function usualWeek(week) {
  const [first, last] = [week[0].date, week.at(-1).date];
  const usual = usualTimes(week);
  const newMonth = week.find((entry) => entry.date.endsWith('-01'));
  return {
    name: newMonth ? formatDate(newMonth.date, { month: 'short' }) : '',
    now: status.date >= first && status.date <= last,
    tip: [`${formatDate(first, { day: 'numeric', month: 'short' })} to ${formatDate(last, { day: 'numeric', month: 'short' })}`,
      `${formatHours(sum(week, workedOn))} worked`,
      usual && `Usually ${showMinutes(usual.start)} to ${showMinutes(usual.end)}`].filter(Boolean).join('\n'),
    open: () => go({ unit: 'week', date: first }),
    blocks: usual ? [{ ...usual, gaps: [] }] : [],
  };
}

function timeScale(columns) {
  const blocks = columns.flatMap((column) => [...column.blocks, ...column.leave ?? []]);
  return {
    from: Math.floor(Math.min(480, ...blocks.map((block) => block.start)) / 120) * 120,
    to: Math.ceil(Math.max(1080, ...blocks.map((block) => block.end)) / 120) * 120,
    step: 120,
    format: showHour,
    down: true,
  };
}

function drawTimes(plot, columns) {
  drawColumns(plot, columns.map((column) => ({
    ...column,
    marks: [
      ...column.blocks.flatMap((block) => [
        { kind: 'work span', from: block.start, to: block.end },
        ...block.gaps.map((gap) => ({ kind: 'gap', from: gap.start, to: gap.end })),
      ]),
      ...(column.leave ?? []).map((block) => ({ kind: 'leave span', from: block.start, to: block.end })),
    ],
  })), timeScale(columns));
}

function renderLeave() {
  const rows = [];
  for (const entry of data.days) {
    for (const leave of entry.leave.filter(isNeeded)) {
      const last = rows.at(-1);
      // Days of the same leave in a row, or over a weekend, are one line.
      const between = last && data.days.filter((other) => other.date > last.to && other.date < entry.date);
      if (last && last.entry.label === leave.label && last.entry.note === leave.note && last.entry.fullDay && leave.fullDay && between.every(isFree)) {
        last.to = entry.date;
        last.seconds += leave.seconds;
        last.days += 1;
      } else {
        rows.push({ entry: leave, from: entry.date, to: entry.date, seconds: leave.seconds, days: 1 });
      }
    }
  }
  const short = (date) => formatDate(date, { weekday: 'short', day: 'numeric', month: 'short' });
  $('leave-list').replaceChildren(...rows.map((row) => {
    const item = element('li');
    item.append(element('span', 'dot', row.entry.label),
      element('strong', '', row.entry.fullDay ? plural(row.days, 'day') : formatHours(row.seconds)),
      element('small', '', [row.from === row.to ? short(row.from) : `${short(row.from)} to ${short(row.to)}`,
        row.entry.start && showSpan(row.entry.start, row.entry.end), row.entry.note].filter(Boolean).join(' · ')));
    return item;
  }));
  if (!rows.length) {
    const item = element('li');
    item.append(element('span', 'muted', `None this ${place.unit}`));
    $('leave-list').append(item);
  }
}

// Days and weeks over a work time limit. A month or year has one line for each kind.
function renderLimits() {
  const hints = data.limitHints ?? [];
  const short = (date) => formatDate(date, { weekday: 'short', day: 'numeric', month: 'short' });
  const when = (hint) => (['week', 'average'].includes(hint.kind) ? `Week from ${short(hint.date)}` : short(hint.date));
  const groups = place.unit !== 'week' ? Object.values(Object.groupBy(hints, (hint) => describeLimit(hint).name)) : hints.map((hint) => [hint]);
  $('limits-section').hidden = !status.limits;
  $('limit-list').replaceChildren(...groups.map((group) => {
    const { name, value, detail } = describeLimit(group[0]);
    const item = element('li');
    if (place.unit === 'week' || group.length === 1) {
      item.append(element('span', '', name), element('strong', '', value), element('small', '', `${when(group[0])} · ${detail}`));
      return item;
    }
    const weekly = ['week', 'average'].includes(group[0].kind);
    const last = group.length > 5 ? `, last on ${short(group.at(-1).date)}` : '';
    const dates = group.length > 5 ? `First on ${short(group[0].date)}${last}` : group.map((hint) => short(hint.date)).join(', ');
    item.append(element('span', '', name), element('strong', '', plural(group.length, weekly ? 'week' : 'day')), element('small', '', dates));
    return item;
  }));
  $('limit-note').classList.toggle('ticked', !hints.length);
  $('limit-note').textContent = hints.length
    ? 'Hints to look back on, not legal advice.'
    : `Nothing over your limits this ${place.unit}`;
}

// Calendar: hours of a week, days of a month, or months of a year

function renderCalendar() {
  const body = $('calendar-body');
  body.className = place.unit === 'week' ? 'week-grid' : place.unit;
  const { days } = data;
  const done = days.some(doneOn);
  drawKey($('calendar-key'), [(!done || days.some((entry) => workedOn(entry) >= 60 && !doneOn(entry))) && 'Worked', done && 'Hours done', days.some((entry) => entry.leave.length) && 'Leave', ...holidayNames(days)]);
  if (place.unit === 'week') body.replaceChildren(weekGrid(days));
  else if (place.unit === 'month') body.replaceChildren(...monthCells(days));
  else body.replaceChildren(...inMonths(days).map(smallMonth));
}

function weekGrid(days) {
  const plot = element('div', 'plot');
  const columns = days.map((entry) => ({ ...timesOfDay(entry), entry }));
  const scale = timeScale(columns);
  scale.step = 60;
  drawColumns(plot, columns.map((column) => {
    const { entry } = column;
    const marks = column.blocks.flatMap((block) => [
      { kind: `${doneOn(entry) ? 'done' : 'work'} span`, from: block.start, to: block.end, text: block.end - block.start < 45 ? undefined : [
        element('strong', '', `${showTime(block.session.start)} to ${endOf(block.session)}`), [block.session.project, block.session.note].filter(Boolean).join(' · ')] },
      ...block.gaps.map((gap) => ({ kind: 'gap', from: gap.start, to: gap.end })),
    ]);
    marks.push(...column.leave.map(({ leave, start, end }) => ({
      kind: 'leave span', from: start, to: end, text: end - start < 45 ? undefined : [element('strong', '', leave.label), showSpan(leave.start, leave.end)],
    })));
    // Leave without times goes where there is nothing else.
    const taken = [...column.blocks, ...column.leave];
    const top = Math.max(scale.from, ...taken.map((block) => block.end));
    const off = [...entry.leave.filter((leave) => isNeeded(leave) && !leave.start).map((leave) => ({ kind: 'leave span', text: describeLeave(leave), seconds: leave.fullDay ? entry.targetSeconds : leave.seconds })),
      ...(entry.holiday?.off ? [{ kind: `${holidayClass(entry.holiday)} span`, text: entry.holiday.name, seconds: 3600 }] : [])];
    let from = taken.length ? top : Math.max(scale.from, 480);
    for (const block of off) {
      const to = Math.min(scale.to, from + Math.max(60, block.seconds / 60));
      if (to > from) marks.push({ kind: block.kind, from, to, space: 2, text: [element('strong', '', block.text)] });
      from = to;
    }
    return { ...column, ticked: doneOn(entry), name: `${column.name}${workedOn(entry) >= 60 ? ` · ${formatHours(workedOn(entry))}` : ''}`, marks };
  }), scale);
  return plot;
}

function monthCells(days) {
  const cells = [element('span', 'name corner')];
  for (const i of [0, 1, 2, 3, 4, 5, 6]) cells.push(element('span', 'name', nameOfDay(i, 'short')));
  for (const week of inWeeks(days)) {
    const total = element('p', 'week-total', 'Week');
    // A week that continues in another month is not all here.
    const done = week.length === 7 && isDone(sum(week, workedOn), sum(week, (entry) => entry.leaveSeconds), sum(week, (entry) => entry.targetSeconds));
    total.append(element('strong', done ? 'ticked' : '', formatHours(sum(week, workedOn))));
    cells.push(total);
    for (const entry of week) {
      const cell = button([isFree(entry) && 'free', entry.date === status.date && 'now'].filter(Boolean).join(' '), undefined, () => openDay(entry.date));
      cell.style.gridColumn = weekday(entry.date) + 2;
      // Without the week totals, a narrow page has one column less.
      if (matchMedia('(max-width: 720px)').matches) cell.style.gridColumn = weekday(entry.date) + 1;
      cell.dataset.tip = describeDay(entry);
      cell.append(element('span', 'number', String(Number(entry.date.slice(8)))));
      if (workedOn(entry) >= 60) cell.append(element('span', doneOn(entry) ? 'hours ticked' : 'hours', formatHours(workedOn(entry))));
      if (entry.holiday) cell.append(element('span', `off ${entry.holiday.off ? holidayClass(entry.holiday) : 'worked'}`, entry.holiday.name));
      cell.append(...entry.leave.filter(isNeeded).map((leave) => element('span', 'off', leave.fullDay ? leave.label : `${leave.label} ${formatHours(leave.seconds)}`)));
      const [blocks, leave] = [blocksOf(entry), timedLeave(entry)];
      if (blocks.length || leave.length) {
        const strip = element('div', 'strip');
        drawStrip(strip, blocks, { labels: false, leave, done: doneOn(entry) });
        cell.append(strip);
      }
      cells.push(cell);
    }
  }
  return cells;
}

const shade = (part) => `color-mix(in oklab, var(--worked) ${Math.round(16 + 50 * Math.min(1, part))}%, var(--soft))`;

function smallMonth(days) {
  const month = element('section');
  month.style.marginTop = 0;
  const heading = element('h2');
  heading.append(button('', formatDate(days[0].date, { month: 'long' }), () => go({ unit: 'month', date: days[0].date })),
    element('span', '', formatHours(sum(days, workedOn))));
  const grid = element('div', 'days');
  const longest = Math.max(8 * 3600, ...data.days.map(workedOn));
  for (const entry of days) {
    const done = doneOn(entry);
    const cell = button([isFree(entry) && 'free', entry.date === status.date && 'now', done && 'done'].filter(Boolean).join(' '),
      String(Number(entry.date.slice(8))), () => openDay(entry.date));
    cell.style.gridColumn = weekday(entry.date) + 1;
    cell.dataset.tip = describeDay(entry);
    const worked = workedOn(entry);
    const fill = done ? 'var(--done)' : worked >= 60 ? shade(worked / longest)
      : entry.leaveSeconds ? 'var(--leave-label)' : entry.holiday?.off ? `var(--${entry.holiday.kind === 'own' ? 'own-holiday' : 'holiday-label'})` : undefined;
    if (fill) {
      cell.style.setProperty('--fill', fill);
      cell.style.setProperty('--on-fill', done ? 'var(--on-done)' : worked >= 60 ? 'var(--text)' : '#ffffff');
    }
    grid.append(cell);
  }
  month.append(heading, grid);
  return month;
}

// Entries

// Every entry of the period as a line, newest first.
function entryLines() {
  return data.days.flatMap((entry) => [
    ...entry.sessions.map((session) => {
      const running = !session.end;
      return {
        date: entry.date,
        kind: 'work',
        name: `${showTime(session.start)} to ${endOf(session)}`,
        type: 'Work',
        start: session.start,
        end: session.end,
        lunch: running ? 0 : session.lunchMinutes,
        breaks: session.breakMinutes,
        seconds: running ? liveWorked(entry.date) : workedIn(minutesOf(session)),
        note: session.note,
        project: session.project,
        changed: session.change,
        session,
      };
    }),
    ...entry.leave.map((leave) => ({
      date: entry.date, kind: 'leave', name: leave.start ? describeLeave(leave) : leave.label, type: leave.label,
      start: leave.start, end: leave.end, seconds: leave.seconds, note: leave.note,
    })),
  ]).reverse();
}

function renderEntries() {
  const words = $('search').value.toLowerCase().split(/\s+/).filter(Boolean);
  const kind = $('kind').value;
  const names = [...new Set(entryLines().map((line) => line.project).filter(Boolean))].sort((a, b) => a.localeCompare(b));
  const chosen = names.includes($('project-filter').value) ? $('project-filter').value : '';
  $('project-filter').replaceChildren(new Option('All projects', ''), ...names.map((name) => new Option(name)));
  $('project-filter').value = chosen;
  $('project-filter').hidden = !names.length;
  $('entry-table').classList.toggle('no-projects', !names.length);
  const lines = entryLines().filter((line) => {
    if (kind === 'changed' ? !line.changed : kind && line.kind !== kind) return false;
    if (chosen && line.project !== chosen) return false;
    const text = `${line.date} ${longDate(line.date)} ${line.name} ${line.project ?? ''} ${line.note}`.toLowerCase();
    return words.every((word) => text.includes(word));
  });
  const total = (name) => formatHours(sum(lines.filter((line) => line.kind === name), (line) => line.seconds));
  $('found').textContent = lines.length
    ? `${lines.length === 1 ? '1 entry' : `${lines.length} entries`} · ${[['work', 'worked'], ['leave', 'leave']]
      .filter(([name]) => lines.some((line) => line.kind === name)).map(([name, label]) => `${total(name)} ${label}`).join(' · ')}`
    : 'No entries found';
  $('entry-table').hidden = !lines.length;
  $('entry-table').tBodies[0].replaceChildren(...lines.map((line) => {
    const row = element('tr');
    const date = element('td');
    date.append(button('', formatDate(line.date, { weekday: 'short', day: 'numeric', month: 'short' })));
    const note = element('td', 'note', line.note);
    if (line.changed) note.append(element('span', 'muted', `${line.note ? ' · ' : ''}${{ added: 'added later', edited: 'edited' }[line.changed]}`));
    row.append(date, element('td', line.kind === 'leave' ? 'dot' : '', line.name), element('td', 'project', line.project),
      element('td', 'number', line.lunch ? `${line.lunch} min` : ''), element('td', 'number', line.breaks ? `${line.breaks} min` : ''),
      element('td', 'number', formatHours(line.seconds)), note);
    row.addEventListener('click', async () => {
      await openDay(line.date);
      if (line.session) openWorkForm(day.sessions.find((session) => session.id === line.session.id) ?? line.session);
    });
    return row;
  }));
}
$('search').addEventListener('input', renderEntries);
$('kind').addEventListener('change', renderEntries);
$('project-filter').addEventListener('change', renderEntries);

// Patterns

function renderPatterns() {
  // The running session is not over, so it says nothing about usual times.
  const days = data.days.map((entry) => ({ ...entry, sessions: entry.sessions.filter((session) => session.end) }));
  const byWeekday = [0, 1, 2, 3, 4, 5, 6].map((i) => days.filter((entry) => weekday(entry.date) === i && entry.sessions.length));
  renderHeat(byWeekday);

  $('weekdays').tBodies[0].replaceChildren(...byWeekday.map((list, i) => {
    const row = element('tr');
    const usual = usualTimes(list);
    const planned = data.days.filter((entry) => weekday(entry.date) === i && !entry.holiday?.off).at(-1)?.targetSeconds;
    row.append(element('td', '', nameOfDay(i, 'long')),
      element('td', '', usual ? showMinutes(usual.start) : '–'), element('td', '', usual ? showMinutes(usual.end) : '–'),
      element('td', 'number'), element('td', 'number', planned ? formatHours(planned) : '–'));
    row.cells[3].append(element('strong', '', usual ? formatHours(average(list.map((entry) => entry.workedSeconds))) : '–'));
    if (usual) row.dataset.tip = `${nameOfDay(i, 'long')}\n${plural(list.length, 'day')} in this ${place.unit}`;
    return row;
  }));

  const worked = days.filter((entry) => entry.sessions.length);
  const blocks = worked.flatMap((entry) => blocksOf(entry).map((block) => ({ ...block, date: entry.date })));
  const best = (list, value) => list.reduce((top, item) => (top === undefined || value(item) > value(top) ? item : top), undefined);
  const longest = best(worked, (entry) => entry.workedSeconds);
  const earliest = best(blocks, (block) => -block.start);
  const latest = best(blocks, (block) => block.end);
  const weeks = inWeeks(days).map((week) => ({ date: week[0].date, to: week.at(-1).date, seconds: sum(week, (entry) => entry.workedSeconds) }));
  const biggest = best(weeks, (week) => week.seconds);
  const withLunch = blocks.filter((block) => block.session.lunchMinutes);
  const short = (date) => formatDate(date, { weekday: 'short', day: 'numeric', month: 'short' });
  const rows = !worked.length ? [] : [
    ['Longest day', formatHours(longest.workedSeconds), longest.date],
    place.unit !== 'week' && ['Longest week', formatHours(biggest.seconds), biggest.date, `${short(biggest.date)} to ${short(biggest.to)}`],
    ['Earliest start', showMinutes(earliest.start), earliest.date],
    ['Latest end', showMinutes(latest.end), latest.date],
    withLunch.length && ['Average lunch', `${Math.round(average(withLunch.map((block) => block.session.lunchMinutes)))} min`, undefined, `on ${plural(new Set(withLunch.map((block) => block.date)).size, 'day')}`],
    ['Days with other breaks', String(new Set(blocks.filter((block) => block.session.breakMinutes).map((block) => block.date)).size), undefined, `of ${plural(worked.length, 'day')} worked`],
  ].filter(Boolean);
  $('standouts').replaceChildren(...rows.map(([name, value, date, detail]) => {
    const item = element('li');
    item.append(element('span', '', name), element('strong', '', value), element('small', '', detail ?? short(date)));
    return item;
  }));
  if (!rows.length) {
    const item = element('li');
    item.append(element('span', 'muted', `No finished work this ${place.unit}`));
    $('standouts').append(item);
  }
}

// How much of each hour of the week was worked, on the days with work.
function renderHeat(byWeekday) {
  const hourOf = (block, hour) => {
    const overlap = (from, to) => Math.max(0, Math.min(to, (hour + 1) * 60) - Math.max(from, hour * 60));
    const part = (from, to) => overlap(from, to) + overlap(from - DAY_MINUTES, to - DAY_MINUTES);
    return (part(block.start, block.end) - sum(block.gaps, (gap) => part(gap.start, gap.end))) / 60;
  };
  const weeks = inWeeks(data.days).filter((week) => week.some((entry) => entry.workedSeconds)).length;
  const nodes = [element('span')];
  for (let hour = 0; hour < 24; hour++) nodes.push(element('span', '', hour % 2 ? '' : hours12 ? `${hour % 12 || 12}${hour < 12 ? 'a' : 'p'}` : String(hour)));
  byWeekday.forEach((list, i) => {
    nodes.push(element('span', '', nameOfDay(i, 'short')));
    for (let hour = 0; hour < 24; hour++) {
      const part = weeks ? sum(list, (entry) => sum(blocksOf(entry), (block) => hourOf(block, hour))) / weeks : 0;
      const cell = element('i');
      if (part > 0.01) cell.style.setProperty('--fill', `color-mix(in oklab, var(--worked) ${Math.round(12 + 88 * Math.min(1, part))}%, var(--soft))`);
      cell.dataset.tip = `${nameOfDay(i, 'long')}, ${showHour(hour * 60)} to ${showHour((hour + 1) * 60)}\n${Math.round(part * 60)} min on average`;
      nodes.push(cell);
    }
  });
  $('heat').replaceChildren(...nodes);
}

// Export

function save(name, type, text) {
  const link = element('a');
  link.href = URL.createObjectURL(new Blob([text], { type }));
  link.download = name;
  link.click();
  URL.revokeObjectURL(link.href);
}
$('export-menu').addEventListener('click', () => $('export-menu').hidePopover());
$('save-markdown').addEventListener('click', () => save(data.report.fileName, 'text/markdown', data.report.markdown));
$('save-csv').addEventListener('click', () => {
  // A note that starts like a formula would be run by Excel.
  const field = (value) => `"${String(value ?? '').replace(/^(?=[=+\-@\t\r])/, "'").replaceAll('"', '""')}"`;
  const lines = entryLines().filter((line) => !line.session || line.session.end).reverse().map((line) => [
    line.date, line.type, line.start, line.end,
    line.lunch, line.breaks, (line.seconds / 3600).toFixed(2), line.project, line.note]);
  const table = [['Date', 'Type', 'Start', 'End', 'Lunch (min)', 'Breaks (min)', 'Hours', 'Project', 'Note'], ...lines];
  // The mark at the start tells Excel that the file is UTF-8.
  save(data.report.fileName.replace(/md$/, 'csv'), 'text/csv', `\uFEFF${table.map((line) => line.map(field).join(',')).join('\r\n')}\r\n`);
});
$('print').addEventListener('click', () => window.print());
$('hand-in').addEventListener('click', () => {
  location.href = `sheet.html#${place.unit === 'week' ? 'week' : 'month'}/${place.date}`;
});

// One day in the side panel

async function openDay(date) {
  const reply = await ask({ action: 'day', date });
  if (!reply) return;
  renderDay(reply.day);
  if (!$('day').open) $('day').showModal();
}

function renderDay(newDay) {
  day = newDay;
  closeForms();
  const worked = workedOn(day);
  const plan = day.week.find((entry) => entry.date === day.date);
  if (day.date === status.date) {
    const { leave, used } = liveLeave(status, liveWorked(status.date));
    day.leave = leave;
    plan.leaveSeconds = used;
  }
  const done = isDone(worked, plan.leaveSeconds, plan.targetSeconds);
  $('day-label').textContent = day.label;
  $('day-worked').textContent = formatHours(worked);
  $('day-note').textContent = [
    plan.targetSeconds ? `of ${formatHours(plan.targetSeconds)} planned` : 'nothing planned',
    day.date < status.date && plan.targetSeconds && describeDifference(worked + plan.leaveSeconds - plan.targetSeconds).toLowerCase(),
  ].filter(Boolean).join(', ');
  $('day-note').classList.toggle('ticked', done);
  const limits = (data?.limitHints ?? []).filter((hint) => hint.date === day.date && !['week', 'average'].includes(hint.kind)).map(describeLimit);
  $('day-limits').hidden = !limits.length;
  $('day-limits').textContent = limits.map(({ name, value, detail }) => `${name}: ${value}, ${detail}`).join('. ');
  drawStrip($('day-strip'), blocksOf(day), { leave: timedLeave(day), done });
  $('add-work').disabled = day.date > status.date;

  const entries = [...day.sessions.map(sessionEntry), ...day.leave.map(leaveEntry)];
  if (plan.holiday) entries.unshift(holidayEntry(plan.holiday));
  if (!entries.length) entries.push(element('div', 'empty muted', 'Nothing recorded'));
  $('day-entries').replaceChildren(...entries.map((entry) => {
    const item = element('li');
    item.append(entry);
    return item;
  }));
}

function sessionEntry(session) {
  const node = button('', undefined, () => openWorkForm(session));
  node.append(element('b', '', `${showTime(session.start)} to ${endOf(session)}`), element('span', 'muted', 'Edit'));
  const details = [
    session.project,
    session.lunchMinutes && `${session.lunchMinutes} min lunch`,
    session.end && session.breakMinutes && `${session.breakMinutes} min breaks`,
    !session.end && session.breaks.length && plural(session.breaks.length, 'break'),
    { added: 'added later', edited: 'edited' }[session.change],
    session.note,
  ].filter(Boolean).join(' · ');
  if (details) node.append(element('small', '', details));
  return node;
}

// An own holiday can be deleted. A public one stays known; it only becomes a
// work day, or free again.
function holidayEntry(holiday) {
  const own = holiday.kind === 'own';
  const label = element('span', 'muted', own ? 'Delete' : holiday.off ? 'I work that day' : 'Make it free');
  const node = button('');
  node.append(element('b', `dot ${holidayClass(holiday)}`, holiday.name), label, element('small', '', [
    own ? 'Own holiday' : 'Public holiday',
    holiday.off === 0 && 'you work that day',
    holiday.off === 0.5 && 'half a day free',
    holiday.yearly && 'every year',
  ].filter(Boolean).join(' · ')));
  const save = () => change({
    date: holiday.date,
    ...(holiday.off ? { action: 'saveHoliday', holiday: { ...holiday, off: 0, yearly: false } } : { action: 'deleteHoliday', holiday }),
  });
  node.addEventListener('click', own ? () => deleteEntry(`${holiday.name} on ${dayName(holiday.date)}`,
    holiday.yearly ? 'It goes from every year, not only this one.' : '', { action: 'deleteHoliday', holiday, date: holiday.date }) : save);
  return node;
}

function leaveEntry(leave) {
  const remove = element('span', 'muted', 'Delete');
  const node = button('');
  node.append(element('b', 'dot', describeLeave(leave)), remove);
  const details = [
    leave.start && lengthOf(leave),
    leave.fullDay && !isNeeded(leave) && 'Not needed on a holiday, so it isn\'t counted',
    workedInstead(leave) && 'You worked the rest, so it isn\'t used up',
    leave.note,
  ].filter(Boolean).join(' · ');
  if (details) node.append(element('small', '', details));
  node.addEventListener('click', () => deleteEntry(`${describeLeave(leave)} on ${dayName(day.date)}`, leave.note, { action: 'deleteLeave', date: day.date, id: leave.id }));
  return node;
}

const dayName = (date) => formatDate(date, { weekday: 'short', day: 'numeric', month: 'short' });

// Asks, deletes, and offers to undo it. showResult gets the answer of both.
async function deleteEntry(what, detail, request, showResult = (reply) => renderDay(reply.day)) {
  if (!await confirmDelete(`Delete ${what}?`, detail)) return;
  const reply = await ask(request);
  if (!reply) return;
  showResult(reply);
  if (reply.deletion) {
    offerUndo(`Deleted ${what}`, async () => {
      const back = await ask({ action: 'undoDelete', deletion: reply.deletion, date: request.date });
      if (!back) return;
      // Only if the panel still shows that day.
      if ($('day').open && day.date === request.date) showResult(back);
      await load();
    });
  }
  await load();
}

$('day-previous').addEventListener('click', () => openDay(shiftDate(day.date, -1)));
$('day-next').addEventListener('click', () => openDay(shiftDate(day.date, 1)));
$('day-close').addEventListener('click', () => $('day').close());
for (const dialog of document.querySelectorAll('dialog')) {
  // A click on the dialog itself, not on something in it, is on the backdrop
  // or on its padding.
  dialog.addEventListener('pointerdown', (event) => {
    const box = dialog.getBoundingClientRect();
    if (event.target === dialog && (event.clientX < box.left || event.clientX > box.right || event.clientY < box.top || event.clientY > box.bottom)) dialog.close();
  });
}

function openForm(form) {
  $('day-view').hidden = true;
  $(form).hidden = false;
  $(form).querySelector('input').focus();
}
function closeForms() {
  $('day-view').hidden = false;
  $('work-form').hidden = true;
  $('leave-form').hidden = true;
}
for (const node of document.querySelectorAll('[data-cancel]')) node.addEventListener('click', closeForms);

function openWorkForm(session) {
  editing = session;
  const running = Boolean(session.id && !session.end);
  fillTime('work-start', session.start);
  fillTime('work-end', session.end);
  $('work-end').placeholder = running ? 'Running' : 'hh:mm';
  // A running session gets its end and its lunch when it is ended.
  $('work-end').disabled = running;
  $('work-end').required = !running;
  $('work-next-day').checked = Boolean(session.nextDay);
  $('work-lunch-row').hidden = running;
  $('work-lunch').disabled = running;
  $('work-lunch').value = session.lunchMinutes;
  $('work-project').value = session.project ?? '';
  $('work-note').value = session.note;
  $('work-breaks').hidden = !session.id;
  $('work-delete').hidden = !session.id;
  renderBreaks();
  labelWork();
  openForm('work-form');
}

// The lunch of an ended entry is a number above, so only its other breaks are
// listed.
function renderBreaks() {
  $('break-start').value = '';
  $('break-end').value = '';
  $('break-list').replaceChildren(...(editing.breaks ?? [])
    .filter((pause) => pause.kind === 'break' || !editing.end)
    .map((pause) => {
      const item = element('li', '', describeBreak(pause));
      item.append(button('link', 'Delete', () => deleteEntry(
        `the ${pause.kind === 'lunch' ? 'lunch' : 'break'} ${showTime(pause.start)} to ${showTime(pause.end) || 'now'}`, `On ${dayName(day.date)}`,
        { action: 'deleteBreak', id: pause.id, date: day.date }, showBreaks)));
      return item;
    }));
}

// Breaks are saved at once; what was typed in the rest of the form stays.
async function changeBreaks(request) {
  const reply = await ask({ ...request, date: day.date });
  if (!reply) return;
  showBreaks(reply);
  await load();
}
function showBreaks(reply) {
  const session = reply.day.sessions.find(({ id }) => id === editing?.id);
  // An undo can come after the form was closed.
  if ($('work-form').hidden || !session) {
    renderDay(reply.day);
    return;
  }
  day = reply.day;
  editing = session;
  renderBreaks();
  labelWork();
}
async function addBreak() {
  const fields = [$('break-start'), $('break-end')];
  fields.forEach(tidyTime);
  const wrong = fields.find((field) => !readTime(field.value));
  if (wrong) wrong.focus();
  else await changeBreaks({ action: 'addBreak', id: editing.id, break: { start: timeIn('break-start'), end: timeIn('break-end') } });
}
$('break-add').addEventListener('click', addBreak);
for (const id of ['break-start', 'break-end']) {
  // Enter would send the form around it.
  $(id).addEventListener('keydown', (event) => {
    if (event.key !== 'Enter') return;
    event.preventDefault();
    addBreak();
  });
}

// Shows the hours that would be saved, so a wrong time is easy to notice.
function labelWork() {
  const [start, end] = [timeIn('work-start'), timeIn('work-end')];
  const complete = Boolean(start && end);
  $('next-day-row').hidden = !complete || end > start;
  if ($('next-day-row').hidden) $('work-next-day').checked = false;
  const minutes = complete ? toMinutes(end) + ($('work-next-day').checked ? DAY_MINUTES : 0) - toMinutes(start)
    - ($('work-lunch').valueAsNumber || 0) - (editing.breakMinutes ?? 0) : 0;
  $('work-save').textContent = minutes > 0 ? `Save ${formatHours(minutes * 60)}` : 'Save';
}
for (const id of ['work-start', 'work-end', 'work-next-day']) $(id).addEventListener('change', labelWork);
$('work-lunch').addEventListener('input', labelWork);

$('add-work').addEventListener('click', () => openWorkForm({ start: '', end: '', lunchMinutes: day.lunchMinutes, note: '' }));
$('work-form').addEventListener('submit', (event) => {
  event.preventDefault();
  change({
    action: 'save',
    date: day.date,
    session: {
      ...editing,
      start: timeIn('work-start'),
      end: timeIn('work-end'),
      nextDay: $('work-next-day').checked,
      lunchMinutes: $('work-lunch').valueAsNumber || 0,
      project: $('work-project').value.trim(),
      note: $('work-note').value.trim(),
    },
  });
});
$('work-delete').addEventListener('click', () => deleteEntry(
  `${dayName(day.date)}, ${showTime(editing.start)} to ${showTime(editing.end) || 'now'}`,
  [editing.project, editing.note, editing.breaks?.length && 'Its breaks go too.'].filter(Boolean).join(' · '),
  { action: 'delete', date: day.date, id: editing.id }));

$('add-leave').addEventListener('click', () => {
  const types = [...status.leaveTypes, { id: 'holiday', name: 'Holiday' }].map(({ id, name }, i) => {
    const label = element('label');
    const input = element('input');
    Object.assign(input, { type: 'radio', name: 'type', value: id, defaultChecked: i === 0 });
    label.append(input, element('span', '', name));
    return label;
  });
  $('leave-types').replaceChildren($('leave-types').firstElementChild, ...types);
  $('leave-form').reset();
  $('leave-until').value = day.date;
  $('leave-until').min = day.date;
  $('holiday-date').value = day.date;
  chooseLength();
  openForm('leave-form');
});
const LEAVE_HINTS = {
  vacation: 'Doesn\'t change your overtime. Weekends and holidays in between are left out.',
  sick: 'Doesn\'t change your overtime.',
  time_off: 'Uses up overtime.',
  holiday: 'A festival, a company day or any other free day. Nothing has to be worked, and it uses no vacation.',
};
function chooseLength() {
  const type = $('leave-form').elements.type.value;
  const holiday = type === 'holiday';
  const hours = !holiday && $('leave-form').elements.span.value === 'hours';
  $('leave-hint').textContent = LEAVE_HINTS[type] ?? LEAVE_HINTS.vacation;
  $('holiday-fields').hidden = !holiday;
  for (const input of $('holiday-fields').querySelectorAll('input')) input.disabled = !holiday;
  $('leave-length').hidden = holiday;
  $('leave-note-row').hidden = holiday;
  $('until-row').hidden = hours || holiday;
  $('leave-until').disabled = hours || holiday;
  // An older Kairos doesn't know times, and would save a full day.
  $('times-row').hidden = !hours || !status.leaveTimes;
  for (const id of ['leave-from', 'leave-to']) $(id).disabled = $('times-row').hidden;
  chooseTimes();
  $('leave-save').textContent = holiday ? 'Save holiday' : 'Save leave';
}

// With times, Kairos works the hours out itself, without lunch.
function chooseTimes() {
  const { type, span } = $('leave-form').elements;
  const hours = type.value !== 'holiday' && span.value === 'hours';
  const fields = [$('leave-from'), $('leave-to')];
  const filled = fields.filter((field) => field.value).length;
  $('hours-row').hidden = !hours || filled > 0;
  $('leave-hours').disabled = $('hours-row').hidden;
  for (const field of fields) field.required = filled > 0;
}
for (const id of ['leave-from', 'leave-to']) $(id).addEventListener('input', chooseTimes);

let festivals = {}; // the next date of each, to suggest names
$('leave-form').addEventListener('change', async (event) => {
  chooseLength();
  if (event.target.value !== 'holiday' || Object.keys(festivals).length) return;
  const reply = await ask({ action: 'holidays', date: day.date });
  if (!reply) return;
  festivals = reply.holidays.festivals;
  $('festivals').replaceChildren(...Object.entries(festivals)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([name, date]) => new Option(formatDate(date, { day: 'numeric', month: 'long', year: 'numeric' }), name)));
});
$('holiday-name').addEventListener('input', () => {
  const date = festivals[$('holiday-name').value];
  if (date) $('holiday-date').value = date;
});
$('leave-form').addEventListener('submit', (event) => {
  event.preventDefault();
  const fields = $('leave-form').elements;
  if (fields.type.value === 'holiday') {
    const holiday = {
      date: $('holiday-date').value,
      name: $('holiday-name').value.trim(),
      kind: 'own',
      off: Number(fields.free.value),
      yearly: $('holiday-yearly').checked,
    };
    change({ action: 'saveHoliday', date: holiday.date, holiday });
    return;
  }
  const hours = fields.span.value === 'hours';
  change({
    action: 'addLeave',
    date: day.date,
    leave: {
      type: fields.type.value,
      until: hours ? day.date : $('leave-until').value,
      hours: hours && !timeIn('leave-from') ? $('leave-hours').valueAsNumber : 0,
      start: hours ? timeIn('leave-from') : '',
      end: hours ? timeIn('leave-to') : '',
      note: $('leave-note').value.trim(),
    },
  });
});

// Time fields fill in the colon: 8, 820 and 8.20 all work, and 8 pm too.

function tidyTime(input) {
  const time = readTime(input.value);
  if (time) input.value = showTime(time);
  input.setCustomValidity(time || !input.value ? '' : `Enter a time such as ${showTime('08:20')}.`);
}
// The time in a field as HH:MM, or an empty text.
function timeIn(id) {
  return readTime($(id).value) ?? '';
}
function fillTime(id, time) {
  $(id).value = showTime(time);
}
// Capturing, so that the field is tidy before its other listeners read it.
document.addEventListener('change', (event) => {
  if (event.target.matches('.time')) tidyTime(event.target);
}, true);
document.addEventListener('input', (event) => {
  if (event.target.matches('.time')) event.target.setCustomValidity('');
}, true);

// Colors. PALETTES and applyTheme come from themes.js.

function showPalette() {
  for (const node of $('palettes').children) {
    node.setAttribute('aria-pressed', String(node.dataset.palette === document.documentElement.dataset.palette));
  }
}
$('palettes').append(...PALETTES.map((name) => {
  const title = `${name[0].toUpperCase()}${name.slice(1)}`;
  const node = button('', undefined, () => {
    localStorage.palette = name;
    applyTheme();
    showPalette();
  });
  node.dataset.palette = name;
  node.dataset.tip = title;
  node.setAttribute('aria-label', title);
  node.append(element('i'));
  return node;
}));
showPalette();
window.addEventListener('storage', showPalette);

// Settings are the popup's own page.

$('open-settings').addEventListener('click', () => {
  $('settings').querySelector('iframe').src = 'popup.html#settings';
  $('settings').showModal();
});
$('settings-close').addEventListener('click', () => $('settings').close());
$('settings').addEventListener('close', async () => {
  $('settings').querySelector('iframe').src = 'about:blank';
  await refresh();
});

// Hours may have changed in the popup or on the command line meanwhile.
async function refresh() {
  if (await ask({ action: 'status' })) await load();
}
document.addEventListener('visibilitychange', () => {
  // Typing in an open form must not be lost, and a form is only in a dialog.
  if (!document.hidden && !document.querySelector('dialog[open]')) refresh();
});

$('version').textContent = `Version ${chrome.runtime.getManifest().version}`;

setInterval(() => {
  if (document.hidden) return;
  // At midnight today becomes another day.
  if (status && new Date().toLocaleDateString('sv') !== status.date && Date.now() - lastDateCheck > 60_000) {
    lastDateCheck = Date.now();
    refresh();
  }
  tick();
  // Keeps the hours to go the same as at the top while work is running.
  const minute = status?.active && Math.floor(liveWorked(status.date) / 60);
  if (minute !== drawnMinute && data && !$('overview').hidden && !$('plan-section').matches(':hover')) {
    drawnMinute = minute;
    updateToday();
    renderFigures();
    // Redrawing would take the focus or the details away from a bar.
    if (!$('hours').matches(':hover, :focus-within')) drawHours();
  }
}, 1000);
let lastDateCheck = 0;
let drawnMinute;

(async () => {
  if (!await ask({ action: 'status' })) return;
  readAddress();
  showPlace();
  await load();
})();
