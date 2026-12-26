// Some spreadsheets skip whitespace and invisible characters before a formula.
// Keep the apostrophe outside that prefix, as in the CLI export.
function csvField(value) {
  const text = String(value ?? '');
  const formula = /^(?:[\t\r]|[\p{White_Space}\p{Cc}\p{Cf}]*[=+\-@＝＋－＠])/u.test(text);
  return '"' + (formula ? "'" : '') + text.replaceAll('"', '""') + '"';
}
