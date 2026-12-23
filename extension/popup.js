const $ = (id) => document.getElementById(id);
const VIEWS = ['now', 'days', 'totals', 'settings', 'welcome', 'setup'];
const USUAL_LUNCH = -1;
let status;
let day;
let editing; // the entry in the work form; without an id it is a new one
let period;
let questions = []; // about time away, from away.js
let chosenLunch; // minutes of lunch set by hand for the running session

// Formatting

const formatDate = (date, options) =>
  new Date(`${date}T00:00Z`).toLocaleDateString('en-GB', { ...options, timeZone: 'UTC' });
const shiftDate = (date, days) => {
  const shifted = new Date(`${date}T00:00Z`);
  shifted.setUTCDate(shifted.getUTCDate() + days);
  return shifted.toISOString().slice(0, 10);
};

function element(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

// Talking to Kairos

// Sends one request after the other and returns the answer, or nothing after an
// error. The same request again, such as from a double click, is sent only once.
let busy = false;
let lastRequest; // resolves when it is answered
const waiting = new Set();
async function ask(request) {
  const text = JSON.stringify(request);
  if (waiting.has(text)) return undefined;
  waiting.add(text);
  const before = lastRequest;
  let answered;
  lastRequest = new Promise((resolve) => { answered = resolve; });
  await before;
  try {
    return await askNow(request);
  } finally {
    waiting.delete(text);
    answered();
  }
}

async function askNow(request) {
  busy = true;
  $('error').textContent = '';
  const reply = await chrome.runtime.sendMessage(request).finally(() => { busy = false; });
  if (reply.notConnected) {
    show('setup');
    return undefined;
  }
  if (reply.error) {
    $('error').textContent = `${reply.error[0].toUpperCase()}${reply.error.slice(1)}.`;
    return undefined;
  }
  if (reply.status) {
    status = reply.status;
    // After an update the background may still be the old one, until the browser reloads it.
    questions = reply.suggestions ?? [];
    useFormat(status.format);
    await renderNow();
  }
  return reply;
}

function show(view) {
  $('nav').hidden = view === 'setup' || view === 'welcome';
  $('about').hidden = view !== 'settings';
  for (const id of VIEWS) $(id).hidden = id !== view;
  for (const button of $('nav').children) {
    if (button.dataset.view === view) button.setAttribute('aria-current', 'page');
    else button.removeAttribute('aria-current');
  }
}

$('nav').addEventListener('click', async (event) => {
  const { view } = event.target.dataset;
  if (!view || busy) return;
  $('error').textContent = '';
  show(view);
  if (view === 'days') await openDay(day?.date ?? status.date);
  if (view === 'totals') await openPeriod(period?.date ?? status.date);
  if (view === 'settings') await openSettings();
});

$('open-dashboard').addEventListener('click', async () => {
  await chrome.tabs.create({ url: 'dashboard.html' });
  window.close();
});

// Time fields take 24-hour times and fill in the colon: 8, 820 and 8.20 all work.

function tidyTime(input) {
  const time = readTime(input.value);
  if (time) input.value = showTime(time);
  input.setCustomValidity(time || !input.value ? '' : `Enter a time such as ${showTime('08:20')}.`);
}
// The time in a field as HH:MM, or an empty text.
const timeIn = (id) => readTime($(id).value) ?? '';
const fillTime = (id, time) => { $(id).value = showTime(time); };
for (const input of document.querySelectorAll('.time')) {
  input.addEventListener('input', () => input.setCustomValidity(''));
  input.addEventListener('change', () => tidyTime(input));
}

// Without this, Enter in a field would send the form around it.
function onEnter(input, action) {
  input.addEventListener('keydown', (event) => {
    if (event.key !== 'Enter') return;
    event.preventDefault();
    action();
  });
}

for (const stepper of document.querySelectorAll('.stepper')) {
  const input = stepper.querySelector('input');
  stepper.addEventListener('click', (event) => {
    const step = Number(event.target.dataset.step);
    if (!step) return;
    input.value = Math.max(0, (input.valueAsNumber || 0) + step);
    input.dispatchEvent(new Event('input'));
  });
}

// Details on hover, or on focus with the keyboard. The first line is a heading.

function showTip(event) {
  const target = event.target.closest?.('[data-tip]');
  const tip = $('tip');
  tip.hidden = !target || (event.type === 'focusin' && !target.matches(':focus-visible'));
  if (tip.hidden) return;
  const [heading, ...lines] = target.dataset.tip.split('\n');
  tip.replaceChildren(element('strong', '', heading), ...lines.map((line) => element('div', '', line)));
  const box = target.getBoundingClientRect();
  const left = box.left + box.width / 2 - tip.offsetWidth / 2;
  tip.style.left = `${Math.max(8, Math.min(left, document.body.clientWidth - tip.offsetWidth - 8))}px`;
  const above = box.top - tip.offsetHeight - 6;
  tip.style.top = `${above >= 4 ? above : box.bottom + 6}px`;
}
document.addEventListener('pointerover', showTip);
document.addEventListener('focusin', showTip);
document.addEventListener('focusout', () => { $('tip').hidden = true; });
document.addEventListener('pointerdown', () => { $('tip').hidden = true; });
document.documentElement.addEventListener('pointerleave', () => { $('tip').hidden = true; });

const describeBreak = (pause) =>
  `${pause.kind === 'lunch' ? 'Lunch' : 'Break'} ${showTime(pause.start)} to ${pause.end ? `${showTime(pause.end)}, ${pause.minutes} min` : 'now'}`;

// Charts

// Draws work on a scale of hours that covers at least 8:00 to 18:00.
function drawStrip(strip, sessions, nowMinutes) {
  const blocks = sessions.map((session) => {
    const start = toMinutes(session.start);
    const end = session.end ? toMinutes(session.end) + (session.nextDay ? 1440 : 0) : nowMinutes;
    return { start, end: Math.max(start, end ?? start), breaks: session.breaks, session };
  });
  const from = Math.floor(Math.min(480, ...blocks.map((block) => block.start)) / 120) * 120;
  const to = Math.ceil(Math.max(1080, ...blocks.map((block) => block.end)) / 120) * 120;
  const place = (minutes) => `${((minutes - from) / (to - from)) * 100}%`;

  const nodes = [element('i', 'track')];
  for (const block of blocks) {
    const bar = element('i', 'work');
    bar.style.left = place(block.start);
    const { session } = block;
    bar.dataset.tip = [
      `${showTime(session.start)} to ${showTime(session.end) || 'now'}`,
      session.project,
      session.end && `${formatHours((block.end - block.start - session.lunchMinutes - session.breakMinutes) * 60)} worked`,
      session.end && session.lunchMinutes && `${session.lunchMinutes} min lunch`,
      ...session.breaks.filter((pause) => pause.kind === 'break' || !session.end).map(describeBreak),
      session.note,
    ].filter(Boolean).join('\n');
    bar.style.width = place(from + block.end - block.start);
    nodes.push(bar);
    for (const pause of block.breaks) {
      const night = toMinutes(pause.start) < block.start ? 1440 : 0;
      const start = toMinutes(pause.start) + night;
      const end = pause.end ? toMinutes(pause.end) + (toMinutes(pause.end) < start - night ? 1440 : night) : block.end;
      const gap = element('i', 'gap');
      gap.style.left = place(start);
      gap.style.width = place(from + Math.max(0, end - start));
      nodes.push(gap);
    }
  }
  const step = to - from > 900 ? 240 : 120;
  for (let minutes = from; minutes <= to; minutes += step) {
    const label = element('span', '', `${hours12 ? (minutes / 60) % 12 || 12 : (minutes / 60) % 24}`);
    label.style.left = place(minutes);
    nodes.push(label);
  }
  strip.setAttribute('aria-hidden', 'true');
  strip.replaceChildren(...nodes);
}

const holidayClass = (holiday) => (holiday.kind === 'own' ? 'holiday own' : 'holiday');
const describeHoliday = ({ name, off }) =>
  `${name}${{ 0: ', a normal work day', 1: '' }[off] ?? ', half a day free'}`;

function describeDifference(seconds) {
  if (Math.abs(seconds) < 60) return 'Exactly as planned';
  return `${formatHours(Math.abs(seconds))} ${seconds > 0 ? 'more' : 'less'} than planned`;
}

// Draws one bar a day. Choosing a day opens it.
function drawWeek(chart, days, selected, runningSeconds) {
  const height = 74;
  const worked = (date, seconds) => seconds + (date === status.date ? runningSeconds : 0);
  const top = Math.max(3600, ...days.map((d) =>
    Math.max(d.targetSeconds * 1.1, worked(d.date, d.workedSeconds) + d.leaveSeconds)));
  const nodes = days.map((d) => {
    const work = worked(d.date, d.workedSeconds);
    const done = isDone(work, d.leaveSeconds, d.targetSeconds);
    const button = element('button');
    button.type = 'button';
    button.setAttribute('aria-pressed', String(d.date === selected));
    const parts = [`${formatHours(work)} worked${d.targetSeconds ? ` of ${formatHours(d.targetSeconds)}` : ''}`];
    if (d.leaveSeconds) parts.push(`${formatHours(d.leaveSeconds)} leave`);
    if (done) parts.push('Planned hours done');
    if (d.holiday) parts.unshift(describeHoliday(d.holiday));
    const name = formatDate(d.date, { weekday: 'long', day: 'numeric', month: 'long' });
    button.dataset.tip = [name, ...parts, d.date < status.date && d.targetSeconds && describeDifference(work + d.leaveSeconds - d.targetSeconds)]
      .filter(Boolean).join('\n');
    button.setAttribute('aria-label', `${name}: ${parts.join(', ')}`);
    if (d.holiday?.off) button.append(element('i', holidayClass(d.holiday)));
    for (const [kind, seconds] of [['leave', d.leaveSeconds], ['work', work]]) {
      if (seconds < 60) continue;
      const over = kind === 'work' && done ? Math.max(0, work + d.leaveSeconds - d.targetSeconds) : 0;
      for (const [name, part] of [['work over', over], [kind === 'work' && done ? 'work done' : kind, seconds - over]]) {
        if (part < 60) continue;
        const bar = element('i', name);
        bar.style.height = `${Math.max(3, (part / top) * height)}px`;
        button.append(bar);
      }
    }
    if (d.targetSeconds) {
      const target = element('b', 'target');
      // The day name below the bars takes up 28 px.
      target.style.bottom = `${28 + (d.targetSeconds / top) * height}px`;
      button.append(target);
    }
    button.append(element('span', 'name', formatDate(d.date, { weekday: 'short' })));
    button.addEventListener('click', async () => {
      if (busy) return;
      show('days');
      await openDay(d.date);
    });
    return button;
  });

  chart.replaceChildren(...nodes);

  if (chart.nextElementSibling?.classList.contains('key')) chart.nextElementSibling.remove();
  const key = element('div', 'key');
  if (chart.querySelector('.work:not(.done, .over)') || !chart.querySelector('.done')) key.append(element('span', '', 'Worked'));
  if (chart.querySelector('.done')) key.append(element('span', 'done', 'Hours done'));
  if (days.some((d) => d.leaveSeconds)) key.append(element('span', 'leave', 'Leave'));
  for (const [kind, label] of [['public', 'Holiday'], ['own', 'Own holiday']]) {
    const found = days.find((d) => d.holiday?.off && d.holiday.kind === kind);
    if (found) key.append(element('span', holidayClass(found.holiday), label));
  }
  key.append(element('span', 'planned', 'Planned'));
  chart.after(key);
}

// Shows how the hours of a week come about: the plan, what is off, and what is
// left for the days to come.
function drawPlan(list, plan, week, runningSeconds) {
  const { worked, left, days } = restOfWeek(plan, week, status.date, runningSeconds);
  const line = (className, name, value) => {
    const row = element('div', className);
    row.append(element('dt', '', name), element('dd', '', value));
    return row;
  };
  const weekdayOf = (date) => formatDate(date, { weekday: 'short' });
  const lines = [];
  if (!plan.goalSeconds && !worked && !plan.off.length) return list.replaceChildren();
  if (plan.off.length) {
    lines.push(line('', 'Planned', formatHours(plan.plannedSeconds)));
    for (const { kind, label, seconds, dates } of plan.off) {
      const row = line(`off ${kind}`, `${label}, ${dates.map(weekdayOf).join(', ')}`, `−${formatHours(seconds)}`);
      if (kind === 'time_off') row.dataset.tip = 'Time off\nNothing to work, but it uses up overtime';
      lines.push(row);
    }
    lines.push(line('total', 'To work', formatHours(plan.goalSeconds)), line('', 'Worked', formatHours(worked)));
  }
  if (week.at(-1).date >= status.date && (plan.goalSeconds || worked)) {
    const over = worked - plan.goalSeconds;
    lines.push(over >= 0 ? line('total', 'Over this week', formatHours(over))
      : line('total', 'Still to work', formatHours(Math.ceil(left / 60) * 60)));
    if (days.length && week[0].date <= status.date) {
      const each = element('div', 'each');
      if (days.length === 1) {
        each.append(element('dd', '', `All of it ${days[0].date === status.date ? 'today' : `on ${formatDate(days[0].date, { weekday: 'long' })}`}`));
      } else {
        each.append(...days.map(({ date, seconds }) =>
          element('dd', '', `${date === status.date ? 'Today' : weekdayOf(date)} ${formatHours(Math.ceil(seconds / 60) * 60)}`)));
      }
      each.dataset.tip = 'To reach the hours of the week\nToday includes what you have already worked';
      lines.push(each);
    }
  }
  return list.replaceChildren(...lines);
}

// Today

// Shows the oldest question about time away. The next one follows its answer.
function renderQuestion() {
  const [question] = questions;
  $('question').hidden = !question;
  if (!question) return;
  // On the dashboard this page only shows the settings.
  if (location.hash !== '#settings') chrome.runtime.sendMessage({ action: 'sawQuestion', key: question.key });
  $('question-title').textContent = question.title;
  $('question-text').textContent = question.message;
  $('question-answers').replaceChildren(...['yes', 'other', 'no'].filter((answer) => question[answer]).map((answer) => {
    const button = element('button', answer === 'yes' ? 'primary' : 'secondary', question[answer]);
    button.type = 'button';
    button.addEventListener('click', () => ask({ action: 'answerAway', key: question.key, answer }));
    return button;
  }));
}

async function renderNow() {
  renderQuestion();
  const { active } = status;
  const forgotten = Boolean(active && !active.today);
  const onBreak = active?.onBreakSince && active.breaks.at(-1);
  $('clock').classList.toggle('running', Boolean(active));
  $('clock').classList.toggle('on-panel', Boolean(active));
  $('start-edit').hidden = !active || forgotten;
  $('start-row').hidden = true;
  $('break-buttons').hidden = !active || forgotten || Boolean(onBreak);
  $('back').hidden = !onBreak || forgotten;
  $('missed-break').hidden = !active || forgotten;
  $('submit').className = $('back').hidden ? 'primary' : 'secondary';
  // Lunch that was clocked is counted from its times.
  const clockedLunch = active?.breaks.some((pause) => pause.kind === 'lunch');
  $('lunch-row').hidden = !active || clockedLunch;
  $('lunch').disabled = $('lunch-row').hidden;
  $('at').value = '';
  $('at').required = forgotten;
  $('at-row').hidden = !forgotten;
  $('at-toggle').hidden = forgotten;
  $('at-toggle').textContent = active ? 'Stopped earlier?' : 'Forgot to start? Enter the time';
  $('at-label').textContent = active ? 'Stopped at' : 'Started at';

  chosenLunch = undefined;
  if (active && !clockedLunch) {
    const { lunch } = await chrome.storage.local.get('lunch');
    if (lunch?.id === active.id) chosenLunch = lunch.minutes;
    $('lunch').value = chosenLunch ?? active.lunchMinutes;
  }
  $('backup-problem').hidden = !status.backupProblem;
  $('backup-problem').textContent = `${status.backupProblem.slice(0, 1).toUpperCase()}${status.backupProblem.slice(1)}.`;
  const since = showTime(active?.start.slice(11, 16));
  renderProject(active && !forgotten && !onBreak, since);
  if (!active) $('state').textContent = 'Not working';
  else if (forgotten) $('state').textContent = `Still running since ${formatDate(active.start.slice(0, 10), { weekday: 'long' })}, ${since}`;
  else if (onBreak) $('state').textContent = `${onBreak.kind === 'lunch' ? 'At lunch' : 'On a break'} since ${showTime(onBreak.start)}`;
  else $('state').textContent = `Working since ${since}`;
  tick();
}

// With no project yet, only a small link offers one. Before work the last project
// is filled in, because most people go on with it.
function renderProject(working, since) {
  const { active, projects } = status;
  $('projects').replaceChildren(...projects.map((name) => new Option(name)));
  $('project-line').hidden = !working || !active.project;
  $('project-name').textContent = active?.project ?? '';
  $('project-name').title = active?.project ?? '';
  $('project-row').hidden = Boolean(active) || !projects.length;
  $('project-buttons').hidden = !active;
  $('project').value = active ? '' : projects[0] ?? '';
  $('project-whole').textContent = `Since ${since}`;
  $('project-add').hidden = active ? !working || Boolean(active.project) : projects.length > 0;
}

for (const id of ['project-add', 'project-switch']) {
  $(id).addEventListener('click', () => {
    $('project-row').hidden = !$('project-row').hidden;
    $('project').focus();
  });
}

async function switchProject(whole) {
  const { id } = status.active;
  const lunch = chosenLunch;
  const reply = await ask({
    action: 'switchProject', id, whole, project: $('project').value, lunchMinutes: lunch ?? USUAL_LUNCH,
  });
  if (!reply || lunch === undefined || status.active.id === id) return;
  // The lunch set by hand goes on, without what the first entry already had.
  const { lunchMinutes } = status.sessions.find((session) => session.id === id);
  await chrome.storage.local.set({ lunch: { id: status.active.id, minutes: Math.max(0, lunch - lunchMinutes) } });
  await renderNow();
}
$('project-now').addEventListener('click', () => switchProject(false));
$('project-whole').addEventListener('click', () => switchProject(true));
$('project').addEventListener('keydown', (event) => {
  if (event.key !== 'Enter' || !status.active) return;
  event.preventDefault();
  switchProject(!status.active.project);
});

function tick() {
  if (!status) return;
  const { active } = status;
  const { running, today, week, nowMinutes, note, parts, balance, needed, done } = dayState(status, chosenLunch);
  $('today').textContent = formatHours(today);
  $('today-note').textContent = note;
  $('today-note').classList.toggle('check', done);
  $('today-strip').classList.toggle('done', done);
  $('today-parts').textContent = parts;
  // The answer to a question about time away may be the missing break.
  const limit = checkLimits(status, chosenLunch).hints.find(({ kind }) => kind !== 'limit-break' || !questions.length);
  $('limit-hint').hidden = !limit;
  $('limit-hint').textContent = limit?.line ?? '';
  if (active) {
    // The toolbar icon says this on hover.
    const leaveNow = needed >= 60 && today >= needed;
    chrome.action.setTitle({ title: `Kairos: ${$('state').textContent}${active.today ? `\n${leaveNow ? 'You can leave now' : note}` : ''}` });
  }
  $('back').textContent = `Back to work, ${formatHours(running.pause)} so far`;
  $('lunch-label').textContent = active && !(chosenLunch ?? active.lunchMinutes) ? 'No lunch taken off'
    : running.untilLunch > 0 ? `Lunch, from ${showTime(active.lunchFrom.slice(11, 16))}`
    : running.lunchToCome > 0 ? 'Lunch, now' : 'Lunch, taken off';
  $('clock-now').textContent = `Now ${showTime(new Date().toTimeString().slice(0, 5))}`;
  drawStrip($('today-strip'), status.sessions, nowMinutes);
  labelSubmit();

  $('week').textContent = formatHours(week);
  const live = liveWeek(status, status.week, status.weekPlan, running.worked);
  const goalSeconds = status.goalSeconds + live.plan.goalSeconds - status.weekPlan.goalSeconds;
  $('goal').textContent = formatHours(goalSeconds);
  const weekDone = isDone(week, 0, goalSeconds);
  $('week').classList.toggle('check', weekDone);
  $('week-meter').hidden = !goalSeconds;
  $('week-meter').classList.toggle('done', weekDone);
  $('week-meter').firstElementChild.style.width = `${Math.min(100, (week / goalSeconds) * 100)}%`;
  drawPlan($('now-plan'), live.plan, live.week, running.worked);
  $('balance').lastElementChild.textContent = formatDifference(balance);
  $('balance').dataset.tip = describeBalance();
  // Redrawing would take the focus away from a bar.
  if (!$('now-week').contains(document.activeElement)) drawWeek($('now-week'), live.week, status.date, running.worked);
}

function describeBalance() {
  const { since, openingMinutes, emptyDays } = status.balance;
  return [
    'Work and leave, minus the plan',
    `Since ${formatDate(since, { day: 'numeric', month: 'long', year: 'numeric' })}, until yesterday`,
    openingMinutes && `${formatDifference(openingMinutes * 60)} from before`,
    emptyDays && `${emptyDays} work ${emptyDays === 1 ? 'day has' : 'days have'} nothing recorded and ${emptyDays === 1 ? 'counts' : 'count'} as minus`,
    'Extra hours today are added at once',
  ].filter(Boolean).join('\n');
}

function labelSubmit() {
  const at = timeIn('at');
  $('submit').textContent = `${status.active ? 'End work' : 'Start work'}${at ? ` at ${showTime(at)}` : ''}`;
}

for (const button of document.querySelectorAll('[data-break]')) {
  button.addEventListener('click', () => ask({ action: 'startBreak', break: { kind: button.dataset.break } }));
}
$('back').addEventListener('click', () => ask({ action: 'endBreak' }));

$('start-edit').addEventListener('click', () => {
  $('start-row').hidden = !$('start-row').hidden;
  fillTime('start', status.active.start.slice(11, 16));
  $('start').focus();
  $('start').select();
});
async function saveStart() {
  tidyTime($('start'));
  if (!timeIn('start')) return;
  const session = status.sessions.find((entry) => entry.id === status.active.id);
  await ask({ action: 'save', date: status.date, session: { ...session, start: timeIn('start') } });
}
$('start-save').addEventListener('click', saveStart);
onEnter($('start'), saveStart);

$('missed-break').addEventListener('click', async () => {
  show('days');
  await openDay(status.date);
  openWorkForm(day.sessions.find((session) => session.id === status.active.id));
  $('break-start').focus();
});

$('at').addEventListener('change', labelSubmit);
$('at-toggle').addEventListener('click', () => {
  $('at-row').hidden = false;
  $('at-toggle').hidden = true;
  $('at').focus();
});

$('lunch').addEventListener('input', async () => {
  if (!$('lunch').checkValidity()) return;
  chosenLunch = $('lunch').valueAsNumber;
  tick();
  await chrome.storage.local.set({ lunch: { id: status.active.id, minutes: chosenLunch } });
});

$('clock').addEventListener('submit', async (event) => {
  event.preventDefault();
  const at = timeIn('at');
  await ask(status.active
    ? { action: 'stop', id: status.active.id, at, lunchMinutes: chosenLunch ?? USUAL_LUNCH }
    : { action: 'start', at, project: $('project').value });
});

// Days

async function openDay(date) {
  const reply = await ask({ action: 'day', date });
  if (reply) renderDay(reply.day);
}

function renderDay(newDay) {
  day = newDay;
  closeForms();
  const running = runningTime(status, chosenLunch);
  const isToday = day.date === status.date;
  $('date').value = day.date;
  $('pick-date').textContent = day.weekLabel;
  $('day-label').textContent = day.label;
  $('day-worked').textContent = formatHours(day.workedSeconds + (isToday ? running.worked : 0));
  const { week, plan } = liveWeek(status, day.week, day.weekPlan, running.worked);
  drawWeek($('days-week'), week, day.date, running.worked);
  drawPlan($('days-plan'), plan, week, running.worked);
  const { targetSeconds, leaveSeconds } = week.find((entry) => entry.date === day.date);
  const done = isDone(day.workedSeconds + (isToday ? running.worked : 0), leaveSeconds, targetSeconds);
  $('day-worked').classList.toggle('check', done);
  $('day-strip').classList.toggle('done', done);
  $('days-plan').hidden = !day.weekPlan.off.length;
  drawStrip($('day-strip'), day.sessions,
    isToday && status.active ? toMinutes(status.active.start.slice(11, 16)) + running.elapsed / 60 : undefined);
  $('add-work').disabled = day.date > status.date;

  const { holiday } = day.week.find((entry) => entry.date === day.date);
  const entries = [...day.sessions.map(sessionEntry), ...(isToday ? liveLeave(status, running.worked).leave : day.leave).map(leaveEntry)];
  if (holiday) entries.unshift(holidayEntry(holiday));
  if (!entries.length) entries.push(element('div', 'empty muted', 'Nothing recorded'));
  $('entries').replaceChildren(...entries.map((entry) => {
    const item = element('li');
    item.append(entry);
    return item;
  }));
}

function sessionEntry(session) {
  const button = element('button');
  button.type = 'button';
  const end = session.end ? `${showTime(session.end)}${session.nextDay ? ' next day' : ''}` : 'now';
  button.append(element('b', '', `${showTime(session.start)} to ${end}`), element('span', 'muted', 'Edit'));
  const details = [
    session.project,
    session.lunchMinutes && `${session.lunchMinutes} min lunch`,
    session.end && session.breakMinutes && `${session.breakMinutes} min breaks`,
    !session.end && session.breaks.length && `${session.breaks.length} ${session.breaks.length === 1 ? 'break' : 'breaks'}`,
    { added: 'added later', edited: 'edited' }[session.change],
    session.note,
  ].filter(Boolean).join(' · ');
  if (details) button.append(element('small', '', details));
  button.addEventListener('click', () => openWorkForm(session));
  return button;
}

// Changes a holiday and shows the day again. A public one stays known; it only
// becomes a work day, or free again.
async function changeHoliday(holiday, off) {
  const request = off === 0 && holiday.kind === 'public'
    ? { action: 'saveHoliday', holiday: { ...holiday, off: 0, yearly: false } }
    : { action: 'deleteHoliday', holiday };
  return ask({ ...request, date: holiday.date });
}

function holidayEntry(holiday) {
  const button = element('button');
  button.type = 'button';
  const own = holiday.kind === 'own';
  const label = element('span', 'muted', own ? 'Delete' : holiday.off ? 'I work that day' : 'Make it free');
  button.append(element('b', holidayClass(holiday), holiday.name), label);
  const details = [
    own ? 'Own holiday' : 'Public holiday',
    holiday.off === 0 && 'you work that day',
    holiday.off === 0.5 && 'half a day free',
    holiday.yearly && 'every year',
  ].filter(Boolean).join(' · ');
  button.append(element('small', '', details));
  const change = async () => {
    const reply = await changeHoliday(holiday, holiday.off ? 0 : 1);
    if (reply) renderDay(reply.day);
  };
  button.addEventListener('click', own ? () => deleteHoliday(holiday) : change);
  return button;
}

function leaveEntry(leave) {
  const button = element('button');
  button.type = 'button';
  const remove = element('span', 'muted', 'Delete');
  const instead = !leave.fullDay && leave.bookedSeconds - leave.seconds >= 60;
  const length = leave.fullDay ? 'full day' : instead ? `${formatHours(leave.seconds)} of ${formatHours(leave.bookedSeconds)}` : formatHours(leave.seconds);
  const when = leave.start ? `${showTime(leave.start)} to ${showTime(leave.end)}` : length;
  button.append(element('b', 'leave', `${leave.label}, ${when}`), remove);
  const unneeded = leave.fullDay && !leave.seconds && 'Not needed on a holiday, so it isn\'t counted'
    || instead && 'You worked the rest, so it isn\'t used up';
  if (leave.start || leave.note || unneeded) button.append(element('small', '', [leave.start && length, unneeded, leave.note].filter(Boolean).join(' · ')));
  button.addEventListener('click', () =>
    deleteEntry(`${leave.label} on ${dayName(day.date)}, ${when}`, leave.note, { action: 'deleteLeave', date: day.date, id: leave.id }));
  return button;
}

const dayName = (date) => formatDate(date, { weekday: 'short', day: 'numeric', month: 'short' });

// Asks, deletes, and offers to undo it. showResult gets the answer of both.
async function deleteEntry(what, detail, request, showResult = (reply) => renderDay(reply.day)) {
  if (!await confirmDelete(`Delete ${what}?`, detail)) return;
  const reply = await ask(request);
  if (!reply) return;
  await showResult(reply);
  if (!reply.deletion) return;
  offerUndo(`Deleted ${what}`, async () => {
    const back = await ask({ action: 'undoDelete', deletion: reply.deletion, date: request.date });
    if (back) await showResult(back);
  });
}

const deleteHoliday = (holiday, showResult) => deleteEntry(
  `${holiday.name} on ${dayName(holiday.date)}`,
  holiday.yearly ? 'It goes from every year, not only this one.' : '',
  { action: 'deleteHoliday', holiday, date: holiday.date }, showResult);

function openForm(form) {
  $('day-view').hidden = true;
  $(form).hidden = false;
  $(form).querySelector('input').focus();
}

function closeForms() {
  $('day-view').hidden = false;
  $('work-form').hidden = true;
  $('leave-form').hidden = true;
  $('error').textContent = '';
}

function openWorkForm(session) {
  editing = session;
  const running = Boolean(session.id && !session.end);
  fillTime('work-start', session.start);
  fillTime('work-end', running ? '' : session.end);
  $('work-end').placeholder = running ? 'Running' : 'hh:mm';
  // A running session gets its end and its lunch on the Today tab.
  $('work-end').disabled = running;
  $('work-end').required = !running;
  $('work-lunch-row').hidden = running;
  $('work-lunch').disabled = running;
  $('work-lunch').value = session.lunchMinutes;
  $('work-note').value = session.note;
  $('work-project').value = session.project;
  $('work-breaks').hidden = !session.id;
  renderBreaks();
  $('work-delete').hidden = !session.id;
  labelWorkSave();
  openForm('work-form');
}

// The lunch of an ended entry is a number above, so only its other breaks are
// listed.
function renderBreaks() {
  $('break-start').value = '';
  $('break-end').value = '';
  const listed = (editing.breaks ?? []).filter((pause) => pause.kind === 'break' || !editing.end);
  $('break-list').replaceChildren(...listed.map((pause) => {
    const item = element('li', 'line');
    const name = pause.kind === 'lunch' ? 'Lunch, ' : '';
    item.append(element('span', '', `${name}${showTime(pause.start)} to ${showTime(pause.end) || 'now'}${pause.end ? `, ${pause.minutes} min` : ''}`));
    const remove = element('button', 'link', 'Delete');
    remove.type = 'button';
    remove.addEventListener('click', () => deleteEntry(
      `the ${pause.kind === 'lunch' ? 'lunch' : 'break'} ${showTime(pause.start)} to ${showTime(pause.end) || 'now'}`, `On ${dayName(day.date)}`,
      { action: 'deleteBreak', id: pause.id, date: day.date }, showBreaks));
    item.append(remove);
    return item;
  }));
}

// Breaks are saved at once; what was typed in the rest of the form stays.
async function changeBreaks(request) {
  const reply = await ask({ ...request, date: day.date });
  if (reply) showBreaks(reply);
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
  labelWorkSave();
}

async function addBreak() {
  const fields = [$('break-start'), $('break-end')];
  fields.forEach(tidyTime);
  const wrong = fields.find((field) => !readTime(field.value));
  if (wrong) {
    wrong.focus();
    return;
  }
  await changeBreaks({ action: 'addBreak', id: editing.id, break: { start: timeIn('break-start'), end: timeIn('break-end') } });
}
$('break-add').addEventListener('click', addBreak);
onEnter($('break-start'), addBreak);
onEnter($('break-end'), addBreak);

// Shows the hours that would be saved, so a wrong time is easy to notice.
function labelWorkSave() {
  const [start, end] = [timeIn('work-start'), timeIn('work-end')];
  const complete = start && end;
  const nextDay = editing.nextDay && end <= start;
  const minutes = complete
    ? toMinutes(end) + (nextDay ? 1440 : 0) - toMinutes(start) - ($('work-lunch').valueAsNumber || 0) - (editing.breakMinutes ?? 0) : 0;
  $('work-save').textContent = minutes > 0 ? `Save ${formatHours(minutes * 60)}` : 'Save';
}
for (const id of ['work-start', 'work-end']) $(id).addEventListener('change', labelWorkSave);
$('work-lunch').addEventListener('input', labelWorkSave);

$('add-work').addEventListener('click', () =>
  openWorkForm({ start: '', end: '', lunchMinutes: day.lunchMinutes, note: '', project: '' }));

$('work-form').addEventListener('submit', async (event) => {
  event.preventDefault();
  const end = timeIn('work-end');
  const reply = await ask({
    action: 'save',
    date: day.date,
    session: {
      id: editing.id,
      start: timeIn('work-start'),
      end,
      // Only an entry that already ran past midnight may end before it starts.
      nextDay: Boolean(editing.nextDay && end <= timeIn('work-start')),
      lunchMinutes: $('work-lunch').valueAsNumber || 0,
      note: $('work-note').value.trim(),
      project: $('work-project').value,
    },
  });
  if (reply) renderDay(reply.day);
});

$('work-delete').addEventListener('click', () => deleteEntry(
  `${dayName(day.date)}, ${showTime(editing.start)} to ${showTime(editing.end) || 'now'}`,
  [editing.project, editing.note, editing.breaks?.length && 'Its breaks go too.'].filter(Boolean).join(' · '),
  { action: 'delete', date: day.date, id: editing.id }));

$('add-leave').addEventListener('click', () => {
  $('leave-types').replaceChildren($('leave-types').firstElementChild, ...[...status.leaveTypes, { id: 'holiday', name: 'Holiday' }].map(({ id, name }, i) => {
    const label = element('label');
    const input = element('input');
    Object.assign(input, { type: 'radio', name: 'type', value: id, defaultChecked: i === 0 });
    label.append(input, element('span', '', name));
    return label;
  }));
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
  $('hours-row').hidden = !hours;
  for (const id of ['leave-start', 'leave-end']) $(id).disabled = !hours;
  // The times say how many hours it is.
  const timed = hours && Boolean($('leave-start').value || $('leave-end').value);
  $('leave-start').required = $('leave-end').required = timed;
  $('leave-hours').disabled = !hours || timed;
  $('leave-save').textContent = holiday ? 'Save holiday' : 'Save leave';
}

for (const id of ['leave-start', 'leave-end']) $(id).addEventListener('input', chooseLength);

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
$('leave-form').addEventListener('submit', async (event) => {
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
    const saved = await ask({ action: 'saveHoliday', date: holiday.date, holiday });
    if (saved) renderDay(saved.day);
    return;
  }
  const hours = fields.span.value === 'hours';
  const reply = await ask({
    action: 'addLeave',
    date: day.date,
    leave: {
      type: fields.type.value,
      until: hours ? day.date : $('leave-until').value,
      hours: hours && !$('leave-hours').disabled ? $('leave-hours').valueAsNumber : 0,
      ...hours && $('leave-start').value ? { start: timeIn('leave-start'), end: timeIn('leave-end') } : {},
      note: $('leave-note').value.trim(),
    },
  });
  if (reply) renderDay(reply.day);
});

for (const button of document.querySelectorAll('[data-cancel]')) button.addEventListener('click', () => renderDay(day));
$('week-previous').addEventListener('click', () => day && openDay(shiftDate(day.date, -7)));
$('week-next').addEventListener('click', () => day && openDay(shiftDate(day.date, 7)));
$('pick-date').addEventListener('click', () => $('date').showPicker());
$('date').addEventListener('change', () => $('date').value && openDay($('date').value));

// Totals

function describeTotal(name, total) {
  return [
    name,
    `${formatHours(total.workedSeconds)} worked${total.days > 1 ? ` on ${total.days} days, ${formatHours(total.workedSeconds / total.days)} a day` : ''}`,
    total.lunchSeconds && `${formatHours(total.lunchSeconds)} lunch`,
    total.breakSeconds && `${formatHours(total.breakSeconds)} breaks`,
    total.leaveSeconds && `${formatHours(total.leaveSeconds)} leave`,
  ].filter(Boolean).join('\n');
}

async function openPeriod(date) {
  const unit = document.querySelector('[name="unit"]:checked').value;
  const reply = await ask({ action: 'report', unit, date });
  if (!reply) return;
  period = { ...reply.report, date };
  const { total, rows, leave } = period;
  $('period-label').textContent = period.label;
  $('period-worked').textContent = formatHours(total.workedSeconds);
  $('period-worked').dataset.tip = describeTotal(period.label, total);
  $('period-note').textContent = `Worked, without lunch and breaks${period.running ? '. The running session is not counted yet.' : ''}`;

  const { overtime } = period;
  $('period-overtime').hidden = !overtime;
  if (overtime) {
    const until = formatDate(overtime.until, { day: 'numeric', month: 'short' });
    $('period-change-label').textContent = 'Compared with the plan';
    $('period-change').textContent = formatDifference(overtime.changeSeconds);
    $('period-balance-label').textContent = `Balance on ${until}`;
    $('period-balance').textContent = formatDifference(overtime.balanceSeconds);
  }

  const longest = Math.max(1, ...rows.map((row) => row.workedSeconds + row.leaveSeconds));
  $('breakdown').hidden = !rows.length;
  $('breakdown').classList.toggle('no-leave', !total.leaveSeconds);
  $('breakdown').tBodies[0].replaceChildren(...rows.map((row) => {
    const line = element('tr');
    line.dataset.tip = describeTotal(row.label, row);
    // A week's label is "Week 52 (21 to 27 Dec 2026)"; the dates say enough here.
    const name = row.label.replace(/^Week \d+ \((.*?)( \d{4})?\)$/, '$1');
    const bars = element('div');
    for (const [kind, seconds] of [['work', row.workedSeconds], ['leave', row.leaveSeconds]]) {
      if (!seconds) continue;
      const bar = element('i', kind);
      bar.style.width = `${(seconds / longest) * 100}%`;
      bars.append(bar);
    }
    const cell = element('td', 'bars');
    cell.append(bars);
    line.append(element('td', '', name), cell,
      element('td', '', row.workedSeconds ? formatHours(row.workedSeconds) : '–'),
      element('td', '', row.leaveSeconds ? formatHours(row.leaveSeconds) : '–'));
    return line;
  }));
  renderPeriodProjects();
  const lines = leave.map((type) => [type.label, formatHours(type.leaveSeconds)]);
  for (const [kind, label] of [['public', 'Public holidays'], ['own', 'Own holidays']]) {
    const found = period.holidays.filter((holiday) => holiday.kind === kind && holiday.off);
    const count = found.reduce((sum, holiday) => sum + holiday.off, 0);
    const names = found.map((holiday) => `${formatDate(holiday.date, { day: 'numeric', month: 'short' })}: ${holiday.name}`);
    if (count) lines.push([label, `${count} ${count === 1 ? 'day' : 'days'}`, [label, ...names].join('\n')]);
  }
  $('period-leave').replaceChildren(...lines.map(([label, value, tip]) => {
    const item = element('li');
    item.append(element('span', '', label), element('span', '', value));
    if (tip) item.dataset.tip = tip;
    return item;
  }));
}

function renderPeriodProjects() {
  const { projects, total } = period;
  const longest = projects.reduce((most, project) => Math.max(most, project.workedSeconds), 1);
  $('period-projects').hidden = !projects.length;
  $('period-projects').tBodies[0].replaceChildren(...projects.map((project) => {
    const line = element('tr');
    line.dataset.tip = describeTotal(project.label, project);
    const bars = element('div');
    const bar = element('i', 'work');
    bar.style.width = `${(project.workedSeconds / longest) * 100}%`;
    bars.append(bar);
    const cell = element('td', 'bars');
    cell.append(bars);
    line.append(element('td', '', project.label), cell, element('td', '', formatHours(project.workedSeconds)),
      element('td', '', `${Math.round((project.workedSeconds / Math.max(1, total.workedSeconds)) * 100)}%`));
    return line;
  }));
}

$('unit').addEventListener('change', () => openPeriod(period?.date ?? status.date));
$('period-previous').addEventListener('click', () => openPeriod(period.previous));
$('period-next').addEventListener('click', () => openPeriod(period.next));
$('download').addEventListener('click', () => {
  const link = document.createElement('a');
  link.href = URL.createObjectURL(new Blob([period.markdown], { type: 'text/markdown' }));
  link.download = period.fileName;
  link.click();
});

// Settings

const WEEKDAYS = ['Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday', 'Sunday'];
$('each-day').tBodies[0].append(...WEEKDAYS.map((name) => {
  const row = element('tr');
  const hours = element('input');
  Object.assign(hours, { type: 'number', min: 0, max: 24, step: 'any', required: true, ariaLabel: `${name}, hours` });
  const lunch = element('input', 'switch');
  Object.assign(lunch, { type: 'checkbox', ariaLabel: `${name}, lunch` });
  lunch.setAttribute('role', 'switch');
  row.append(element('td', '', name), element('td'), element('td'));
  row.cells[1].append(hours);
  row.cells[2].append(lunch);
  return row;
}));

// Shows the days in the order of the week. dayRows stays Monday first.
const dayRows = [...$('each-day').tBodies[0].rows];
function sortWeekdays() {
  const first = (status.format.firstDay + 6) % 7;
  $('each-day').tBodies[0].append(...dayRows.slice(first), ...dayRows.slice(0, first));
}

async function openSettings() {
  sortWeekdays();
  $('first-day').value = status.format.firstDay;
  $('hours12').value = status.format.hours12 ? '12' : '';
  const { days, lunchStart, lunchEnd } = status.settings;
  fillTime('lunch-start', lunchStart);
  fillTime('lunch-end', lunchEnd);
  // Lunch on a free weekend follows the other days, so it says nothing here.
  const same = days.slice(1, 4).every((entry) => entry.hours === days[0].hours && entry.lunch === days[0].lunch)
    && !days[5].hours && !days[6].hours;
  fillDays(days);
  showEachDay(!same);
  $('settings-from').value = status.settingsFrom;
  $('settings-save').textContent = 'Save';
  $('balance-since').value = status.balance.since;
  $('balance-since').max = status.date;
  $('balance-opening').value = formatDifference(status.balance.openingMinutes * 60);
  $('balance-save').textContent = 'Save';
  renderProjectSettings();
  await openHolidays(status.date);
  await askBackup({ action: 'backup' });
}

async function askBackup(request) {
  const reply = await ask(request);
  if (!reply) return false;
  const { dir, count, last, folder } = reply.backup;
  const when = last === status.date ? 'today' : last && formatDate(last, { day: 'numeric', month: 'long' });
  $('backup-state').textContent = last ? `Last copy ${when}, ${count} in all` : 'No copy yet. The first one comes with your first entry.';
  $('backup-state').dataset.tip = `Your copies\n${dir}`;
  $('backup-folder').value = folder;
  return true;
}
$('backup-form').addEventListener('submit', async (event) => {
  event.preventDefault();
  // Windows puts quotes around a path that was copied.
  const folder = $('backup-folder').value.trim().replace(/^"(.*)"$/, '$1');
  if (await askBackup({ action: 'saveBackupFolder', folder })) $('backup-save').textContent = 'Saved';
});
$('backup-folder').addEventListener('input', () => { $('backup-save').textContent = 'Save folder'; });
$('backup-now').addEventListener('click', async () => {
  if (await askBackup({ action: 'backupNow' })) $('backup-now').textContent = 'Backed up';
});

function renderProjectSettings() {
  $('project-settings').hidden = !status.projects.length;
  $('project-settings').querySelector('ul').replaceChildren(...status.projects.map((name) => {
    const item = element('li', 'line');
    const rename = element('button', 'link', 'Rename');
    rename.type = 'button';
    rename.addEventListener('click', () => {
      const input = element('input');
      Object.assign(input, { type: 'text', maxLength: 100, value: name, ariaLabel: `New name of ${name}` });
      const save = async () => {
        if (await ask({ action: 'renameProject', project: name, newName: input.value })) renderProjectSettings();
      };
      const button = element('button', 'secondary', 'Save');
      button.type = 'button';
      button.addEventListener('click', save);
      onEnter(input, save);
      item.replaceChildren(input, button);
      input.select();
    });
    item.append(element('span', '', name), rename);
    return item;
  }));
}

// Country and holidays

let holidays;

async function openHolidays(date) {
  const reply = await ask({ action: 'holidays', date });
  if (reply) renderHolidays(reply.holidays);
}

function renderHolidays(newHolidays) {
  holidays = newHolidays;
  const { country, region, countries, year, days } = holidays;
  const chosen = countries.find((entry) => entry.code === country);
  $('country').replaceChildren(new Option('None', ''), ...countries.map((entry) => new Option(entry.name, entry.code)));
  $('country').value = country;
  $('region').replaceChildren(new Option('Whole country', ''), ...(chosen?.regions ?? []).map((entry) => new Option(entry.name, entry.code)));
  $('region').value = region;
  $('region-row').hidden = !chosen?.regions;
  $('usual-hours').hidden = !chosen;
  if (chosen) {
    const { hours } = usualHours(country);
    $('usual-hours').textContent = `Fill in ${USUAL_HOURS[country] ? 'common hours' : '8 hours a day'} for ${chosen.name}, ${Math.round(hours.reduce((sum, value) => sum + value) * 100) / 100} a week`;
  }

  const free = days.filter((entry) => entry.off).length;
  $('holiday-list').querySelector('summary').textContent = `${free} ${free === 1 ? 'holiday' : 'holidays'} in ${year}`;
  $('holiday-year').textContent = year;
  $('holiday-list').querySelector('ul').replaceChildren(...days.map((holiday) => {
    const item = element('li', 'line');
    const text = element('span', holidayClass(holiday), holiday.name);
    text.append(element('small', '', formatDate(holiday.date, { weekday: 'short', day: 'numeric', month: 'short' })));
    item.append(text, holidaySwitch(holiday));
    return item;
  }));
}

function holidaySwitch(holiday) {
  if (holiday.kind === 'own') {
    const button = element('button', 'link', 'Delete');
    button.type = 'button';
    button.addEventListener('click', () => deleteHoliday(holiday, () => openHolidays(`${holidays.year}-01-01`)));
    return button;
  }
  const input = element('input', 'switch');
  Object.assign(input, { type: 'checkbox', checked: holiday.off > 0, ariaLabel: `${holiday.name} is free` });
  input.setAttribute('role', 'switch');
  input.addEventListener('change', () => update(input.checked ? 1 : 0));
  return input;

  async function update(off) {
    if (await changeHoliday(holiday, off)) await openHolidays(`${holidays.year}-01-01`);
  }
}

async function saveCountry(country, region) {
  if (await ask({ action: 'saveCountry', country: { country, region } })) await openHolidays(`${holidays.year}-01-01`);
  else renderHolidays(holidays);
}
$('country').addEventListener('change', () => saveCountry($('country').value, ''));
$('region').addEventListener('change', () => saveCountry($('country').value, $('region').value));
$('year-previous').addEventListener('click', () => openHolidays(`${holidays.year - 1}-01-01`));
$('year-next').addEventListener('click', () => openHolidays(`${holidays.year + 1}-01-01`));

$('first-day').append(...WEEKDAYS.map((name, i) => new Option(name, (i + 1) % 7)));
for (const id of ['first-day', 'hours12']) {
  $(id).addEventListener('change', async () => {
    const format = { firstDay: Number($('first-day').value), hours12: Boolean($('hours12').value) };
    if (await ask({ action: 'saveFormat', format })) await openSettings();
  });
}

// Only fills in the form below, so nothing changes until it is saved.
$('usual-hours').addEventListener('click', () => {
  const { hours, lunch, noLunchOnFriday } = usualHours(holidays.country);
  const days = hours.map((value, i) => ({ hours: value, lunch: !(i === 4 && noLunchOnFriday) }));
  fillDays(days);
  showEachDay(days[5].hours > 0);
  if (timeIn('lunch-start')) fillTime('lunch-end', fromMinutes(toMinutes(timeIn('lunch-start')) + lunch));
  $('settings-save').textContent = 'Save these hours';
  $('settings-form').scrollIntoView({ block: 'start' });
});

// Reads hours such as 12:30, +12.5 or -3 as minutes.
function parseDifference(text) {
  const match = /^([+\-−]?)\s*(\d+)(?::([0-5]\d)|[.,](\d+))?$/.exec(text.trim() || '0');
  if (!match) return undefined;
  const [, sign, whole, minutes, fraction] = match;
  const total = Number(whole) * 60 + Number(minutes ?? 0) + Math.round(Number(`0.${fraction ?? 0}`) * 60);
  return sign && sign !== '+' ? -total : total;
}

$('balance-form').addEventListener('input', () => {
  $('balance-opening').setCustomValidity('');
  $('balance-save').textContent = 'Save';
});
$('balance-form').addEventListener('submit', async (event) => {
  event.preventDefault();
  const openingMinutes = parseDifference($('balance-opening').value);
  if (openingMinutes === undefined) {
    $('balance-opening').setCustomValidity('Enter hours such as +12:30 or -3.');
    $('balance-opening').reportValidity();
    return;
  }
  const balance = { since: $('balance-since').value, openingMinutes };
  if (!await ask({ action: 'saveBalance', balance })) return;
  $('balance-opening').value = formatDifference(openingMinutes * 60);
  $('balance-save').textContent = 'Saved';
});

const reminderSwitches = [...$('reminders').querySelectorAll('input')];
(async () => {
  const { reminders } = await chrome.storage.local.get('reminders');
  for (const input of reminderSwitches) input.checked = { ...REMINDERS, ...reminders }[input.name];
})();
$('reminders').addEventListener('change', async ({ target }) => {
  const { away } = await chrome.storage.local.get('away');
  if (target.name === 'away' && !target.checked && (away?.past?.length || away?.firstUse)
    && !await confirmDelete('Delete the recorded times away?', 'Kairos forgets when this computer was locked, asleep or not used. Your hours stay. This can\'t be undone.')) {
    target.checked = true;
    return;
  }
  await chrome.storage.local.set({ reminders: Object.fromEntries(reminderSwitches.map((input) => [input.name, input.checked])) });
});

function fillDays(days) {
  dayRows.forEach((row, i) => {
    row.querySelector('[type="number"]').value = days[i].hours;
    row.querySelector('.switch').checked = days[i].lunch;
  });
  const total = days.reduce((sum, entry) => sum + entry.hours, 0);
  $('weekly').value = Math.round(total * 100) / 100;
  $('daily').value = days[0].hours;
  $('lunch-days').checked = days[0].lunch;
  $('lunch-friday').checked = days[4].lunch;
}

function showEachDay(each) {
  $('same-hours').hidden = each;
  $('each-day').hidden = !each;
  for (const input of $('same-hours').querySelectorAll('input')) input.disabled = each;
  for (const input of $('each-day').querySelectorAll('input')) input.disabled = !each;
  $('each-day-toggle').textContent = each ? 'Same hours Monday to Thursday' : 'Set each day separately';
  showSums();
}

function plannedDays() {
  if (!$('each-day').hidden) {
    return dayRows.map((row) => ({
      hours: row.querySelector('[type="number"]').valueAsNumber || 0,
      lunch: row.querySelector('.switch').checked,
    }));
  }
  const daily = $('daily').valueAsNumber || 0;
  const friday = Math.round((($('weekly').valueAsNumber || 0) - 4 * daily) * 10000) / 10000;
  const usual = { hours: daily, lunch: $('lunch-days').checked };
  const free = { ...usual, hours: 0 };
  return [usual, usual, usual, usual, { hours: friday, lunch: $('lunch-friday').checked }, free, free];
}

function showSums() {
  const days = plannedDays();
  const friday = days[4].hours;
  $('friday').textContent = friday < 0 ? 'More than the week' : friday ? formatHours(Math.round(friday * 60) * 60) : 'Free';
  $('week-hours').textContent = formatHours(Math.round(days.reduce((sum, entry) => sum + entry.hours, 0) * 60) * 60);
}

$('each-day-toggle').addEventListener('click', () => {
  const each = $('each-day').hidden;
  const days = plannedDays();
  days[4].hours = Math.max(0, days[4].hours);
  fillDays(days);
  showEachDay(each);
  $('settings-save').textContent = 'Save';
});
$('settings-form').addEventListener('input', () => {
  $('settings-save').textContent = 'Save';
  showSums();
});
$('settings-form').addEventListener('submit', async (event) => {
  event.preventDefault();
  const days = plannedDays();
  if (days[4].hours < 0) {
    $('error').textContent = 'Monday to Thursday is already more than the week.';
    return;
  }
  const settings = { days, lunchStart: timeIn('lunch-start'), lunchEnd: timeIn('lunch-end') };
  if (await ask({ action: 'saveSettings', settings, from: $('settings-from').value })) $('settings-save').textContent = 'Saved';
});

$('palette').append(...PALETTES.map((name) => {
  const label = element('label');
  const input = element('input');
  Object.assign(input, { type: 'radio', name: 'palette', value: name, ariaLabel: name });
  const swatch = element('span');
  swatch.dataset.palette = name;
  label.dataset.tip = `${name[0].toUpperCase()}${name.slice(1)}`;
  label.append(input, swatch);
  return label;
}));
for (const input of document.querySelectorAll('[name="theme"], [name="palette"]')) {
  const current = { theme: localStorage.theme ?? 'light dark', palette: localStorage.palette ?? PALETTES[0] }[input.name];
  input.checked = input.value === current;
  input.addEventListener('change', () => {
    localStorage[input.name] = input.value;
    applyTheme();
    showPanelChoice();
  });
}
// The dark colors have no light panel.
function showPanelChoice() {
  $('panel-row').hidden = localStorage.theme === 'dark';
}
showPanelChoice();
$('light-panel').checked = localStorage.panel === 'light';
$('light-panel').addEventListener('change', () => {
  localStorage.panel = $('light-panel').checked ? 'light' : 'dark';
  applyTheme();
});

if (navigator.platform.startsWith('Mac')) {
  $('setup-where').textContent = 'Run this once in Terminal:';
  $('setup-command').textContent = 'sh ~/Kairos/setup.sh';
  $('setup-note').textContent = 'If Kairos is in another folder, run ./kairos browser install there. Then open this again.';
}

// First start

let countries;
async function openWelcome() {
  const reply = await ask({ action: 'holidays', date: status.date });
  if (!reply) return;
  countries = reply.holidays.countries;
  $('new-country').replaceChildren(new Option('Another country', ''), ...countries.map(({ name, code }) => new Option(name, code)));
  $('new-country').value = guessCountry(countries);
  fillWelcome();
  show('welcome');
}

$('new-days').append(...WEEKDAYS.map((name) => {
  const label = element('label');
  const input = element('input');
  Object.assign(input, { type: 'checkbox', ariaLabel: name });
  label.append(input, element('span', '', name.slice(0, 2)));
  return label;
}));
const newDays = [...$('new-days').querySelectorAll('input')];

function fillWelcome() {
  const country = $('new-country').value;
  const { hours, lunch } = usualHours(country || 'US');
  const regions = countries.find(({ code }) => code === country)?.regions ?? [];
  $('new-region').replaceChildren(new Option('Whole country', ''), ...regions.map(({ name, code }) => new Option(name, code)));
  $('new-region-row').hidden = !regions.length;
  $('new-weekly').value = Math.round(hours.reduce((sum, value) => sum + value) * 100) / 100;
  $('new-lunch').value = lunch;
  newDays.forEach((input, i) => { input.checked = hours[i] > 0; });
}
$('new-country').addEventListener('change', fillWelcome);

$('welcome-form').addEventListener('submit', async (event) => {
  event.preventDefault();
  const country = $('new-country').value;
  const usual = usualHours(country || 'US');
  const weekly = $('new-weekly').valueAsNumber;
  const count = newDays.filter((input) => input.checked).length;
  if (!count) {
    $('error').textContent = 'Choose at least one work day.';
    return;
  }
  // A country's usual week may have a short day. A changed one is spread evenly.
  const asUsual = Math.abs(usual.hours.reduce((sum, value) => sum + value) - weekly) < 0.01
    && newDays.every((input, i) => input.checked === usual.hours[i] > 0);
  const minutes = $('new-lunch').valueAsNumber;
  const days = newDays.map((input, i) => ({
    hours: asUsual ? usual.hours[i] : input.checked ? weekly / count : 0,
    lunch: minutes > 0 && !(asUsual && i === 4 && usual.noLunchOnFriday),
  }));
  const settings = { days, lunchStart: '12:00', lunchEnd: fromMinutes(720 + (minutes || 30)) };
  const format = country ? { firstDay: weekIn(country).firstDay % 7, hours12: usesHours12(country) } : status.format;
  // Older days that are added or imported later follow these hours too.
  for (const request of [
    { action: 'saveSettings', settings, from: '2000-01-01' },
    { action: 'saveFormat', format },
    { action: 'saveCountry', country: { country, region: $('new-region').value } },
  ]) if (!await ask(request)) return;
  show('now');
});

$('version').textContent = `Version ${chrome.runtime.getManifest().version}`;

setInterval(tick, 1000);
(async () => {
  if (!await ask({ action: 'status' })) return;
  if (location.hash === '#settings') {
    // The dashboard shows only this part of the page.
    show('settings');
    $('nav').hidden = true;
    await openSettings();
  } else if (status.isNew) {
    await openWelcome();
  } else {
    show('now');
  }
})();
