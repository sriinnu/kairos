// Writes a small Excel file: one sheet, with numbers, dates and times as real
// values. Nothing is loaded for it and nothing leaves the computer.
//
// A cell is undefined or { value, style, formula }. value is a number or text, and
// style is a key of styles: { format, bold, size, color, fill, align, wrap, indent, top }.
// Text never becomes a formula.

function xlsx({ name, rows, widths, heights = {}, merges = [], styles, paper, repeat }) {
  // Control characters aren't allowed in XML at all.
  const escape = (text) => String(text).replace(/[\0-\x08\x0b\x0c\x0e-\x1f\ufffe\uffff]/g, '')
    .replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;');
  const keys = Object.keys(styles);
  const list = (tag, items) => `<${tag} count="${items.length}">${items.join('')}</${tag}>`;
  const place = (row, column) => `${xlsxColumn(column)}${row + 1}`;

  const looks = Object.values(styles);
  const formats = [...new Set(looks.map((look) => look.format).filter(Boolean))];
  const styleSheet = [
    list('numFmts', formats.map((format, i) => `<numFmt numFmtId="${164 + i}" formatCode="${escape(format)}"/>`)),
    list('fonts', ['<font><sz val="11"/><name val="Calibri"/></font>', ...looks.map(({ bold, size = 11, color = '000000' }) =>
      `<font>${bold ? '<b/>' : ''}<sz val="${size}"/><color rgb="FF${color}"/><name val="Calibri"/></font>`)]),
    // Excel keeps the first two for itself.
    list('fills', ['<fill><patternFill patternType="none"/></fill>', '<fill><patternFill patternType="gray125"/></fill>', ...looks.map(({ fill }) =>
      (fill ? `<fill><patternFill patternType="solid"><fgColor rgb="FF${fill}"/><bgColor indexed="64"/></patternFill></fill>` : '<fill><patternFill patternType="none"/></fill>'))]),
    list('borders', ['<border><left/><right/><top/><bottom/><diagonal/></border>', ...looks.map(({ top }) =>
      `<border><left/><right/>${top ? `<top style="${top}"><color rgb="FF808080"/></top>` : '<top/>'}<bottom/><diagonal/></border>`)]),
    '<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>',
    list('cellXfs', ['<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>', ...looks.map(({ format, align = 'left', wrap, indent }, i) =>
      `<xf numFmtId="${format ? 164 + formats.indexOf(format) : 0}" fontId="${i + 1}" fillId="${i + 2}" borderId="${i + 1}" xfId="0" applyNumberFormat="1" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="${align}" vertical="center"${wrap ? ' wrapText="1"' : ''}${indent ? ` indent="${indent}"` : ''}/></xf>`)]),
    '<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>',
  ].join('');

  const cell = (entry, row, column) => {
    if (!entry) return '';
    const start = `<c r="${place(row, column)}" s="${keys.indexOf(entry.style) + 1}"`;
    const formula = entry.formula ? `<f>${escape(entry.formula)}</f>` : '';
    if (entry.value === undefined || entry.value === '') return `${start}/>`;
    if (typeof entry.value === 'number') return `${start}>${formula}<v>${entry.value}</v></c>`;
    return `${start} t="inlineStr"><is><t xml:space="preserve">${escape(entry.value)}</t></is></c>`;
  };
  const data = rows.map((cells, row) => {
    const height = heights[row] ? ` ht="${heights[row]}" customHeight="1"` : '';
    return `<row r="${row + 1}"${height}>${cells.map((entry, column) => cell(entry, row, column)).join('')}</row>`;
  }).join('');
  const sheet = [
    '<sheetPr><pageSetUpPr fitToPage="1"/></sheetPr>',
    '<sheetViews><sheetView showGridLines="0" workbookViewId="0"/></sheetViews>',
    '<sheetFormatPr defaultRowHeight="15"/>',
    `<cols>${widths.map((width, i) => `<col min="${i + 1}" max="${i + 1}" width="${width}" customWidth="1"/>`).join('')}</cols>`,
    `<sheetData>${data}</sheetData>`,
    merges.length ? list('mergeCells', merges.map(([row, from, to]) => `<mergeCell ref="${place(row, from)}:${place(row, to)}"/>`)) : '',
    '<printOptions horizontalCentered="1"/>',
    '<pageMargins left="0.5" right="0.5" top="0.5" bottom="0.5" header="0.3" footer="0.3"/>',
    `<pageSetup paperSize="${paper === 'letter' ? 1 : 9}" orientation="portrait" fitToWidth="1" fitToHeight="0"/>`,
  ].join('');

  const MAIN = 'http://schemas.openxmlformats.org/spreadsheetml/2006/main';
  const OFFICE = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships';
  const PACKAGE = 'http://schemas.openxmlformats.org/package/2006';
  const TYPE = 'application/vnd.openxmlformats-officedocument.spreadsheetml';
  const files = {
    '[Content_Types].xml': `<Types xmlns="${PACKAGE}/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="${TYPE}.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="${TYPE}.worksheet+xml"/><Override PartName="/xl/styles.xml" ContentType="${TYPE}.styles+xml"/></Types>`,
    '_rels/.rels': `<Relationships xmlns="${PACKAGE}/relationships"><Relationship Id="rId1" Type="${OFFICE}/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
    'xl/workbook.xml': `<workbook xmlns="${MAIN}" xmlns:r="${OFFICE}"><sheets><sheet name="${escape(name)}" sheetId="1" r:id="rId1"/></sheets><definedNames><definedName name="_xlnm.Print_Titles" localSheetId="0">'${escape(name)}'!$${repeat + 1}:$${repeat + 1}</definedName></definedNames><calcPr calcId="191029" fullCalcOnLoad="1"/></workbook>`,
    'xl/_rels/workbook.xml.rels': `<Relationships xmlns="${PACKAGE}/relationships"><Relationship Id="rId1" Type="${OFFICE}/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="${OFFICE}/styles" Target="styles.xml"/></Relationships>`,
    'xl/worksheets/sheet1.xml': `<worksheet xmlns="${MAIN}">${sheet}</worksheet>`,
    'xl/styles.xml': `<styleSheet xmlns="${MAIN}">${styleSheet}</styleSheet>`,
  };
  return zip(Object.entries(files).map(([path, text]) => [path, `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>\n${text}`]));
}

const xlsxColumn = (column) => String.fromCharCode(65 + column);

// An Excel file is a zip. These are small, so nothing is compressed.
function zip(files) {
  const encoder = new TextEncoder();
  const parts = [];
  const directory = [];
  let offset = 0;
  for (const [path, text] of files) {
    const name = encoder.encode(path);
    const content = encoder.encode(text);
    // Version, flags (names are UTF-8), no compression, 1 January 2026, checksum, sizes.
    const about = [[20, 2], [0x0800, 2], [0, 2], [0, 2], [0x5c21, 2], [crc32(content), 4], [content.length, 4], [content.length, 4], [name.length, 2], [0, 2]];
    const header = bytes([[0x04034b50, 4], ...about]);
    directory.push(bytes([[0x02014b50, 4], [20, 2], ...about, [0, 2], [0, 2], [0, 2], [0, 4], [offset, 4]]), name);
    parts.push(header, name, content);
    offset += header.length + name.length + content.length;
  }
  const size = directory.reduce((sum, part) => sum + part.length, 0);
  const end = bytes([[0x06054b50, 4], [0, 2], [0, 2], [files.length, 2], [files.length, 2], [size, 4], [offset, 4], [0, 2]]);
  const all = [...parts, ...directory, end];
  const result = new Uint8Array(all.reduce((sum, part) => sum + part.length, 0));
  let at = 0;
  for (const part of all) {
    result.set(part, at);
    at += part.length;
  }
  return result;
}

// Numbers as little-endian bytes, from pairs of a value and its length.
const bytes = (fields) => Uint8Array.from(fields.flatMap(([value, length]) =>
  Array.from({ length }, (_, i) => (value >>> (8 * i)) & 0xff)));

function crc32(content) {
  let crc = -1;
  for (const byte of content) {
    crc ^= byte;
    for (let bit = 0; bit < 8; bit++) crc = (crc >>> 1) ^ (crc & 1 ? 0xedb88320 : 0);
  }
  return (crc ^ -1) >>> 0;
}
