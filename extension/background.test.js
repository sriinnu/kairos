const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const test = require('node:test');
const vm = require('node:vm');

// The worker with a reminder that is due. The first notifications fail with the
// given errors, one after the other.
function worker(...errors) {
  const saved = {}, shown = [], waits = [], heard = {};
  const event = { addListener() {} };
  const load = (name) => vm.runInContext(readFileSync(`${__dirname}/${name}`, 'utf8'), ctx);
  const ctx = vm.createContext({
    self: { addEventListener: (name, listener) => { heard[name] = listener; } },
    importScripts: (...names) => names.forEach(load),
    setTimeout: (go, delay) => { waits.push(delay); go(); },
    chrome: {
      runtime: { onMessage: event, onInstalled: event, onStartup: event },
      storage: { onChanged: event, local: { get: async () => saved, set: async (value) => Object.assign(saved, value) } },
      alarms: { onAlarm: event, get: async () => true, clear: async () => true },
      idle: { onStateChanged: event, setDetectionInterval() {} },
      notifications: {
        onClicked: event, onButtonClicked: event, clear: async () => true, getAll: async () => ({}),
        create: async (id) => {
          if (errors.length) throw new Error(errors.shift());
          shown.push(id);
        },
      },
    },
  });
  load('background.js');
  ctx.checkReminders = () => ({ due: { kind: 'leave', title: 'You can leave now', message: '' } });
  ctx.askKairos = async () => {
    await ctx.remind({ date: '2026-12-28' }, true, []);
    return {};
  };
  return { refresh: () => vm.runInContext('refresh()', ctx), saved, shown, waits, heard };
}

test('a reminder comes a moment later when Chrome is replacing the worker', async () => {
  const { refresh, saved, shown, waits } = worker('No SW');
  await refresh();
  assert.deepEqual(shown, ['leave']);
  assert.deepEqual(waits, [1000]);
  assert.equal(saved.reminded.kinds.join(), 'leave');
});

test('a reminder that could not be shown is not taken as seen', async () => {
  for (const errors of [['No SW', 'No SW'], ['Something else']]) {
    const { refresh, saved, shown } = worker(...errors);
    await assert.rejects(refresh());
    assert.deepEqual(shown, []);
    assert.equal(saved.reminded, undefined);
    await refresh();
    assert.deepEqual(shown, ['leave']);
  }
});

test('only the error of a stopped worker stays off the error page', () => {
  const { heard } = worker();
  const hidden = (reason) => {
    let prevented = false;
    heard.unhandledrejection({ reason, preventDefault: () => { prevented = true; } });
    return prevented;
  };
  assert.equal(hidden(new Error('No SW')), true);
  assert.equal(hidden(new Error('Something else')), false);
  assert.equal(hidden(undefined), false);
});
