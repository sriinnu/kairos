const test = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const vm = require('node:vm');

test('moving settings drops invalid choices and preserves compatible values', async () => {
  const values = {};
  const document = { addEventListener() {}, getElementById: () => ({ addEventListener() {} }) };
  const ctx = vm.createContext({
    document, localStorage: {}, PALETTES: [], applyTheme() {}, useFormat() {},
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
  for (const [, file] of html.matchAll(/<script src="(sheet-rows|move)\.js"><\/script>/g)) {
    vm.runInContext(readFileSync(__dirname + '/' + file + '.js', 'utf8'), ctx);
  }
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
