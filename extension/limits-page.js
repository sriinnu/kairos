// The page to choose work time limits. Kairos keeps them; all lengths are minutes.

const $ = (id) => document.getElementById(id);
let data; // Kairos's last answer

function element(tag, className, ...children) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  node.append(...children);
  return node;
}

async function ask(request) {
  $('error').textContent = '';
  const reply = await chrome.runtime.sendMessage(request);
  if (reply.notConnected) {
    $('overview').hidden = true;
    $('setup').hidden = false;
    return false;
  }
  if (reply.error) {
    $('error').textContent = `${reply.error[0].toUpperCase()}${reply.error.slice(1)}.`;
    return false;
  }
  data = reply.limits;
  show();
  return true;
}

// Hours are written as 12, 4.5, 4,5 or 4:30.
const writeHours = (minutes) => (!minutes ? '' : minutes % 60 ? formatHours(minutes * 60) : String(minutes / 60));
function readHours(text) {
  const match = /^(\d{1,3})(?::([0-5]\d)|[.,](\d{1,2}))?$/.exec(text.trim());
  if (!match) return undefined;
  return Number(match[1]) * 60 + Number(match[2] ?? 0) + Math.round(Number(`0.${match[3] ?? 0}`) * 60);
}

const countryOf = (code) => data.countries.find(({ country, also }) => country === code || also?.includes(code));
// What a country fills in. Limits for only some jobs have to be chosen here.
function limitsFrom(code) {
  const country = countryOf(code || data.holidayCountry);
  return country && (code || !country.optional) ? country.limits : {};
}

function show() {
  $('overview').hidden = false;
  const { choice, limits, holidayCountry, countries } = data;
  const own = countryOf(holidayCountry);
  $('country').replaceChildren(
    new Option(`Same as public holidays${own ? ` (${own.name})` : holidayCountry ? ` (${holidayCountry}, not known)` : ' (none chosen)'}`, ''),
    ...countries.map(({ country, name }) => new Option(name, country)),
  );
  $('country').value = choice.country;
  $('on').checked = !choice.off;
  $('early').value = choice.early;
  showCountry();
  fill(limits);
}

function showCountry() {
  $('limits').classList.toggle('off', !$('on').checked);
  const code = $('country').value;
  const country = countryOf(code || data.holidayCountry);
  $('country-note').textContent = country?.note
    ?? 'Kairos doesn\'t know the limits there, so nothing is filled in. Enter your own, or choose a country.';
  $('sources').hidden = !country;
  $('sources').replaceChildren('Sources: ', ...(country?.sources ?? []).flatMap(({ title, url }, i) => {
    const link = element('a', '', title);
    link.href = url;
    link.target = '_blank';
    link.rel = 'noreferrer';
    return i ? [', ', link] : [link];
  }));
}

function field(value, label, type = 'text') {
  const input = element('input');
  input.type = type;
  input.value = value;
  input.autocomplete = 'off';
  input.setAttribute('aria-label', label);
  return input;
}

function row(name, ...children) {
  const remove = element('button', 'link', 'Remove');
  remove.type = 'button';
  remove.setAttribute('aria-label', `Remove this ${name}`);
  const item = element('li', '', ...children, remove);
  remove.addEventListener('click', () => {
    item.remove();
    changed();
  });
  return item;
}

function breakRow({ after, minutes, part } = { after: 360, minutes: 30, part: 1 }) {
  const item = row('break', element('span', '', 'After'), field(writeHours(after), 'Hours of work'),
    element('span', '', 'hours of work,'), field(minutes, 'Minutes of break', 'number'), element('span', '', 'minutes'));
  item.dataset.part = part;
  if (part > 1) item.append(element('small', '', part >= minutes ? 'In one piece' : `Pauses of ${part} minutes or more count`));
  return item;
}

function averageRow({ minutes, weeks } = { minutes: 2880, weeks: 17 }) {
  const item = row('average', field(writeHours(minutes), 'Hours a week'),
    element('span', '', 'hours a week over'), field(weeks, 'Weeks', 'number'), element('span', '', 'weeks'));
  const state = data.averages.find((entry) => entry.minutes === minutes && entry.weeks === weeks);
  if (state) {
    item.append(element('small', '', state.known
      ? `You are at ${formatHours(state.now * 60)} hours a week, up to last week`
      : 'Your average shows here after 4 weeks of entries'));
  }
  return item;
}

function fill(limits) {
  for (const id of ['day', 'week', 'rest']) {
    $(`limit-${id}`).value = writeHours(limits[id]);
    $(`limit-${id}`).removeAttribute('aria-invalid');
  }
  $('breaks').replaceChildren(...(limits.breaks ?? []).map(breakRow));
  $('averages').replaceChildren(...(limits.averages ?? []).map(averageRow));
  changed();
}

// Reads the form and marks what can't be read.
function read() {
  let good = true;
  const check = (input, value, least, most) => {
    const right = value !== undefined && value >= least && value <= most;
    input.setAttribute('aria-invalid', String(!right));
    good &&= right;
    return value;
  };
  const length = (input, most) => check(input, readHours(input.value), 60, most);
  const limits = {};
  for (const [id, most] of [['day', 1440], ['week', 10080], ['rest', 1440]]) {
    const input = $(`limit-${id}`);
    input.removeAttribute('aria-invalid');
    if (input.value.trim() && input.value.trim() !== '0') limits[id] = length(input, most);
  }
  const breaks = [...$('breaks').children].map((item) => {
    const [after, minutes] = item.querySelectorAll('input');
    const needed = check(minutes, minutes.valueAsNumber, 1, 240);
    return { after: length(after, 1440), minutes: needed, part: Math.min(Number(item.dataset.part), needed) };
  });
  const averages = [...$('averages').children].map((item) => {
    const [minutes, weeks] = item.querySelectorAll('input');
    return { minutes: length(minutes, 10080), weeks: check(weeks, weeks.valueAsNumber, 2, 52) };
  });
  if (averages.length) limits.averages = averages;
  if (breaks.length) limits.breaks = breaks;
  const usual = limitsFrom($('country').value);
  // Normal hours stay normal hours while they are the country's.
  if (usual.overtime && usual.day === limits.day && usual.week === limits.week) limits.overtime = true;
  check($('early'), $('early').valueAsNumber, 0, 240);
  return good && limits;
}

const sorted = (value) => JSON.stringify(value, (key, entry) => (entry && typeof entry === 'object' && !Array.isArray(entry)
  ? Object.fromEntries(Object.entries(entry).sort()) : entry));
const isUsual = (limits) => sorted(limits) === sorted(limitsFrom($('country').value));

function changed() {
  $('save').textContent = 'Save';
  const limits = read();
  const country = countryOf($('country').value || data.holidayCountry);
  $('reset').hidden = !country || (limits && isUsual(limits));
  $('reset').textContent = `Use the usual ones for ${country?.name}`;
}

$('form').addEventListener('input', (event) => {
  if (event.target === $('country')) {
    showCountry();
    fill(limitsFrom($('country').value));
  }
  if (event.target === $('on')) showCountry();
  changed();
});
$('reset').addEventListener('click', () => fill(limitsFrom($('country').value)));
for (const [id, list, make] of [['add-break', 'breaks', breakRow], ['add-average', 'averages', averageRow]]) {
  $(id).addEventListener('click', () => {
    $(list).append(make());
    changed();
    $(list).lastElementChild.querySelector('input').focus();
  });
}
$('form').addEventListener('submit', async (event) => {
  event.preventDefault();
  const limits = read();
  if (!limits) {
    $('error').textContent = 'Please check the marked fields. Hours can be 12, 4.5 or 4:30.';
    document.querySelector('[aria-invalid="true"]').focus();
    return;
  }
  const choice = { off: !$('on').checked, country: $('country').value, early: $('early').valueAsNumber };
  if (!isUsual(limits)) choice.own = limits;
  if (await ask({ action: 'saveLimits', limits: choice })) $('save').textContent = 'Saved';
});

ask({ action: 'limits' });
