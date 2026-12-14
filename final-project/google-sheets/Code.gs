/** CashCraft: bound script for a personal Google spreadsheet. */
const NAMES = { transactions: 'Транзакции', budgets: 'Бюджеты', report: 'Отчёт' };
function onOpen() {
  SpreadsheetApp.getUi().createMenu('CashCraft')
    .addItem('1. Подготовить листы', 'setupSheets')
    .addItem('2. Подключение и вход', 'showLogin')
    .addSeparator()
    .addItem('Отправить новые бюджеты', 'sendBudgets')
    .addItem('Отправить новые транзакции', 'sendTransactions')
    .addItem('Обновить отчёт', 'loadReport')
    .addItem('Включить автоотправку', 'enableAutoSync')
    .addItem('Выключить автоотправку', 'disableAutoSync')
    .addItem('Выйти', 'logout').addToUi();
}
function props_() { return PropertiesService.getUserProperties(); }
function showLogin() {
  SpreadsheetApp.getUi().showSidebar(HtmlService.createHtmlOutputFromFile('Login').setTitle('CashCraft — вход'));
}
function getSavedUrl() { return props_().getProperty('API_URL') || ''; }
function authenticate(base, email, password, register) {
  base = String(base).trim().replace(/\/+$/, '');
  if (!/^https:\/\/[a-zA-Z0-9.-]+(?::\d+)?$/.test(base)) throw new Error('Нужен публичный HTTPS-адрес API без пути.');
  props_().setProperty('API_URL', base);
  const input = { email: String(email).trim(), password: password };
  if (register) request_('POST', '/api/auth/register', input, false);
  const result = request_('POST', '/api/auth/login', input, false);
  props_().setProperty('JWT', result.access_token);
  return 'Вход выполнен. Можно отправлять данные и получать отчёт.';
}
function logout() { props_().deleteProperty('JWT'); }
function request_(method, path, data, authorized = true) {
  const base = props_().getProperty('API_URL');
  if (!base) throw new Error('Сначала настройте подключение через меню CashCraft.');
  const options = { method: method.toLowerCase(), muteHttpExceptions: true, headers: {} };
  if (authorized) {
    const jwt = props_().getProperty('JWT');
    if (!jwt) throw new Error('Сначала войдите через меню CashCraft.');
    options.headers.Authorization = 'Bearer ' + jwt;
  }
  if (data !== undefined) { options.contentType = 'application/json'; options.payload = JSON.stringify(data); }
  const response = UrlFetchApp.fetch(base + path, options);
  let result; try { result = JSON.parse(response.getContentText()); } catch (_) { throw new Error('API вернул неверный ответ. Проверьте адрес.'); }
  if (response.getResponseCode() >= 400) {
    if (response.getResponseCode() === 401) throw new Error('Срок входа истёк. Войдите заново.');
    throw new Error(result.error || 'Ошибка API: ' + response.getResponseCode());
  }
  return result;
}
function sheet_(name) { return SpreadsheetApp.getActive().getSheetByName(name) || SpreadsheetApp.getActive().insertSheet(name); }
function setupSheets() {
  const t = sheet_(NAMES.transactions), b = sheet_(NAMES.budgets), r = sheet_(NAMES.report);
  t.getRange(1, 1, 1, 6).setValues([['Сумма', 'Категория', 'Описание', 'Дата', 'Отправить', 'Статус']]);
  b.getRange(1, 1, 1, 4).setValues([['Категория', 'Лимит', 'Отправить', 'Статус']]);
  t.getRange(2, 5, Math.max(t.getMaxRows() - 1, 1), 1).insertCheckboxes();
  b.getRange(2, 3, Math.max(b.getMaxRows() - 1, 1), 1).insertCheckboxes();
  t.getRange('A2:A').setNumberFormat('0.00'); b.getRange('B2:B').setNumberFormat('0.00');
  t.getRange('D2:D').setNumberFormat('yyyy-mm-dd');
  r.getRange('A1:B1').setValues([['Начало периода', 'Конец периода']]);
  if (!r.getRange('A2').getValue()) r.getRange('A2:B2').setValues([['2026-12-01', '2026-12-31']]);
  r.getRange('A4:D4').setValues([['Категория', 'Расходы', 'Бюджет', 'Использовано, %']]);
  [t, b, r].forEach(s => { s.setFrozenRows(1); s.getRange(1, 1, 1, s.getLastColumn()).setFontWeight('bold').setBackground('#dbeafe'); s.autoResizeColumns(1, s.getLastColumn()); });
}
function date_(value) {
  if (Object.prototype.toString.call(value) === '[object Date]') return Utilities.formatDate(value, SpreadsheetApp.getActive().getSpreadsheetTimeZone(), 'yyyy-MM-dd');
  const s = String(value).trim(); if (!/^\d{4}-\d{2}-\d{2}$/.test(s)) throw new Error('Дата должна быть YYYY-MM-DD.'); return s;
}
function money_(value) { const n = Number(String(value).replace(',', '.')); if (!Number.isFinite(n) || n <= 0 || Math.abs(n * 100 - Math.round(n * 100)) > 0.00001) throw new Error('Нужна положительная сумма с точностью до копеек.'); return Math.round(n * 100) / 100; }
function sendTransactions() { sync_(NAMES.transactions); }
function sendBudgets() { sync_(NAMES.budgets); }
function sync_(name, onlyRow) {
  const lock = LockService.getDocumentLock(); if (!lock.tryLock(1000)) throw new Error('Отправка уже выполняется.');
  try {
    const s = sheet_(name), isTx = name === NAMES.transactions, last = s.getLastRow();
    for (let row = onlyRow || 2; row <= (onlyRow || last); row++) {
      const v = s.getRange(row, 1, 1, isTx ? 6 : 4).getValues()[0];
      const markCol = isTx ? 5 : 3, statusCol = isTx ? 6 : 4;
      if (v[markCol - 1] !== true || (isTx && /^Сохранено/.test(String(v[statusCol - 1])))) continue;
      try {
        let result;
        if (isTx) result = request_('POST', '/api/transactions', { amount: money_(v[0]), category: String(v[1]).trim(), description: String(v[2]), date: date_(v[3]) });
        else result = request_('POST', '/api/budgets', { category: String(v[0]).trim(), limit: money_(v[1]) });
        s.getRange(row, statusCol).setValue(isTx ? 'Сохранено, ID ' + result.id : 'Сохранено');
        s.getRange(row, markCol).setValue(false);
      } catch (error) { s.getRange(row, statusCol).setValue('Ошибка: ' + error.message); }
    }
  } finally { lock.releaseLock(); }
}
function loadReport() {
  const s = sheet_(NAMES.report), period = s.getRange('A2:B2').getValues()[0];
  const report = request_('GET', '/api/reports/summary?from=' + encodeURIComponent(date_(period[0])) + '&to=' + encodeURIComponent(date_(period[1])));
  if (s.getMaxRows() > 4) s.getRange(5, 1, s.getMaxRows() - 4, 4).clearContent();
  const rows = report.categories.map(c => [c.category, c.amount, c.limit === null ? '' : c.limit, c.used_percent === null ? '' : c.used_percent]);
  rows.push(['ИТОГО', report.total, '', '']);
  if (s.getMaxRows() < rows.length + 4) s.insertRowsAfter(s.getMaxRows(), rows.length + 4 - s.getMaxRows());
  // Category text is escaped so a category starting with '=' cannot become a formula.
  rows.forEach(row => { if (/^[=+\-@]/.test(String(row[0]))) row[0] = "'" + row[0]; });
  s.getRange(5, 1, rows.length, 4).setValues(rows);
  s.getRange(5, 2, rows.length, 3).setNumberFormat('0.00');
  s.autoResizeColumns(1, 4);
}
function enableAutoSync() {
  disableAutoSync();
  ScriptApp.newTrigger('installedEdit').forSpreadsheet(SpreadsheetApp.getActive()).onEdit().create();
  SpreadsheetApp.getUi().alert('Автоотправка включена. Заполните строку и установите флажок «Отправить». Используйте личную копию таблицы.');
}
function disableAutoSync() { ScriptApp.getProjectTriggers().filter(t => t.getHandlerFunction() === 'installedEdit').forEach(t => ScriptApp.deleteTrigger(t)); }
function installedEdit(e) {
  if (!e || !e.range || e.range.getNumRows() !== 1 || e.range.getNumColumns() !== 1) return;
  const name = e.range.getSheet().getName(), col = e.range.getColumn();
  if (e.range.getRow() < 2 || e.value !== 'TRUE') return;
  if ((name === NAMES.transactions && col === 5) || (name === NAMES.budgets && col === 3)) {
    const editor = e.user && e.user.getEmail(), owner = Session.getEffectiveUser().getEmail();
    if (!editor || !owner || editor !== owner) {
      e.range.offset(0, 1).setValue('Отправьте строку вручную через меню CashCraft: редактор не подтверждён.');
      return;
    }
    sync_(name, e.range.getRow());
  }
}
