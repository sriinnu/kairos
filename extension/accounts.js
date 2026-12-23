// Shows what is left in every leave account. Kairos does the counting; this page
// only shows the answer and sends back what is entered.

const $ = (id) => document.getElementById(id);
const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];

let data; // Kairos's last answer
let editing; // the account in the form, or undefined for a new one

const longDate = (date) => new Date(`${date}T00:00Z`).toLocaleDateString('en-GB', { day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' });
const number = (value, least, most) => {
  const text = Math.abs(value).toLocaleString('en-GB', { minimumFractionDigits: least, maximumFractionDigits: most });
  return value < 0 && /[1-9]/.test(text) ? `−${text}` : text;
};
const hours = (seconds) => number(seconds / 3600, 2, 3);
const days = (seconds) => {
  if (!data.daySeconds) return '';
  const text = number(seconds / data.daySeconds, 0, 1);
  return `${text} ${text === '1' ? 'day' : 'days'}`;
};

function element(tag, className, ...children) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  node.append(...children);
  return node;
}

async function ask(request) {
  const reply = await chrome.runtime.sendMessage(request);
  if (reply.notConnected) {
    $('overview').hidden = true;
    $('setup').hidden = false;
    throw new Error('');
  }
  if (reply.error) throw new Error(`${reply.error[0].toUpperCase()}${reply.error.slice(1)}.`);
  $('error').textContent = '';
  if (reply.accounts) {
    data = reply.accounts;
    show();
  }
  return reply;
}

// The list

function show() {
  $('overview').hidden = false;
  const { accounts } = data;
  $('intro').hidden = accounts.length > 0;
  $('accounts-section').querySelector('.key').hidden = !accounts.some((account) => account.known && !account.overtime);
  $('accounts').replaceChildren(...accounts.map(accountRow));
  showPreset();
}

function accountRow(account) {
  const row = element('li', account.type);
  const edit = element('button', 'edit secondary', account.known ? 'Edit' : 'Enter balance');
  edit.type = 'button';
  edit.setAttribute('aria-label', `${edit.textContent}: ${account.name}`);
  edit.addEventListener('click', () => openForm(account));
  row.append(element('h2', '', account.name), edit);

  if (account.known) {
    const figure = element('strong', 'figure', hours(account.leftSeconds), element('small', '', ' h'));
    row.append(element('p', 'amount', figure, element('span', 'days muted', `${days(account.leftSeconds)} left`)));
    if (!account.overtime) row.append(meter(account));
  }

  const list = element('dl');
  const add = (label, seconds, detail = '') => list.append(element('div', '',
    element('dt', '', label), element('dd', '', `${hours(seconds)} h `, element('span', '', detail || days(seconds)))));
  if (account.known && account.overtime) add('Until yesterday', account.balanceSeconds);
  add('Planned', account.plannedSeconds);
  add('Taken', account.takenSeconds);
  if (account.earnedSeconds !== undefined) add('Earned so far', account.earnedSeconds);
  if (account.laterSeconds) add('Planned for the next leave year', account.laterSeconds);
  row.append(list);

  if (account.lapsesSeconds > 0) {
    row.append(element('p', 'rule lapses', `${hours(account.lapsesSeconds)} h can't be carried over. Take them by ${longDate(account.yearEnd)}.`));
  }
  const rule = describeRule(account);
  if (rule) row.append(element('p', 'rule', rule));
  return row;
}

function meter({ takenSeconds, plannedSeconds, leftSeconds }) {
  const bar = element('div', 'meter');
  bar.setAttribute('aria-hidden', 'true'); // the numbers below say the same
  for (const [part, seconds] of [['taken', takenSeconds], ['planned', plannedSeconds], ['left', leftSeconds]]) {
    if (seconds <= 0) continue;
    const piece = element('i', part);
    piece.style.flex = `${seconds} 0 0`;
    bar.append(piece);
  }
  return bar;
}

function describeRule({ overtime, rules, yearEnd }) {
  if (overtime) return 'This is your overtime balance. Work beyond the plan raises it, and time off lowers it.';
  if (!rules.accrual) return '';
  const added = rules.accrual === 'monthly' ? 'added month by month' : 'added when the leave year starts';
  return `${number(Number(rules.yearly), 0, 2)} h a year, ${added}. This leave year ends on ${longDate(yearEnd)}.`;
}

// Countries

function showPreset() {
  const select = $('country');
  if (!select.options.length) {
    select.append(new Option('Choose a country', ''), ...data.presets.map((preset) => new Option(preset.name, preset.country)));
    const own = [localStorage.leaveCountry, data.country, navigator.language.split('-')[1]].find((code) => data.presets.some((preset) => preset.country === code));
    if (own) select.value = own;
  }
  const preset = data.presets.find(({ country }) => country === select.value);
  for (const id of ['preset', 'use-preset', 'preset-advice', 'sources']) $(id).hidden = !preset;
  if (!preset) {
    $('preset-summary').textContent = 'Is your country not in the list? Add an account with the days from your contract.';
    return;
  }
  $('preset-summary').textContent = preset.summary;
  $('preset').replaceChildren(...preset.accounts.map((account) => {
    const amount = account.weeks ? `${number(account.weeks, 0, 1)} weeks a year` : account.days ? `${number(account.days, 0, 1)} days a year` : '';
    return element('li', '', element('span', '', account.name), element('strong', '', amount), element('small', '', account.note));
  }));
  $('use-preset').textContent = `Use these for ${preset.name}`;
  $('use-preset').className = data.accounts.length ? 'secondary' : 'primary';
  $('sources').replaceChildren('Sources: ', ...preset.sources.flatMap(({ title, url }, i) => {
    const link = element('a', '', title);
    link.href = url;
    link.target = '_blank';
    link.rel = 'noreferrer';
    return i ? [', ', link] : [link];
  }));
}

// The form

const accrual = () => document.querySelector('[name="accrual"]:checked').value;

function openForm(account) {
  editing = account;
  const rules = account?.rules ?? { name: '', since: '', left: '', earned: '', yearly: '', accrual: '', yearStart: '', carryMax: '' };
  const overtime = account?.overtime ?? false;
  $('edit-title').textContent = account ? account.name : 'New account';
  $('edit-error').textContent = '';
  $('name').value = rules.name;
  $('balance-legend').textContent = overtime ? 'Overtime balance' : 'Balance';
  $('left').value = rules.left;
  $('since').value = rules.since || data.date;
  $('since').max = data.date;
  delete $('since').dataset.chosen;
  // A saved balance is before what is planned, so it must not be corrected twice.
  $('after-planned').checked = false;
  $('earned').value = rules.earned;
  document.querySelector(`[name="accrual"][value="${rules.accrual}"]`).checked = true;
  $('yearly').value = rules.yearly;
  const [month, day] = (rules.yearStart || '01-01').split('-').map(Number);
  $('start-day').value = day;
  $('start-month').value = month;
  $('carry').value = rules.carryMax;
  $('overtime-hint').hidden = !overtime;
  $('rules').hidden = overtime;
  $('edit-note').textContent = account?.note ?? '';
  $('remove').hidden = !account;
  showFields();
  for (const input of $('form').querySelectorAll('[data-days]')) showDays(input);
  $('edit').showModal();
  if (account) $('left').focus();
}

function showFields() {
  $('rule-fields').hidden = !accrual();
  // With monthly leave the balance itself is what has been earned.
  $('earned-field').hidden = accrual() !== 'yearly' || editing?.overtime;
}

// Says how many days the hours are, as far as they can be read while typing.
function showDays(input) {
  const text = input.value.trim().replace('−', '-').replace(',', '.');
  const clock = /^(-?)(\d+):(\d\d)$/.exec(text);
  const amount = clock ? (clock[1] ? -1 : 1) * (Number(clock[2]) + Number(clock[3]) / 60) : text === '' ? NaN : Number(text.replace(/\s*h$/, ''));
  const inDays = /^(-?[\d.]+)\s*d(ays?)?$/.exec(text);
  $(input.dataset.days).textContent = inDays ? `${hours(Number(inDays[1]) * data.daySeconds)} h`
    : Number.isFinite(amount) ? days(amount * 3600) : '';
}

async function submit(event) {
  event.preventDefault();
  $('save').disabled = true;
  $('edit-error').textContent = '';
  const month = String($('start-month').value).padStart(2, '0');
  const kind = editing?.overtime ? '' : accrual();
  try {
    await ask({
      action: 'saveAccount',
      account: {
        type: editing?.type ?? '',
        name: $('name').value,
        since: $('since').value,
        left: $('left').value,
        afterPlanned: $('after-planned').checked,
        earned: kind === 'yearly' ? $('earned').value : '',
        accrual: kind,
        yearly: kind ? $('yearly').value : '',
        yearStart: kind ? `${month}-${$('start-day').value.trim().padStart(2, '0')}` : '',
        carryMax: kind ? $('carry').value : '',
      },
    });
    $('edit').close();
  } catch (error) {
    $('edit-error').textContent = error.message;
    $('edit').scrollTo(0, 0);
  } finally {
    $('save').disabled = false;
  }
}

async function change(request) {
  try {
    return await ask(request);
  } catch (error) {
    $('error').textContent = error.message;
    return undefined;
  }
}

$('start-month').append(...MONTHS.map((name, i) => new Option(name, i + 1)));
$('add').addEventListener('click', () => openForm());
$('cancel').addEventListener('click', () => $('edit').close());
$('form').addEventListener('submit', submit);
$('form').addEventListener('input', (event) => {
  if (event.target.dataset.days) showDays(event.target);
  if (event.target.name === 'accrual') showFields();
  // A new number is today's, unless a day is chosen for it.
  if (event.target === $('since')) $('since').dataset.chosen = 'yes';
  if (event.target === $('left') && !$('since').dataset.chosen) {
    const { left, since } = editing?.rules ?? {};
    $('since').value = since && $('left').value === left ? since : data.date;
  }
});
$('remove').addEventListener('click', async () => {
  const { name, type } = editing;
  if (!await confirmDelete(`Remove the account ${name}?`, 'Its balance and rules go. Leave that you recorded stays.', 'Remove')) return;
  $('edit').close();
  const reply = await change({ action: 'removeAccount', account: { type } });
  if (reply?.deletion) {
    offerUndo(`Removed the account ${name}`, async () => {
      if (await change({ action: 'undoDelete', deletion: reply.deletion })) await change({ action: 'accounts' });
    });
  }
});
$('country').addEventListener('change', () => {
  localStorage.leaveCountry = $('country').value;
  showPreset();
});
$('use-preset').addEventListener('click', () => change({ action: 'addPreset', preset: $('country').value }));
// Hours may have been recorded meanwhile. An open form must not lose its text.
document.addEventListener('visibilitychange', () => {
  if (!document.hidden && !$('edit').open) change({ action: 'accounts' });
});
change({ action: 'accounts' });
