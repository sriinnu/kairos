const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const test = require('node:test');
const vm = require('node:vm');
const manifest = require('./manifest.json');

function worker() {
  const sent = [], saved = {};
  const event = { addListener() {} };
  const ctx = vm.createContext({
    self: { addEventListener() {} },
    importScripts: (...names) => names.forEach(load),
    fetch: async (url, options) => {
      assert.equal(url, 'kairos-pairing.txt');
      assert.equal(options.cache, 'no-store');
      return { ok: true, text: async () => ctx.token };
    },
    chrome: {
      runtime: {
        getManifest: () => manifest, getURL: name => name,
        onMessage: event, onInstalled: event, onStartup: event,
        sendNativeMessage: async (_, request) => {
          sent.push(request);
          return { version: manifest.version };
        },
      },
      storage: { onChanged: event, local: { get: async () => saved, set: async value => Object.assign(saved, value) } },
      alarms: { onAlarm: event, get: async () => true },
      idle: { onStateChanged: event, setDetectionInterval() {} },
      notifications: { onClicked: event, onButtonClicked: event },
    },
  });
  function load(name) {
    vm.runInContext(readFileSync(__dirname + '/' + name, 'utf8'), ctx);
  }
  load('background.js');
  return { ctx, sent, saved };
}

test('the installed folder supplies the pairing, never the caller or browser storage', async () => {
  const { ctx, sent, saved } = worker();
  const request = { action: 'status', clientVersion: 'old', pairToken: 'c'.repeat(64) };
  assert.match((await ctx.askKairos(request)).error, /browser install/);
  assert.equal(sent.length, 0);
  for (const token of ['a'.repeat(64), 'b'.repeat(64)]) {
    ctx.token = token;
    const reply = await ctx.askKairos(request);
    assert.equal(sent.at(-1).clientVersion, manifest.version);
    assert.equal(sent.at(-1).pairToken, token);
    assert.equal(JSON.stringify({ reply, saved, request }).includes(token), false);
  }
  ctx.token = '';
  assert.match((await ctx.askKairos(request)).error, /browser install/);
  assert.equal(sent.length, 2);
  assert.equal(manifest.web_accessible_resources, undefined);
});

test('the update notice detects patch releases in either direction', async () => {
  const { ctx } = worker();
  assert.equal((await ctx.compareVersions('0.12.2')).behind, 'program');
  assert.equal((await ctx.compareVersions(manifest.version)).behind, '');
  assert.equal((await ctx.compareVersions('0.12.10')).behind, 'extension');
});
