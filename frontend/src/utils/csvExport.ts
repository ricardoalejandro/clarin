// Spreadsheet programs can evaluate even quoted CSV fields as formulas.
// Keep real numbers and XLSX cells unchanged.
export function csvTextRows(rows: Record<string, string | number>[]) {
  return rows.map(row => Object.fromEntries(Object.entries(row).map(([key, value]) => [
    key,
    typeof value === 'string' && /^[\s\u0000-\u001f]*[=+@-]/u.test(value) ? `'${value}` : value,
  ])))
}
