// Turns a week or month from Kairos into the lines and totals of a timesheet.
// Hours come from Kairos in seconds. Here they only become whole minutes, in such
// a way that the lines add up to the total that Kairos shows everywhere else.

const DAY = 24 * 60;

// options: kinds, notes, entries, projects and overtime are true or false.
// project is the name of one project, or undefined for everything.
function sheetRows(dashboard, options, project) {
  const lines = [];
  const running = [];
  const totals = { planned: 0, holidays: 0, leave: new Map() };
  let timeOff = 0;

  // The part of a minute that is left over goes to the next line.
  const wholeMinutes = () => {
    let seconds = 0;
    let given = 0;
    return (more) => {
      seconds += more;
      const minutes = Math.floor(seconds / 60) - given;
      given += minutes;
      return minutes;
    };
  };
  const workMinutes = wholeMinutes();
  const leaveMinutes = wholeMinutes();

  for (const day of dashboard.days) {
    const sessions = day.sessions
      .filter((session) => project === undefined || session.project === project)
      .filter((session) => session.end || !running.push(day.date))
      .map((session) => {
        const start = toMinutes(session.start);
        return {
          start,
          end: toMinutes(session.end) + (session.nextDay ? DAY : 0),
          pause: session.lunchMinutes + session.breakMinutes,
          seconds: session.workedSeconds,
          project: session.project,
          note: session.note,
        };
      })
      .sort((a, b) => a.start - b.start);
    if (project !== undefined && !sessions.length) continue;

    // One project's day can have other work in between, so it keeps its entries apart.
    const groups = options.entries || project !== undefined ? sessions.map((session) => [session]) : [sessions];
    const own = groups.filter((group) => group.length).map((group) => {
      const [{ start }] = group;
      const { end } = group.at(-1);
      const present = group.reduce((sum, session) => sum + session.end - session.start, 0);
      // Time between two entries was not worked, so it is a break here.
      const pause = group.reduce((sum, session) => sum + session.pause, 0) + (end - start - present);
      const unique = (key) => [...new Set(group.map((session) => session[key]).filter(Boolean))].join(', ');
      return {
        start, end, pause,
        worked: workMinutes(group.reduce((sum, session) => sum + session.seconds, 0)),
        project: unique('project'),
        note: options.notes ? unique('note') : '',
      };
    });
    if (!own.length) own.push({ project: '', note: '' });

    const remarks = [];
    let leave = 0;
    if (project === undefined) {
      const { holiday } = day;
      if (holiday?.off) {
        // The name of an own festival can say something private.
        const name = holiday.kind === 'own' && !options.kinds ? 'Day off' : holiday.name;
        remarks.push({ text: holiday.off < 1 ? `${name}, half day` : name, kind: holiday.kind === 'own' ? 'own' : 'holiday' });
        if (holiday.kind !== 'own') totals.holidays += holiday.off;
      }
      for (const entry of day.leave) {
        const minutes = leaveMinutes(entry.seconds);
        if (!minutes) continue;
        leave += minutes;
        if (entry.kind === 'time_off') timeOff += minutes;
        const name = options.kinds ? entry.label : 'Leave';
        totals.leave.set(name, (totals.leave.get(name) ?? 0) + minutes);
        const known = remarks.find((remark) => remark.kind === 'leave' && remark.text === name && !remark.start && !entry.start);
        if (!known) {
          remarks.push({
            text: name, kind: 'leave', start: entry.start, end: entry.end,
            note: options.notes ? entry.note : '',
          });
        } else if (options.notes) known.note = [known.note, entry.note].filter(Boolean).join(', ');
      }
      totals.planned += day.targetSeconds / 60;
    }
    const weekday = new Date(`${day.date}T00:00Z`).getUTCDay();
    own.forEach((line, i) => lines.push({
      date: day.date, weekday, first: i === 0, free: weekday === 0 || weekday === 6,
      ...line, leave: i ? 0 : leave, remarks: i ? [] : remarks,
    }));
  }

  totals.worked = lines.reduce((sum, line) => sum + (line.worked ?? 0), 0);
  totals.allLeave = lines.reduce((sum, line) => sum + line.leave, 0);
  totals.days = new Set(lines.filter((line) => line.start !== undefined).map((line) => line.date)).size;
  const { overtime } = dashboard.report;
  if (project === undefined && options.overtime && overtime) {
    totals.change = Math.floor(overtime.changeSeconds / 60);
    totals.balance = Math.trunc(overtime.balanceSeconds / 60);
    totals.until = overtime.until;
    totals.timeOff = timeOff;
  }
  return {
    lines, totals, running,
    // Kairos counts seconds, so the times of a line can be a minute off its hours.
    inexact: lines.some((line) => line.start !== undefined && line.end - line.start - line.pause !== line.worked),
  };
}

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
const WEEKDAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];

// How dates can be written: here, and as an Excel format.
const DATES = {
  day: { write: (y, m, d) => `${Number(d)} ${MONTHS[m - 1]} ${y}`, excel: '[$-409]d mmm yyyy' },
  month: { write: (y, m, d) => `${MONTHS[m - 1]} ${Number(d)}, ${y}`, excel: '[$-409]mmm d, yyyy' },
  dots: { write: (y, m, d) => `${d}.${m}.${y}`, excel: 'dd\\.mm\\.yyyy' },
  slashes: { write: (y, m, d) => `${d}/${m}/${y}`, excel: 'dd\\/mm\\/yyyy' },
  american: { write: (y, m, d) => `${m}/${d}/${y}`, excel: 'mm\\/dd\\/yyyy' },
  iso: { write: (y, m, d) => `${y}-${m}-${d}`, excel: 'yyyy\\-mm\\-dd' },
};
const writeDate = (date, style) => DATES[style].write(...date.split('-'));

// The date style and paper of a country, until the person picks others.
function usualIn(country) {
  const date = country === 'US' ? 'month' : ['CN', 'HU', 'JP', 'KR', 'LT', 'SE', 'TW'].includes(country) ? 'iso' : 'day';
  const letter = ['US', 'CA', 'MX', 'PH', 'CL', 'CO', 'VE', 'PR', 'CR', 'GT', 'PA', 'DO', 'SV', 'NI'].includes(country);
  return { date, paper: letter ? 'letter' : 'a4' };
}

const PAPERS = { a4: ['210mm', '297mm'], letter: ['8.5in', '11in'] };
const TICKS = ['signatures', 'overtime', 'kinds', 'notes', 'entries', 'projects'];

// A transfer and an older local profile can both predate the current options.
function sheetOptions(saved) {
  const clean = {};
  if (!saved || typeof saved !== 'object' || Array.isArray(saved)) return clean;
  for (const key of TICKS) if (typeof saved[key] === 'boolean') clean[key] = saved[key];
  if (typeof saved.name === 'string') clean.name = saved.name;
  if (['plain', 'color'].includes(saved.look)) clean.look = saved.look;
  if (typeof saved.paper === 'string' && Object.hasOwn(PAPERS, saved.paper)) clean.paper = saved.paper;
  if (typeof saved.date === 'string' && Object.hasOwn(DATES, saved.date)) clean.date = saved.date;
  const employers = saved.employers;
  if (employers && typeof employers === 'object' && !Array.isArray(employers)) {
    clean.employers = Object.fromEntries(Object.entries(employers).filter(([key, value]) =>
      (key === '' || key.startsWith('project ')) && typeof value === 'string'));
  }
  return clean;
}
