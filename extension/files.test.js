const test = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const vm = require('node:vm');

function load(name, env = {}) {
  const context = vm.createContext({ setTimeout, clearTimeout, ...env });
  vm.runInContext(readFileSync(__dirname + '/' + name + '.js', 'utf8'), context);
  return context;
}

test('Move data checks file size before reading and lets the user retry', async () => {
  const nodes = new Map();
  const getElementById = id => {
    if (!nodes.has(id)) nodes.set(id, { addEventListener() {}, scrollIntoView() {} });
    return nodes.get(id);
  };
  const previews = [];
  const move = load('move', {
    document: { getElementById, addEventListener() {} },
    useFormat() {},
    chrome: { runtime: { async sendMessage(request) {
      if (request.action === 'status') return { status: {} };
      previews.push(request.transfer.file);
      return { error: 'test preview' };
    } } },
  });
  let reads = 0;
  const limit = 16 * 1024 * 1024;
  const text = async () => { reads++; return 'sample'; };
  await move.read({ size: limit + 1, text });
  assert.equal(reads, 0);
  assert.match(getElementById('error').textContent, /16 MiB/);
  assert.equal(getElementById('file').disabled, false);
  await move.read({ size: limit, text });
  assert.equal(reads, 1);
  assert.deepEqual(previews, ['sample']);
});

test('CSV protects formula prefixes without changing literal quotations and hours', () => {
  const { csvField } = load('csv');
  for (const prefix of ['', ' ', '\u00a0', '\u200b \ufeff', '\x01\n', '\r', '\t']) {
    for (const start of '=+-@＝＋－＠') {
      const field = prefix + start + 'demo';
      assert.equal(csvField(field), '"\'' + field + '"');
    }
  }
  assert.equal(csvField('A "demo", one'), '"A ""demo"", one"');
  assert.equal(csvField(' కష్టం'), '" కష్టం"');
  assert.equal(csvField('8.25'), '"8.25"');
  assert.equal(csvField(null), '""');
});

const file = { size: 12, async arrayBuffer() { return new ArrayBuffer(12); } };

function fixture(numPages, items) {
  const counts = { destroyed: 0, cleaned: 0, cancelled: 0 };
  const page = {
    getViewport: () => ({}),
    streamTextContent() {
      const chunks = [items];
      return { getReader: () => ({
        async read() { return chunks.length ? { value: { items: chunks.pop() } } : { done: true }; },
        async cancel() { counts.cancelled++; },
      }) };
    },
    cleanup() { counts.cleaned++; },
  };
  const task = {
    promise: Promise.resolve({ numPages, getPage: async () => page }),
    async destroy() { counts.destroyed++; },
  };
  return { counts, task, getDocument: () => task, Util: { transform: (_, t) => t } };
}

const item = { str: '09:00', transform: [1, 0, 3, 4, 10, 15], width: 20 };

test('PDF text retains geometry and releases each page', async () => {
  const pdf = fixture(2, [item, {}]);
  const pages = await load('pdf-reader').wordsOf(file, pdf);
  assert.equal(pages.length, 2);
  assert.deepEqual({ ...pages[1][0] }, { text: '09:00', x: 10, y: 15, width: 20, height: 5 });
  assert.deepEqual(pdf.counts, { destroyed: 1, cleaned: 2, cancelled: 2 });
});

test('PDF byte and page limits apply before the next read', async () => {
  const { wordsOf } = load('pdf-reader');
  await assert.rejects(wordsOf({ size: 10 * 1024 * 1024 + 1 }), /10 MiB/);
  const pdf = fixture(63, []);
  await assert.rejects(wordsOf(file, pdf), /62 pages/);
  assert.deepEqual(pdf.counts, { destroyed: 1, cleaned: 0, cancelled: 0 });
});

test('PDF counts entries and characters across pages and limits individual fields', async () => {
  const { wordsOf } = load('pdf-reader');
  for (const [items, reason] of [
    [Array(12501).fill({}), /entries/],
    [Array(126).fill({ ...item, str: 'a'.repeat(1000) }), /text/],
    [[{ ...item, str: 'a'.repeat(2001) }], /text/],
  ]) {
    const pdf = fixture(2, items);
    await assert.rejects(wordsOf(file, pdf), reason);
    assert.equal(pdf.counts.destroyed, 1);
    assert.equal(pdf.counts.cancelled, pdf.counts.cleaned);
  }
});

test('PDF deadline shuts down a stalled worker', async () => {
  const pdf = fixture(1, []);
  pdf.task.promise = new Promise(() => {});
  const { wordsOf } = load('pdf-reader', { setTimeout: (callback) => setTimeout(callback, 1) });
  await assert.rejects(wordsOf(file, pdf), /20 seconds/);
  assert.equal(pdf.counts.destroyed, 1);
});
