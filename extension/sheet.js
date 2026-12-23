// A timesheet for a week or a month, to print, save as PDF or open in Excel. The
// preview is the page that gets printed. Kairos has the hours; see sheet-rows.js.

const $ = (id) => document.getElementById(id);
const PAPERS = { a4: ['210mm', '297mm'], letter: ['8.5in', '11in'] };
// The room around a day, from airy to tight. The first with which all fits on one page is taken.
const ROW_SPACE = [1.05, 0.9, 0.75, 0.6, 0.45, 0.3];
const TICKS = ['signatures', 'overtime', 'kinds', 'notes', 'entries', 'projects'];

const place = { unit: 'month', date: '' };
let data; // Kairos's answer for the period
let sheet; // what sheetRows made of it
// Private things are off until the person asks for them.
let choices = {
  name: '', employers: {}, look: 'color',
  signatures: true, overtime: true, kinds: false, notes: false, entries: false, projects: false,
};
let project; // undefined for everything

function element(tag, className, ...children) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  node.append(...children);
  return node;
}
const plural = (count, word) => `${count} ${word}${count === 1 ? '' : 's'}`;
const duration = (minutes) => formatHours(minutes * 60);
const clock = (minutes) => showTime(fromMinutes(minutes));
const today = () => new Date().toLocaleDateString('sv');

async function ask(request) {
  $('error').textContent = '';
  const reply = await chrome.runtime.sendMessage(request);
  if (reply.notConnected) {
    for (const id of ['tools', 'sheet-page']) $(id).hidden = true;
    $('setup').hidden = false;
    return undefined;
  }
  if (reply.error) {
    $('error').textContent = `${reply.error[0].toUpperCase()}${reply.error.slice(1)}.`;
    return undefined;
  }
  return reply;
}

// Period

function go(changes) {
  Object.assign(place, changes);
  location.hash = `#${place.unit}/${place.date}`;
}
function readAddress() {
  const [unit, date] = location.hash.slice(1).split('/');
  place.unit = unit === 'week' ? 'week' : 'month';
  place.date = /^\d{4}-\d\d-\d\d$/.test(date) ? date : today();
}

let latestLoad = 0;
async function load() {
  const load = ++latestLoad;
  const reply = await ask({ action: 'dashboard', unit: place.unit, date: place.date });
  if (!reply || load !== latestLoad) return;
  const sessions = reply.dashboard.days.flatMap((day) => day.sessions);
  if (sessions.some((session) => session.workedSeconds === undefined)) {
    $('error').textContent = 'The Kairos program on this computer is older than the extension. Update both.';
    return;
  }
  data = reply.dashboard;
  const projects = [...new Set(sessions.map((session) => session.project).filter(Boolean))].sort((a, b) => a.localeCompare(b));
  if (project !== undefined && !projects.includes(project)) project = undefined;
  $('project').replaceChildren(new Option('All work', ''), ...projects.map((name) => new Option(name, name)));
  $('project').value = project ?? '';
  $('project-field').hidden = $('projects-check').hidden = !projects.length;
  document.querySelector(`[name="unit"][value="${place.unit}"]`).checked = true;
  $('period').textContent = data.report.label;
  $('back').href = `dashboard.html#overview/${place.unit}/${place.date}`;
  $('sheet-page').hidden = false;
  showChoices();
  render();
}

// Choices

const employerKey = () => (project === undefined ? '' : `project ${project}`);
function showChoices() {
  $('name').value = choices.name;
  $('employer').value = choices.employers[employerKey()] ?? '';
  $('employer-label').textContent = project === undefined ? 'Employer' : 'Client';
  for (const name of TICKS) document.querySelector(`[name="${name}"]`).checked = choices[name];
  for (const name of ['look', 'paper']) document.querySelector(`[name="${name}"][value="${choices[name]}"]`).checked = true;
  $('date-style').value = choices.date;
  // A sheet for one project has no leave, holidays or overtime.
  for (const label of document.querySelectorAll('.whole')) label.hidden = project !== undefined;
  $('projects-check').hidden ||= $('project-field').hidden;
}
$('options').addEventListener('input', async (event) => {
  const { id, name, type, value, checked } = event.target;
  if (id === 'project') {
    project = value || undefined;
    showChoices();
  } else if (id === 'name') choices.name = value.trim();
  else if (id === 'employer') choices.employers[employerKey()] = value.trim();
  else if (id === 'date-style') choices.date = value;
  else choices[name] = type === 'checkbox' ? checked : value;
  render();
  await chrome.storage.local.set({ sheet: choices });
});
$('options').addEventListener('submit', (event) => event.preventDefault());

// The sheet

// What both the paper and the Excel file show.
function content() {
  const { totals, inexact } = sheet;
  const whole = project === undefined;
  const columns = [
    { key: 'day', name: 'Day', text: true }, { key: 'date', name: 'Date', text: true },
    { key: 'start', name: 'Start' }, { key: 'end', name: 'End' }, { key: 'pause', name: 'Break' }, { key: 'worked', name: 'Worked' },
    whole && { key: 'leave', name: 'Leave' },
    whole && choices.projects && !$('project-field').hidden && { key: 'project', name: 'Project', text: true },
    (whole || choices.notes) && { key: 'remarks', name: whole ? 'Remarks' : 'Notes', text: true },
  ].filter(Boolean);

  const figures = [];
  if (whole && choices.overtime) figures.push({ name: 'Planned', minutes: totals.planned });
  figures.push({ name: 'Worked', minutes: totals.worked, detail: `on ${plural(totals.days, 'day')}` });
  if (whole) {
    for (const [name, minutes] of totals.leave) figures.push({ name, minutes });
    if (totals.holidays) figures.push({ name: 'Public holidays', days: totals.holidays });
  }
  if (totals.until) {
    const until = totals.until < data.to ? `until ${writeDate(totals.until, choices.date)}` : '';
    figures.push({ name: 'Difference to plan', minutes: totals.change, signed: true, detail: until });
    figures.push({ name: 'Overtime balance', minutes: totals.balance, signed: true, detail: `on ${writeDate(totals.until, choices.date)}` });
  }
  const notes = [
    totals.timeOff && `${duration(totals.timeOff)} of the leave is time off taken from the overtime balance.`,
    inexact && 'Seconds are counted too, so worked hours can differ from the times shown by a minute.',
  ].filter(Boolean);
  const employer = choices.employers[employerKey()] ?? '';
  const who = [['Name', choices.name], [whole ? 'Employer' : 'Client', employer], ['Project', project]].filter(([, value]) => value);
  const signatures = !choices.signatures ? [] : [choices.name || (whole ? 'Employee' : 'Contractor'), employer || (whole ? 'Employer' : 'Client')]
    .map((name) => `Date and signature, ${name}`);
  return { columns, figures, notes, who, signatures };
}
const remarkText = ({ text, start, end, note }) => [start ? `${text}, ${showTime(start)} to ${showTime(end)}` : text, note].filter(Boolean).join(': ');
const figureText = ({ minutes, days, signed }) => (days ? plural(days, 'day') : signed ? formatDifference(minutes * 60) : duration(minutes));

function render() {
  sheet = sheetRows(data, choices, project);
  const { columns, figures, notes, who, signatures } = content();
  const { lines, totals, running } = sheet;
  $('running').hidden = !running.length;
  $('running').textContent = running.length ? `Work that began on ${writeDate(running[0], choices.date)} has no end yet, so it's not on the sheet.` : '';

  const paper = $('paper');
  paper.className = choices.look;
  $('paper-period').textContent = data.report.label;
  $('paper-who').replaceChildren(...who.flatMap(([name, value]) => [element('dt', '', name), element('dd', '', value)]));

  const show = (line, key) => {
    if (key === 'day') return line.first ? WEEKDAYS[line.weekday] : '';
    if (key === 'date') return line.first ? writeDate(line.date, choices.date) : '';
    if (key === 'project') return line.project;
    if (key === 'remarks') return [...line.remarks.map((remark) => element('span', `remark ${remark.kind}`, remarkText(remark))), element('span', 'note', line.note)];
    if (key === 'leave') return line.leave ? duration(line.leave) : '';
    if (line.start === undefined) return '';
    if (key === 'end') return line.end >= DAY ? [clock(line.end), element('sup', '', '+1')] : clock(line.end);
    if (key === 'start') return clock(line.start);
    return duration(line[key]);
  };
  const cells = (tag, value) => columns.map((column) =>
    element(tag, `${column.key} ${column.text ? 'text' : ''} ${column.key === 'remarks' ? 'wide' : ''}`, ...[value(column)].flat()));
  paper.querySelector('thead tr').replaceChildren(...cells('th', (column) => column.name));
  const firstDay = new Date(`${data.from}T00:00Z`).getUTCDay();
  const weekStart = place.unit === 'week' ? firstDay : weekday;
  paper.querySelector('tbody').replaceChildren(...lines.map((line, i) =>
    element('tr', `${line.first ? 'day' : ''} ${line.first && i && line.weekday === weekStart ? 'week' : ''} ${line.free ? 'free' : ''}`, ...cells('td', ({ key }) => show(line, key)))));
  paper.querySelector('tfoot tr').replaceChildren(...cells('td', ({ key }) =>
    ({ day: 'Total', worked: duration(totals.worked), leave: totals.allLeave ? duration(totals.allLeave) : '' })[key] ?? ''));

  $('paper-totals').replaceChildren(...figures.map((figure) => {
    const decimal = figure.days ? '' : `${(figure.minutes / 60).toFixed(2).replace('-', '−')} h`;
    return element('div', '', element('dt', '', figure.name), element('dd', '', figureText(figure),
      ...[decimal, figure.detail].filter(Boolean).map((text) => element('small', '', text))));
  }));
  $('paper-notes').textContent = notes.join(' ');
  $('paper-signatures').replaceChildren(...signatures.map((text) => element('p', '', text)));
  fit();
  document.title = fileName();
}

function fit() {
  const [width, height] = PAPERS[choices.paper];
  const paper = $('paper');
  paper.style.setProperty('--paper-width', width);
  paper.style.setProperty('--paper-height', height);
  $('page-size').textContent = `@page { size: ${width} ${height}; margin: 12mm 14mm; }`;
  const needed = () => paper.lastElementChild.getBoundingClientRect().bottom - paper.getBoundingClientRect().top;
  // One page without the margin at the bottom, and a little less, because a printer rounds.
  const mm = 96 / 25.4;
  const room = (choices.paper === 'a4' ? 297 : 279.4) * mm - 13 * mm;
  // Too long for one page: easy to read on two.
  const space = ROW_SPACE.find((size) => {
    paper.style.setProperty('--row', `${size}mm`);
    return needed() <= room;
  }) ?? ROW_SPACE[1];
  paper.style.setProperty('--row', `${space}mm`);
}

// Also the name that the browser suggests for the PDF.
function fileName() {
  const period = data.report.fileName.replace(/^kairos-|\.md$/g, '');
  return ['Timesheet', period, project, choices.name].filter(Boolean).join(' ').replace(/[\\/:*?"<>|\0-\x1f]/g, '-');
}

// Excel

function excelFile() {
  const { columns, figures, notes, who, signatures } = content();
  const color = choices.look === 'color';
  const theme = getComputedStyle(document.documentElement);
  const hex = (name) => theme.getPropertyValue(name).trim().slice(1).toUpperCase();
  const ink = color ? hex('--ink') : '000000';
  const light = (part) => [0, 2, 4].map((at) => Math.round(255 - (255 - parseInt(ink.slice(at, at + 2), 16)) * part).toString(16).padStart(2, '0')).join('').toUpperCase();
  const band = color ? { fill: ink, color: 'FFFFFF' } : {};
  const free = color ? light(0.06) : 'F1F1F1';
  const time = hours12 ? '[$-409]h:mm AM/PM' : 'hh:mm';

  const styles = {
    title: { ...band, bold: true, size: 20 }, who: { ...band, size: 11 },
    head: { bold: true }, headIndent: { bold: true, indent: 1 }, headRight: { bold: true, align: 'right' },
    label: {}, detail: { color: light(0.75) }, after: { color: light(0.75), indent: 1 }, sign: { top: 'thin' }, decimal: { format: '0.00', align: 'right' },
    signed: { align: 'right' }, hours: { format: '[h]:mm', align: 'right' }, days: { align: 'right' },
    totalText: { bold: true, top: 'medium' }, totalHours: { bold: true, top: 'medium', format: '[h]:mm', align: 'right' },
  };
  const FORMATS = { date: DATES[choices.date].excel, start: time, end: time, pause: '[h]:mm', worked: '[h]:mm', leave: '[h]:mm' };
  for (const [name, more] of [['', {}], ['Free', { fill: free }]]) {
    for (const top of ['', 'Top']) {
      for (const { key, text } of columns) {
        styles[key + name + top] = { ...more, format: FORMATS[key], align: text ? 'left' : 'right', wrap: key === 'remarks', indent: key === 'remarks' || key === 'project' ? 1 : 0, bold: key === 'worked', ...top && { top: 'hair' } };
      }
    }
  }

  const rows = [];
  const heights = {};
  const merges = [];
  const across = (value, style, height) => {
    merges.push([rows.length, 0, columns.length - 1]);
    if (height) heights[rows.length] = height;
    rows.push(columns.map((_, i) => (i ? { style } : { value, style })));
  };
  across(`Timesheet, ${data.report.label}`, 'title', 36);
  for (const [name, value] of who) across(`${name}: ${value}`, 'who', 18);
  rows.push([]);
  const repeat = rows.length;
  heights[repeat] = 20;
  rows.push(columns.map(({ key, name, text }) => ({ value: name, style: !text ? 'headRight' : key === 'day' || key === 'date' ? 'head' : 'headIndent' })));

  const { lines, totals } = sheet;
  const first = rows.length + 1;
  // Excel counts days since the end of 1899, and a time is a part of a day.
  const dayNumber = (date) => Date.parse(`${date}T00:00Z`) / 86400000 + 25569;
  const values = {
    day: (line) => WEEKDAYS[line.weekday],
    date: (line) => dayNumber(line.date),
    leave: (line) => (line.leave ? line.leave / DAY : undefined),
    project: (line) => line.project,
    remarks: (line) => [...line.remarks.map(remarkText), line.note].filter(Boolean).join('; '),
  };
  for (const line of lines) {
    const style = `${line.free ? 'Free' : ''}${line.first ? 'Top' : ''}`;
    rows.push(columns.map(({ key }) => ({
      value: values[key] ? values[key](line) : line.start === undefined ? undefined : line[key] / DAY,
      style: key + style,
    })));
  }
  const last = rows.length;
  const sum = (key) => {
    const letter = xlsxColumn(columns.findIndex((column) => column.key === key));
    return lines.length ? `SUM(${letter}${first}:${letter}${last})` : undefined;
  };
  const totalRow = rows.length + 1;
  heights[rows.length] = 20;
  rows.push(columns.map(({ key }) => {
    if (key === 'day') return { value: 'Total', style: 'totalText' };
    if (key === 'worked') return { value: totals.worked / DAY, formula: sum(key), style: 'totalHours' };
    if (key === 'leave') return { value: totals.allLeave / DAY, formula: sum(key), style: 'totalHours' };
    return { style: 'totalText' };
  }));

  // The name goes over three columns, then hours, decimal hours and the rest.
  rows.push([], [{ value: 'Summary', style: 'head' }, undefined, undefined, { value: 'Hours', style: 'headRight' }, { value: 'Decimal', style: 'headRight' }]);
  const worked = `${xlsxColumn(columns.findIndex((column) => column.key === 'worked'))}${totalRow}`;
  for (const figure of figures) {
    const row = rows.length + 1;
    merges.push([rows.length, 0, 2]);
    const detail = figure.detail && { value: figure.detail, style: 'after' };
    if (figure.days) rows.push([{ value: `${figure.name} (days)`, style: 'label' }, undefined, undefined, { value: figure.days, style: 'days' }]);
    // Excel can't show a time below zero, so a difference has its real number as decimal hours.
    else if (figure.signed) rows.push([{ value: figure.name, style: 'label' }, undefined, undefined, { value: figureText(figure), style: 'signed' }, { value: figure.minutes / 60, style: 'decimal' }, detail]);
    else {
      rows.push([{ value: figure.name, style: 'label' }, undefined, undefined,
        { value: figure.minutes / DAY, style: 'hours', formula: figure.name === 'Worked' ? worked : undefined },
        { value: figure.minutes / 60, style: 'decimal', formula: `D${row}*24` }, detail]);
    }
  }
  if (notes.length) rows.push([]);
  for (const note of notes) rows.push([{ value: note, style: 'detail' }]);
  if (signatures.length) {
    rows.push([], [], []);
    const half = Math.max(4, columns.length - 3);
    rows.push(columns.map((_, i) => (i === 0 ? { value: signatures[0], style: 'sign' } : i === half ? { value: signatures[1], style: 'sign' } : i === half - 1 ? undefined : { style: 'sign' })));
  }

  const widths = columns.map(({ key }) => ({ day: 7, date: 14, project: 20, remarks: 38 })[key] ?? 11);
  return xlsx({ name: 'Timesheet', rows, widths, heights, merges, styles, paper: choices.paper, repeat });
}

$('excel').addEventListener('click', () => {
  if (!data) return;
  const link = element('a');
  link.href = URL.createObjectURL(new Blob([excelFile()], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' }));
  link.download = `${fileName()}.xlsx`;
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 60_000);
});
$('print').addEventListener('click', () => data && window.print());

$('unit').addEventListener('change', (event) => go({ unit: event.target.value }));
$('previous').addEventListener('click', () => data && go({ date: data.report.previous }));
$('next').addEventListener('click', () => data && go({ date: data.report.next }));
$('period').addEventListener('click', () => $('date').showPicker());
$('date').addEventListener('change', () => $('date').value && go({ date: $('date').value }));
window.addEventListener('hashchange', () => {
  readAddress();
  load();
});

let weekday = 1; // the first day of the week
(async () => {
  readAddress();
  const { sheet: saved } = await chrome.storage.local.get('sheet');
  const reply = await ask({ action: 'status' });
  if (!reply) return;
  useFormat(reply.status.format);
  weekday = reply.status.format.firstDay;
  const country = await ask({ action: 'holidays', date: place.date });
  if (!country) return;
  choices = { ...choices, ...usualIn(country.holidays.country), ...saved };
  $('date-style').replaceChildren(...Object.keys(DATES).map((style) => new Option(writeDate(`${place.date.slice(0, 4)}-12-31`, style), style)));
  await load();
})().catch((error) => { $('error').textContent = error.message; });
