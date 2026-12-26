class TimesheetLimit extends Error {}

async function wordsOf(file, pdf) {
  if (file.size > 10 * 1024 * 1024) throw new TimesheetLimit('Choose a PDF of 10 MiB or less.');
  let task;
  let timer;
  const deadline = new Promise((_, reject) => {
    timer = setTimeout(() => reject(new TimesheetLimit('Reading took over 20 seconds. Try fewer pages.')), 20000);
  });
  const wait = (operation) => Promise.race([operation, deadline]);
  try {
    const data = new Uint8Array(await wait(file.arrayBuffer()));
    task = pdf.getDocument({ data, verbosity: 0 });
    const sheet = await wait(task.promise);
    if (sheet.numPages > 62) throw new TimesheetLimit('Choose at most 62 pages at a time.');
    const pages = [];
    let items = 0;
    let characters = 0;
    for (let number = 1; number <= sheet.numPages; number++) {
      const page = await wait(sheet.getPage(number));
      const { transform } = page.getViewport({ scale: 1 });
      const words = [];
      const reader = page.streamTextContent().getReader();
      try {
        for (;;) {
          const { done, value } = await wait(reader.read());
          if (done) break;
          items += value.items.length;
          if (items > 25000) throw new TimesheetLimit('Too many PDF entries. Try fewer pages.');
          for (const item of value.items) {
            if (!item.str) continue;
            characters += item.str.length;
            if (characters > 250000 || item.str.length > 2000) {
              throw new TimesheetLimit('Too much text in this PDF. Export a shorter timesheet.');
            }
            const [, , c, d, x, y] = pdf.Util.transform(transform, item.transform);
            words.push({ text: item.str, x, y, width: item.width, height: item.height || Math.hypot(c, d) });
          }
        }
      } finally {
        reader.cancel().catch(() => {});
        page.cleanup();
      }
      pages.push(words);
    }
    return pages;
  } finally {
    clearTimeout(timer);
    // A stalled worker must not block the error message or the next import.
    if (task) task.destroy().catch(() => {});
  }
}
