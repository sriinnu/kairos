importScripts('connection.js', 'clock.js', 'limits.js', 'reminders.js', 'away.js');

const HOST = 'com.kairos.host';
// Kairos is asked this often, because work can also be started from the command
// line or another browser.
const CHECK_EVERY = 15;

async function askKairos(request, mayRemind = false) {
  let reply;
  try {
    reply = await chrome.runtime.sendNativeMessage(HOST, { ...request, ...await nativePairing() });
  } catch (error) {
    // The browser gives no error codes, only these two messages, when Kairos
    // has not been registered or was registered for another extension.
    const notConnected = /not found|forbidden/i.test(error.message);
    return { error: error.message, notConnected };
  }
  await compareVersions(reply.version);
  if (reply.status) {
    useFormat(reply.status.format);
    await showBadge(reply.status.active);
    reply.suggestions = await suggest(reply.status);
    await remind(reply.status, mayRemind, reply.suggestions);
  }
  return reply;
}

// A browser can keep running the previous worker after an in-place update.
async function compareVersions(program = '0.0.0') {
  const { version } = chrome.runtime.getManifest();
  const difference = program.localeCompare(version, 'en', { numeric: true });
  const behind = difference < 0 ? 'program' : difference > 0 ? 'extension' : '';
  const saved = await chrome.storage.local.get(['behind', 'reloadedFor']);
  if (saved.behind !== behind) await chrome.storage.local.set({ behind });
  return { behind, mayReload: saved.reloadedFor !== program };
}

// After an installer has replaced the files of the extension, loading it again is
// all that is left. Tried once for each version, and never while a page is open.
async function catchUp(program) {
  const { behind, mayReload } = await compareVersions(program);
  if (behind !== 'extension' || !mayReload) return;
  const pages = await chrome.runtime.getContexts({ contextTypes: ['POPUP', 'TAB'] });
  if (pages.length) return;
  await chrome.storage.local.set({ reloadedFor: program });
  chrome.runtime.reload();
}

async function showBadge(active) {
  const forgotten = active && !active.today;
  await chrome.action.setBadgeBackgroundColor({ color: forgotten ? '#b21f1f' : '#1a2a6c' });
  await chrome.action.setBadgeTextColor({ color: '#ffffff' });
  await chrome.action.setTitle({ title: active ? `Kairos: working since ${showTime(active.start.slice(11, 16))}` : 'Kairos: not working' });
  await chrome.action.setBadgeText({ text: forgotten ? '!' : active ? 'ON' : '' });
}

// Shows the reminder that is due, each kind once a day, and comes back when the
// next one may be. While the person is using Kairos nothing pops up.
async function remind(status, mayShow, suggestions) {
  const { lunch, reminders, reminded } = await chrome.storage.local.get(['lunch', 'reminders', 'reminded']);
  const chosenLunch = lunchFor(status, lunch);
  const seen = reminded?.date === status.date ? reminded.kinds : [];
  // The answer to a question about time away may be the missing break.
  const settled = suggestions.length ? [...seen, 'limit-break'] : seen;
  const { due, next, applies = [] } = checkReminders(status, chosenLunch, reminders, settled);
  if (next) await chrome.alarms.create('next', { delayInMinutes: Math.max(0.5, next) });
  else await chrome.alarms.clear('next');

  // A reminder that no longer applies shouldn't stay on the screen.
  for (const kind of [...Object.keys(REMINDERS), ...LIMIT_KINDS]) {
    if (kind !== due?.kind && !applies.includes(kind)) await chrome.notifications.clear(kind);
  }
  // A question about time away comes first, and the others wait for the next check.
  if (await askAway(suggestions, due, mayShow)) return;
  // The reminder would ask the same thing again.
  if (suggestions.some(({ kind }) => kind === due?.kind)) return;
  if (!due || !mayShow || seen.includes(due.kind)) return;
  await chrome.notifications.create(due.kind, {
    type: 'basic',
    iconUrl: 'icons/icon-128.png',
    title: due.title,
    message: due.message,
    requireInteraction: due.kind === 'leave',
  });
  // Afterwards, so that a reminder that couldn't be shown is tried again.
  await chrome.storage.local.set({ reminded: { date: status.date, kinds: [...seen, due.kind] } });
}

// Time away. away.js decides what it means.

const AWAY = 'away '; // begins the id of its notifications

const lunchFor = (status, lunch) => (status.active && lunch?.id === status.active.id ? lunch.minutes : undefined);

// Changes "away" one after the other, because events can come together. Without
// the switch on the Settings tab nothing is recorded.
let changes = Promise.resolve();
function changeAway(change) {
  const next = changes.then(async () => {
    const { away = {}, reminders } = await chrome.storage.local.get(['away', 'reminders']);
    if (!{ ...REMINDERS, ...reminders }.away) {
      await chrome.storage.local.remove('away');
      return undefined;
    }
    const changed = change(away);
    await chrome.storage.local.set({ away: changed });
    return changed;
  });
  changes = next.catch(() => {});
  return next;
}

// Returns whether a time away has just ended.
async function noteUse(state, started = false) {
  const { opened } = await chrome.storage.session.get('opened');
  await chrome.storage.session.set({ opened: true });
  let ended = false;
  await changeAway((away) => {
    const next = recordUse(away, state, Date.now(), { started, reopened: !opened });
    ended = state === 'active' && (next.past.at(-1)?.to !== away.past?.at(-1)?.to || next.firstUse !== away.firstUse);
    return next;
  });
  return ended;
}

const currentUse = () => chrome.idle.queryState(IDLE_AFTER / 1000);

// Follows the session of this status and returns the open questions.
async function suggest(status) {
  const away = await changeAway((before) => followSession(before, status.active, Date.now()));
  const watching = await chrome.alarms.get('use');
  if (away && status.active && !watching) await chrome.alarms.create('use', { periodInMinutes: 1 });
  if (watching && !(away && status.active)) await chrome.alarms.clear('use');
  const { lunch } = await chrome.storage.local.get('lunch');
  return awaySuggestions(status, away, lunchFor(status, lunch));
}

// Asks the newest question that hasn't popped up yet. A forgotten start waits
// until the usual reminder is due. Returns whether it asked.
async function askAway(suggestions, due, mayShow) {
  const shown = Object.keys(await chrome.notifications.getAll()).filter((id) => id.startsWith(AWAY));
  for (const id of shown) {
    if (!suggestions.some(({ key }) => AWAY + key === id)) await chrome.notifications.clear(id);
  }
  const { away } = await chrome.storage.local.get('away');
  const question = suggestions.findLast(({ kind, key }) => !away.asked?.includes(key) && (kind !== 'start' || due?.kind === 'start'));
  if (!question || !mayShow) return false;
  // One at a time. The Today tab has the others.
  for (const id of shown) await chrome.notifications.clear(id);
  await chrome.notifications.create(AWAY + question.key, {
    type: 'basic',
    iconUrl: 'icons/icon-128.png',
    title: question.title,
    message: question.message,
    buttons: [{ title: question.yes }, { title: question.no }],
    requireInteraction: true,
  });
  await markAsked(question.key);
  return true;
}

const markAsked = (key) => changeAway((away) => ({ ...away, asked: [...new Set([...(away.asked ?? []), key])] }));

async function answerAway(key, answer) {
  const now = await askKairos({ action: 'status' });
  const question = now.suggestions?.find((entry) => entry.key === key);
  // It was settled in another way meanwhile.
  if (!question) return now;
  const { lunch } = await chrome.storage.local.get('lunch');
  const request = awayRequest(question, answer, now.status, lunchFor(now.status, lunch));
  if (request) {
    const reply = await askKairos(request);
    if (reply.error) return reply;
  }
  await changeAway((away) => ({ ...away, answered: [...(away.answered ?? []), { from: question.from, to: question.to }] }));
  return askKairos({ action: 'status' });
}

chrome.notifications.onButtonClicked.addListener(async (id, button) => {
  if (!id.startsWith(AWAY)) return;
  await chrome.notifications.clear(id);
  const { error } = await answerAway(id.slice(AWAY.length), button ? 'no' : 'yes');
  // The question is still open on the Today tab, which can say what is wrong.
  if (error) await chrome.tabs.create({ url: 'popup.html' });
});

chrome.idle.setDetectionInterval(IDLE_AFTER / 1000);
chrome.idle.onStateChanged.addListener(async (state) => {
  if (await noteUse(state)) await refresh();
});
chrome.storage.onChanged.addListener(async ({ reminders }) => {
  if (reminders) await refresh();
});

chrome.notifications.onClicked.addListener(async (kind) => {
  await chrome.notifications.clear(kind);
  await chrome.tabs.create({ url: 'popup.html' });
});

// Requests go through here, not the popup, so that closing the popup right
// after a click can't cut one off.
chrome.runtime.onMessage.addListener((request, sender, sendResponse) => {
  (async () => {
    try {
      if (request.action === 'answerAway') sendResponse(await answerAway(request.key, request.answer));
      // Whoever sees a question on the Today tab needs no notification for it.
      else if (request.action === 'sawQuestion') {
        await markAsked(request.key);
        await chrome.notifications.clear(AWAY + request.key);
        sendResponse({});
      } else sendResponse(await askKairos(request));
    } catch (error) {
      sendResponse({ error: error.message });
    }
  })();
  return true;
});

// A worker that Chrome has just stopped, such as at a reload, can still run for a
// moment, and all its calls end with this error. The next worker takes over.
const stopped = (error) => error?.message === 'No SW';
self.addEventListener('unhandledrejection', (event) => {
  if (stopped(event.reason)) event.preventDefault();
});

// Tries once more, in case Chrome didn't know the worker yet.
async function retried(step) {
  try {
    return await step();
  } catch (error) {
    if (!stopped(error)) throw error;
    await new Promise((resolve) => setTimeout(resolve, 1000));
    return step();
  }
}

const refresh = () => retried(async () => {
  const reply = await askKairos({ action: 'status' }, true);
  if (reply.version) await catchUp(reply.version);
});
chrome.alarms.onAlarm.addListener(async ({ name }) => {
  if (name !== 'use' || await noteUse(await currentUse())) await refresh();
});
// An alarm may be lost when the browser restarts.
retried(async () => {
  if (!await chrome.alarms.get('check')) await chrome.alarms.create('check', { periodInMinutes: CHECK_EVERY });
});
chrome.runtime.onStartup.addListener(async () => {
  await noteUse(await currentUse(), true);
  await refresh();
});
chrome.runtime.onInstalled.addListener(refresh);
