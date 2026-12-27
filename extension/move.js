// Saves everything to one file, and brings in such a file from another computer.
// Kairos does the work; this page adds what the browser keeps, such as the colors.

const $ = (id) => document.getElementById(id);
const PAGES = ['choose', 'review', 'done', 'setup'];
const HOST = 'com.kairos.host'; // as in background.js
const THEMES = ['light', 'dark', 'light dark'];

let file; // the text of the chosen file
let before; // the name of what the last import saved first

const plural = (count, word, words = `${word}s`) => `${count.toLocaleString('en-GB')} ${count === 1 ? word : words}`;
const entries = (count) => plural(count, 'entry', 'entries');
const formatDate = (date) =>
  new Date(`${date}T00:00Z`).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' });
// Times from Kairos are already in the right time zone.
const clockOf = (time) => showTime(time.slice(11, 16));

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

function checked(reply) {
  if (reply.notConnected) {
    show('setup');
    throw new Error('');
  }
  if (/^unknown action/.test(reply.error)) throw new Error('The Kairos program on this computer is older than the extension. Update both.');
  if (reply.error) throw new Error(`${reply.error[0].toUpperCase()}${reply.error.slice(1)}.`);
  return reply;
}
const ask = async (request) => checked(await chrome.runtime.sendMessage(request));

// Runs one step at a time and shows what went wrong.
async function run(button, step) {
  showError('');
  button.disabled = true;
  try {
    await step();
  } catch (error) {
    showError(error.message);
  }
  button.disabled = false;
}

// What the browser keeps itself

function portableSettings({ reminders, timesheetCodes, lunch, sheet }) {
  const clean = {};
  const record = (value) => value && typeof value === 'object' && !Array.isArray(value);
  if (record(sheet)) clean.sheet = sheetOptions(sheet);
  if (record(reminders)) {
    const keys = ['leave', 'start', 'end', 'limit', 'away'];
    clean.reminders = Object.fromEntries(keys.filter((key) => typeof reminders[key] === 'boolean').map((key) => [key, reminders[key]]));
  }
  if (record(timesheetCodes)) {
    clean.timesheetCodes = Object.fromEntries(Object.entries(timesheetCodes).filter(([, kind]) => typeof kind === 'string'));
  }
  if (record(lunch) && typeof lunch.id === 'string' && Number.isInteger(lunch.minutes) && lunch.minutes >= 0 && lunch.minutes <= 1440) {
    clean.lunch = { id: lunch.id, minutes: lunch.minutes };
  }
  return clean;
}

async function browserData() {
  const saved = await chrome.storage.local.get(['reminders', 'timesheetCodes', 'lunch', 'sheet']);
  return { theme: localStorage.theme, palette: localStorage.palette, panel: localStorage.panel, ...portableSettings(saved) };
}

async function keepBrowserData(data) {
  if (!data) return;
  const keep = (name, valid) => {
    if (valid.includes(data[name])) localStorage[name] = data[name];
    else delete localStorage[name];
  };
  keep('theme', THEMES);
  keep('palette', PALETTES);
  keep('panel', ['light', 'dark']);
  applyTheme();
  const clean = portableSettings(data);
  for (const name of ['reminders', 'timesheetCodes', 'lunch', 'sheet']) {
    if (clean[name]) await chrome.storage.local.set({ [name]: clean[name] });
    else await chrome.storage.local.remove(name);
  }
}

// Export

// A message from Kairos can have 1 MB at most, so the file comes in pieces over
// one connection.
async function readExport() {
  const browser = await browserData();
  const pairing = await nativePairing();
  const port = chrome.runtime.connectNative(HOST);
  try {
    const pieces = [];
    let name;
    for (let part = 0, parts = 1; part < parts; part++) {
      const reply = await new Promise((resolve, reject) => {
        const closed = () => reject(new Error('The connection to Kairos was lost. Try it again.'));
        port.onDisconnect.addListener(closed);
        port.onMessage.addListener(function answer(message) {
          port.onMessage.removeListener(answer);
          port.onDisconnect.removeListener(closed);
          resolve(message);
        });
        port.postMessage({ action: 'exportAll', transfer: { part, browser }, ...pairing });
      });
      ({ name, parts } = checked(reply).exportPart);
      pieces.push(Uint8Array.from(atob(reply.exportPart.data), (letter) => letter.charCodeAt(0)));
    }
    return { name, content: new Blob(pieces, { type: 'application/octet-stream' }) };
  } finally {
    port.disconnect();
  }
}

$('export').addEventListener('click', () => run($('export'), async () => {
  $('exported').hidden = true;
  await showRunning();
  const { name, content } = await readExport();
  const link = element('a');
  link.href = URL.createObjectURL(content);
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 60_000);
  const { data: { hours } } = JSON.parse(await content.text());
  $('exported').textContent = `${name} is in your downloads, with ${entries(hours.sessions.length + hours.leave.length)}. Copy it to the other computer and open this page there.`;
  $('exported').hidden = false;
}));

async function showRunning() {
  const { status } = await ask({ action: 'status' });
  useFormat(status.format);
  $('running').hidden = !status.active;
  if (status.active) $('running').textContent = `You're still working since ${clockOf(status.active.start)}. End work first if you're done for today. Otherwise it goes on running on the other computer.`;
}

// Import

function side(title, totals, className) {
  const list = element('ul', '');
  const line = (text) => list.append(element('li', '', text));
  if (totals.sessions) line(`${plural(totals.sessions, 'work entry', 'work entries')}${totals.projects ? ` in ${plural(totals.projects, 'project')}` : ''}`);
  if (totals.leave) line(`${plural(totals.leave, 'day or part of a day', 'days or parts of days')} of leave`);
  if (totals.holidays) line(plural(totals.holidays, 'holiday of your own or changed', 'holidays of your own or changed'));
  if (totals.from) line(`${formatDate(totals.from)} to ${formatDate(totals.to)}`);
  if (totals.runningSince) line(`Work is running since ${formatDate(totals.runningSince.slice(0, 10))}, ${clockOf(totals.runningSince)}`);
  return element('section', `side ${className}`, element('h2', '', title), element('p', 'figure', formatHours(totals.minutes * 60)), list);
}

async function read(chosen) {
  if ($('file').disabled) return;
  await run($('file'), async () => {
    file = undefined;
    if (chosen.size > 16 * 1024 * 1024) throw new Error('Choose a Kairos transfer file of at most 16 MiB.');
    const text = await chosen.text();
    const { preview } = await ask({ action: 'previewAll', transfer: { file: text } });
    file = text;
    const { created, merge, empty } = preview;
    $('source').textContent = `${chosen.name}, saved on ${formatDate(created.slice(0, 10))} at ${clockOf(created)}`;
    $('sides').replaceChildren(side('Worked, in the file', preview.file, 'on-panel'), ...empty ? [] : [side('Worked, on this computer', preview.here, '')]);
    $('zone').hidden = !preview.otherTimeZone;

    $('modes').hidden = empty;
    $('safe').hidden = empty;
    $('replace-text').textContent = merge.onlyHere
      ? `${entries(merge.onlyHere)} that ${merge.onlyHere === 1 ? 'is' : 'are'} only here will go. Settings and colors come from the file.`
      : 'Nothing here is missing in the file. Settings and colors come from the file.';
    if (merge.newer) $('replace-text').textContent += ` ${entries(merge.newer)} changed here later will go back to how the file has ${merge.newer === 1 ? 'it' : 'them'}.`;
    $('merge-text').textContent = [
      `Adds ${entries(merge.added)}`,
      merge.updated && `updates ${merge.updated}`,
      merge.skipped.length && `leaves out ${merge.skipped.length} that overlap with something here`,
    ].filter(Boolean).join(', ') + '. Nothing is counted twice, and entries you deleted on the other computer stay.';
    document.querySelector(`[name="mode"][value="${preview.recommended}"]`).checked = true;
    $('settings').checked = false;
    showSettingsChoice();
    show('review');
  });
  $('file').value = ''; // so that the same file can be chosen again
}

const mode = () => document.querySelector('[name="mode"]:checked').value;
function showSettingsChoice() {
  $('settings-row').hidden = mode() !== 'merge';
}
$('modes').addEventListener('change', showSettingsChoice);

async function finish(request) {
  const { moved } = await ask(request);
  before = moved.before;
  await keepBrowserData(moved.browser);
  // A new connection reads the new settings, and the toolbar shows them.
  useFormat((await ask({ action: 'status' })).status.format);
  return moved;
}

$('how').addEventListener('submit', async (event) => {
  event.preventDefault();
  if (mode() === 'replace' && !$('modes').hidden
    && !await confirmDelete('Replace everything on this computer?', `${$('replace-text').textContent} What is here now is saved first.`, 'Replace')) return;
  run($('import'), async () => {
    const options = { mode: mode(), settings: $('settings').checked };
    const { now, changes } = await finish({ action: 'importAll', transfer: { file, options, browser: await browserData() } });
    $('done-figure').textContent = formatHours(now.minutes * 60);
    $('done-text').textContent = `worked in all. This computer now has ${plural(now.sessions, 'work entry', 'work entries')}${now.leave ? ` and ${plural(now.leave, 'day or part of a day', 'days or parts of days')} of leave` : ''}.${now.runningSince ? ` Work is running since ${clockOf(now.runningSince)}.` : ''}`;
    $('skipped').hidden = !changes.skipped.length;
    $('skipped').querySelector('summary').textContent = `${entries(changes.skipped.length)} left out, because there is something else here`;
    $('skipped').querySelector('ul').replaceChildren(...changes.skipped.map(({ date, start, end }) =>
      element('li', '', `${formatDate(date)}, ${start ? `${showTime(start)} to ${showTime(end) || 'now'}` : 'leave'}`)));
    show('done');
  });
});
$('undo').addEventListener('click', async () => {
  if (!await confirmDelete('Go back to before this import?', 'What came from the file goes, also what you recorded since then. A copy is saved first.', 'Go back')) return;
  await run($('undo'), async () => {
    await finish({ action: 'undoImportAll', transfer: { before, browser: await browserData() } });
    show('choose');
  });
});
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
    const [dropped] = type === 'drop' ? event.dataTransfer.files : [];
    if (dropped && !$('choose').hidden) read(dropped);
  });
}

showRunning().catch((error) => showError(error.message));
