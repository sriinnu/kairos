const test = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const vm = require('node:vm');

function movePage() {
  const values = {};
  const document = { addEventListener() {}, getElementById: () => ({ addEventListener() {} }) };
  const ctx = vm.createContext({
    document, localStorage: {}, PALETTES: [], applyTheme() {}, useFormat() {}, Blob, atob,
    chrome: {
      runtime: { sendMessage: async () => ({ status: {} }) },
      storage: { local: {
        set: async (data) => Object.assign(values, data),
        remove: async (key) => delete values[key],
        get: async () => values,
      } },
    },
  });
  const html = readFileSync(__dirname + '/move.html', 'utf8');
  for (const [, file] of html.matchAll(/<script src="(sheet-rows|connection|move)\.js"><\/script>/g)) {
    vm.runInContext(readFileSync(__dirname + '/' + file + '.js', 'utf8'), ctx);
  }
  return { ctx, values };
}

test('every export frame uses the pairing, which stays out of portable data', async () => {
  const { ctx } = movePage();
  const token = '1'.repeat(64);
  const manifest = require('./manifest.json');
  let answer;
  const frames = [];
  Object.assign(ctx.chrome.runtime, {
    getURL: name => name, getManifest: () => manifest,
    connectNative: () => ({
      onDisconnect: { addListener() {}, removeListener() {} },
      onMessage: { addListener(fn) { answer = fn; }, removeListener() {} },
      disconnect() {},
      postMessage(message) {
        frames.push(message);
        answer({ exportPart: { parts: 2, data: 'YQ==' } });
      },
    }),
  });
  ctx.fetch = async () => ({ ok: false });
  await assert.rejects(ctx.readExport(), /browser install/);
  assert.equal(frames.length, 0);
  ctx.fetch = async () => ({ ok: true, text: async () => token });
  assert.equal(await (await ctx.readExport()).content.text(), 'aa');
  assert.deepEqual(frames.map(f => f.transfer.part), [0, 1]);
  for (const frame of frames) {
    assert.equal(frame.pairToken, token);
    assert.equal(frame.clientVersion, manifest.version);
    assert.equal(JSON.stringify(frame.transfer).includes(token), false);
  }
});

test('moving settings drops invalid choices and preserves compatible values', async () => {
  const { ctx, values } = movePage();
  await ctx.keepBrowserData({
    sheet: { paper: 'other', look: 'unknown', date: {}, employers: null, commitments: [], signatures: true, name: 'Team' },
    reminders: { end: false, start: 5, extra: true }, lunch: { id: 'a', minutes: -1 },
    timesheetCodes: { A: 'work', B: [] },
  });
  assert.deepEqual(JSON.parse(JSON.stringify(values)), {
    sheet: { signatures: true, name: 'Team' }, reminders: { end: false }, timesheetCodes: { A: 'work' },
  });
  const valid = { sheet: { date: 'day', look: 'color', paper: 'letter', employers: { '': 'Team' } }, lunch: { id: 'a', minutes: 45 } };
  await ctx.keepBrowserData(valid);
  assert.deepEqual(JSON.parse(JSON.stringify(await ctx.browserData())), valid);
});
