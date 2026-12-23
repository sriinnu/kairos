// Run with: node --test extension/timesheet.test.js
// All sheets here are made up.
const test = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const vm = require('node:vm');

const context = vm.createContext({});
vm.runInContext(`${readFileSync(`${__dirname}/timesheet.js`, 'utf8')}; this.readTimesheet = readTimesheet;`, context);

// A page from rows of [x, text], ten points apart. Letters are four points wide.
const page = (...rows) => rows.flatMap((cells, row) =>
  cells.map(([x, text]) => ({ text, x, y: 20 + row * 10, width: text.length * 4, height: 8 })));
const read = (...pages) => JSON.parse(JSON.stringify(context.readTimesheet(pages)));
const brief = ({ days }) => days.map(({ date, entries, problems }) => [date,
  ...entries.map(({ start, end, lunch, code, minutes }) => [start, end, lunch, code, minutes && Math.round(minutes)].map((value) => value ?? '').join(' ')),
  ...problems]);

const GERMAN = [[0, 'Datum'], [60, 'Kommt Geht'], [160, 'ABW'], [200, 'S-Ist'], [240, 'S-Soll']];

test('a German export with a year only in its period', () => {
  const result = read(
    page([[0, 'Zeitraum 31.12.2024 - 31.12.2025']], GERMAN,
      [[0, 'Di'], [12, '31.12'], [60, '07:00'], [84, '15:45'], [160, 'UR'], [200, '8,25']],
      [[0, 'Do'], [12, '02.01'], [60, '09:00'], [84, '17:45'], [200, '8,25']],
      [[0, 'Fr'], [12, '03.01'], [200, '6,00'], [240, '5,50']],
      [[60, '09:00'], [84, '12:00'], [200, '3,00']]),
    // The day goes on after the page break.
    page([[0, 'Zeitraum 31.12.2024 - 31.12.2025']], GERMAN,
      [[60, '12:30'], [84, '15:30'], [200, '3,00']],
      [[0, 'Summe KW 1'], [200, '22,50']],
      [[0, 'Mi'], [12, '31.12'], [60, '08:00']]),
  );
  assert.deepEqual(brief(result), [
    ['2024-12-31', '420 945 30 UR 495'],
    ['2025-01-02', '540 1065 30  495'],
    ['2025-01-03', '540 720 0  180', '750 930 0  180'],
    ['2025-12-31', '480    ', 'No end time'],
  ]);
});

test('an American week with AM and PM and two pairs of times', () => {
  const heading = [[0, 'Date'], [60, 'Time In'], [110, 'Lunch Out'], [160, 'Lunch In'], [210, 'Time Out'], [260, 'Total'], [300, 'Code']];
  assert.deepEqual(brief(read(page(heading,
    [[0, '03/04/2025'], [60, '8:30 AM'], [110, '12:00 PM'], [160, '12:45 PM'], [210, '5:15 PM'], [260, '8.00']],
    [[0, '03/05/2025'], [260, '8.00'], [300, 'PTO']],
  ))), [
    ['2025-03-04', '510 720 0  ', '765 1035 0  '],
    ['2025-03-05', '   PTO 480'],
  ]);
});

test('breaks in minutes, hours or as a time, and a night shift', () => {
  const heading = [[0, 'Datum'], [60, 'Beginn'], [100, 'Ende'], [140, 'Pause'], [180, 'Bemerkung']];
  assert.deepEqual(brief(read(page(heading,
    [[0, '13.01.2025'], [60, '08:00'], [100, '16:30'], [140, '30']],
    [[0, '14.01.2025'], [60, '08:00'], [100, '16:30'], [140, '0:30']],
    [[0, '15.01.2025'], [60, '22:00'], [100, '06:00'], [140, '0,5']],
    [[0, '16.01.2025'], [180, 'Krank']],
  ))), [
    ['2025-01-13', '480 990 30  '],
    ['2025-01-14', '480 990 30  '],
    ['2025-01-15', '1320 360 30  '],
    ['2025-01-16', '   Krank '],
  ]);
});

test('hours that don\'t fit the times are pointed out', () => {
  const heading = [[0, 'Datum'], [60, 'Von'], [100, 'Bis'], [140, 'Pause'], [180, 'Stunden']];
  const { days } = read(page(heading,
    [[0, '13.01.2025'], [60, '08:00'], [100, '16:30'], [140, '30'], [180, '7,00']],
    [[0, 'Mo 14.01.2025'], [60, '08:00'], [100, '16:30'], [140, '30'], [180, '8,00']]));
  assert.deepEqual(days.map((day) => day.problems.length), [1, 1]);
});

test('sheets that can\'t be read say why', () => {
  assert.equal(read([]).reason, 'scan');
  assert.equal(read(page([[0, '1'], [20, '2'], [40, '3']], [[0, 'P'], [20, 'P'], [40, 'WO']])).reason, 'headings');
  assert.equal(read(page(GERMAN, [[0, '13.01'], [60, '08:00'], [84, '16:30']])).reason, 'year');
  assert.equal(read(page(GERMAN, [[0, '13.01.2025']])).reason, 'empty');
});
