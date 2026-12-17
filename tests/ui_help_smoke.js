// Injected into a temporary local copy by ui_smoke.js.
(async () => {
 const assert = (ok, message) => { if (!ok) throw new Error(message); };
 const $ = id => document.getElementById(id);
 const visible = element => element.getClientRects().length > 0;
 // Simulate the timer for repeated checks after verifying one real delay.
 function delayedHelp(start, cancel) {
  const {setTimeout, clearTimeout} = window;
  const pending = new Map();
  let started = 0;
  window.setTimeout = (fn, delay) => {
   assert(delay === 1000, 'Задержка подсказки должна составлять 1 секунду');
   started++;
   pending.set(fn, delay);
   return fn;
  };
  window.clearTimeout = id => pending.delete(id);
  try {
   start();
   assert(!$('tip') || $('tip').hidden, 'Подсказка открылась сразу');
   assert(pending.size === 1 && started === 1, 'Ожидался один таймер подсказки без перезапуска');
   if (cancel) {
    cancel();
    assert(!pending.size, 'Ожидание подсказки не отменено');
    return;
   }
   for (const show of pending.keys()) show();
  } finally {
   window.setTimeout = setTimeout;
   window.clearTimeout = clearTimeout;
  }
  const tip = $('tip');
  assert(tip && !tip.hidden && tip.textContent, 'Нет подсказки после задержки');
  return tip;
 }
 function hover(control, cancel) {
  control.scrollIntoView({block:'nearest'});
  return delayedHelp(() => {
   control.dispatchEvent(new PointerEvent('pointerover', {bubbles:true, pointerType:'mouse'}));
   window.dispatchEvent(new Event('resize'));
   const child = control.querySelector('svg path') || control;
   child.dispatchEvent(new PointerEvent('pointermove', {bubbles:true, pointerType:'mouse'}));
  }, cancel);
 }
 function checkVisibleControls() {
  assert(!document.querySelector('.help-button'), 'Остались отдельные кнопки справки');
  for (const control of document.querySelectorAll('input, select, textarea, button')) {
   if (visible(control)) assert(control.getAttribute('aria-description'), 'Нет описания: ' + control.outerHTML);
  }
  const ids = [...document.querySelectorAll('[id]')].map(element => element.id);
  assert(new Set(ids).size === ids.length, 'Повторяющийся ID');
 }
 const requests = [];
 const alerts = {errorThreshold:5,errorWindowSeconds:600,quotaRemainingThresholds:[30,20,10],webhooks:[]};
 let reports = {enabled:true,recipients:[]};
 let firstReportRead = true;
 let rejectSave = false;
 let testReply = {accountRead:{status:'ok', names:['example']}, delivery:{status:'accepted'}};
 let keySource = 'missing';
 const dataDir = '/plugins/data/<em>測試</em>/' + 'a'.repeat(100);
 window.fetch = async (path, req) => {
  requests.push({path, method:req.method, body:req.body && JSON.parse(req.body)});
  if (rejectSave && req.method === 'PUT') return Response.json({error:'fixture error'}, {status:400});
  if (path.endsWith('/connection')) {
   if (req.method === 'PUT') keySource = JSON.parse(req.body).clear ? 'missing' : 'settings';
   return new Response(JSON.stringify({source:keySource,url:'http://127.0.0.1:8431',dataDir}));
  }
  if (path.endsWith('/reports/send')) return new Response('{"sent":true,"accountsFailed":false}');
  if (path.endsWith('/reports/settings')) {
   if (req.method === 'GET' && firstReportRead) {
    firstReportRead = false;
    return new Response('{"error":"fixture"}', {status:503});
   }
   if (req.method === 'PUT') {
    const update = JSON.parse(req.body);
    if (update.recipients[0]?.cron === '0 35 * * *')
     return Response.json({error:'получатель 1: неверное выражение cron'}, {status:400});
    reports = update;
    reports.recipients.forEach((item,i) => { item.id ||= 'chat-' + i; });
   }
   return new Response(JSON.stringify(reports));
  }
  if (path.endsWith('/test-connection')) return Response.json(testReply, {status:testReply.error ? 503 : 200});
  if (path.endsWith('/settings')) {
   if (req.method === 'PUT') {
    Object.assign(alerts, JSON.parse(req.body));
    alerts.webhooks = alerts.webhooks.map(({name,type,id},i) => ({name,type,id:id || 'hook-' + i}));
   }
   return Response.json(alerts);
  }
  throw new Error('Неожиданный сетевой запрос: ' + path);
 };
 function escape() {
  document.dispatchEvent(new KeyboardEvent('keydown', {key:'Escape', bubbles:true,cancelable:true}));
 }
 const tick = () => new Promise(resolve => setTimeout(resolve,0));

 await loginReady;
 const picker = $('language');
 function choose(code) {
  picker.value = code;
  picker.dispatchEvent(new Event('change'));
 }
 const languages = ['en','zh-CN','zh-TW','ko','tr','vi','ru'];
 assert(picker.options.length === languages.length + 1, 'Unexpected language options');
 const keys = Object.keys(translations.en);
 for (const lang of languages) {
  choose(lang);
  const dict = translations[lang];
  assert(document.documentElement.lang === lang && $('connection').querySelector('h2').textContent === dict.connection, lang);
  assert(keys.every(k => dict[k]?.trim()) && Object.keys(dict).length === keys.length, 'Incomplete catalog ' + lang);
  assert($('key').getAttribute('aria-description') === dict.keyHelp, 'Wrong tooltip ' + lang);
  assert($('report-row').content.querySelector('[data-report="cron"]').getAttribute('aria-description') === dict.cronHelp,
    'Wrong template language ' + lang);
  assert(localStorage.getItem('cpa-account-watcher-language') === lang, 'Selection was not saved');
  assert(apiMessage('получатель 3: неверное выражение cron') === dict.recipient + ' 3: ' + dict.fixCron,
    'Lost recipient number in API error ' + lang);
  assert(apiMessage('получатель вернул HTTP 400') === 'HTTP 400',
    'Lost status code in API error ' + lang);
 }
 localStorage.setItem('cli-proxy-language', JSON.stringify({state:{language:'zh-TW'}}));
 choose('');
 assert(document.documentElement.lang === 'zh-TW', 'Auto did not use CPA');
 localStorage.setItem('cli-proxy-language', 'ru');
 window.dispatchEvent(new StorageEvent('storage', {key:'cli-proxy-language'}));
 assert(document.documentElement.lang === 'ru', 'Auto did not follow CPA');
 $('key').dispatchEvent(new PointerEvent('pointerover', {bubbles:true, pointerType:'mouse'}));
 await new Promise(resolve => setTimeout(resolve, 1100));
 assert($('tip') && !$('tip').hidden && $('tip').textContent === translations.ru.keyHelp, 'Delayed tooltip missing');
 escape();
 checkVisibleControls();
 assert(!$('remember').checked, 'Запоминание включено без согласия');
 if (!$('remember-option').hidden) {
  const option = $('remember');
  hover(option);
  assert(!option.checked, 'Подсказка включила запоминание');
  escape();
 }
 const loginHelp = $('key');
 hover(loginHelp, () => loginHelp.closest('[data-help]').dispatchEvent(new PointerEvent('pointerleave')));
 hover(loginHelp, escape);
 delayedHelp(() => loginHelp.focus());
 escape();
 assert($('tip').hidden && document.activeElement === loginHelp, 'Escape изменил фокус или не закрыл справку');
 $('key').value = 'demo-management-key';
 await $('connection').onsubmit({preventDefault(){}});
 await tick();
 if (!$('remember-option').hidden) assert(!await credential('get'), 'Вход сохранился без согласия');
 assert(visible($('connection-notice')) && requests.every(r => r.method === 'GET'), 'Ключ сохранился без согласия');
 const settingsIcon = $('open-connection').querySelector('svg');
 const settingsTip = delayedHelp(() => {
  settingsIcon.dispatchEvent(new PointerEvent('pointerover', {bubbles:true, pointerType:'mouse'}));
  display(alerts);
 });
 assert(settingsTip.textContent === $('open-connection').dataset.help, 'Обновление алертов сбросило подсказку настроек');
 escape();
 delayedHelp(() => settingsIcon.dispatchEvent(new PointerEvent('pointermove', {bubbles:true, pointerType:'mouse'})));
 escape();
 await $('open-connection').onclick();
 checkVisibleControls();
 for (const lang of languages) {
  choose(lang);
  assert(visible($('storage')) && $('storage').querySelector('span').textContent === translations[lang].dataDir, 'Data directory label ' + lang);
  assert($('data-dir').textContent === dataDir && !$('data-dir').childElementCount, 'Literal data directory ' + lang);
  assert($('data-dir').scrollWidth <= $('data-dir').clientWidth, 'Data directory causes horizontal overflow ' + lang);
 }
 assert($('management-url').value.endsWith(':8431'), 'Адрес из настроек не загружен');
 $('management-url').value = 'http://127.0.0.1:9001';
 await $('use-login').onclick();
 assert(requests.at(-1).body.url.endsWith(':9001'), 'Адрес не передан с ключом');
 assert(requests.at(-1).body?.key === 'demo-management-key' && $('connection-notice').hidden, 'Ключ входа не применился');
 assert(!$('background-key').value && visible($('clear-key')), 'Сохранённый ключ должен оставаться скрытым');
 $('close-connection').click();
 await tick();
 $('reports-tab').click();
 assert(visible($('reports-reload')), 'Нет кнопки повторной загрузки');
 checkVisibleControls();
 const beforeReload = requests.length;
 hover($('reports-reload'));
 assert(firstReportRead === false && requests.length === beforeReload, 'Справка выполнила повторную загрузку');
 escape();
 await $('reports-reload').onclick();

 $('alerts-tab').click();
 assert(!$('save') && $('save-thresholds').disabled, 'Лишняя кнопка сохранения');
 $('threshold').value = '8';
 $('threshold').dispatchEvent(new Event('input',{bubbles:true}));
 $('add').click();
 const value = (attr, name, value) => {
  const input = $('editor-fields').querySelector('[' + attr + '=' + name + ']');
  input.value = value;
  input.dispatchEvent(new Event('change', {bubbles:true}));
 };
 for (const type of ['json','telegram','rocketchat']) {
  value('data-field','type',type);
  checkVisibleControls();
 }
 value('data-field','name','Дежурный');
 value('data-field','url','https://example.invalid/chat');
 const submitEditor = () => $('editor-form').onsubmit({preventDefault(){}});
 assert($('editor-submit').textContent.trim() === 'Сохранить', 'Нет сохранения в диалоге');
 rejectSave = true;
 await submitEditor();
 assert($('editor').open && $('editor').querySelector('output').textContent.includes('fixture error') &&
  !$('recipients').children.length && $('editor-fields').querySelector('[data-field=name]').value === 'Дежурный',
  'Ошибка сохранения закрыла редактор или применила черновик');
 rejectSave = false;
 const beforeSave = requests.length;
 const firstSave = submitEditor();
 await submitEditor();
 await firstSave;
 assert(requests.length === beforeSave + 1 && !$('editor').open && alerts.webhooks.length === 1 && alerts.errorThreshold === 5 &&
  $('threshold').value === '8' && !$('save-thresholds').disabled, 'Сохранение получателя затронуло пороги');
 const hook = $('recipients').firstElementChild;
 $('reports-tab').click();
 $('reports-add').click();
 for (const type of ['telegram','rocketchat']) {
  value('data-report','type',type);
  checkVisibleControls();
 }
 value('data-report','name','Сводка');
 value('data-report','cron','0 9 * * 1-5');
 const zone = $('editor-fields').querySelector('[data-report=timezone]');
 const toggleZone = $('editor-fields').querySelector('.zone-picker button');
 const searchZone = $('zone-menu').querySelector('input');
 const zones = $('zone-menu').querySelector('select');
 assert(zone.type === 'hidden' && zone.value === 'UTC', 'Неверный часовой пояс по умолчанию');
 toggleZone.click();
 checkVisibleControls();
 assert(zones.options.length > 300 && zones.value === 'UTC', 'Неполный список часовых поясов');
 searchZone.value = 'wrong-zone';
 searchZone.dispatchEvent(new Event('input'));
 assert(zones.hidden && visible($('zone-menu').querySelector('small')) && zone.value === 'UTC',
  'Произвольное значение попало в расписание');
 searchZone.value = 'MoS';
 searchZone.dispatchEvent(new Event('input'));
 assert([...zones.options].every(o => o.value.toLowerCase().includes('mos')) && zones.value === 'Europe/Moscow',
  'Фильтр часовых поясов');
 searchZone.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',bubbles:true,cancelable:true}));
 assert(zone.value === 'Europe/Moscow' && $('zone-menu').hidden && $('editor').open, 'Выбор зоны закрыл редактор');
 toggleZone.click();
 searchZone.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true,cancelable:true}));
 assert($('zone-menu').hidden && $('editor').open, 'Escape не закрыл список');
 choose('ko');
 assert($('editor-fields').querySelector('[data-report="name"]').value === 'Сводка' &&
  $('editor-title').textContent === translations.ko.chatSettings, 'Switching lost the report draft');
 choose('ru');
 assert(!$('reports-save') && $('editor-submit').textContent.trim() === 'Сохранить', 'Лишнее сохранение сводок');
 const beforeCreate = requests.length;
 const created = new Promise(resolve => {
  const observer = new MutationObserver(() => {
   if ($('editor').open) return;
   observer.disconnect();
   resolve();
  });
  observer.observe($('editor'), {attributes:true, attributeFilter:['open']});
 });
 $('editor-form').requestSubmit();
 await created;
 assert(requests.length === beforeCreate + 1 && requests.at(-1).method === 'PUT' &&
  requests.at(-1).path.endsWith('/reports/settings') && !$('editor').open, 'Чат не сохранён из диалога');
 $('alerts-tab').click();
 const count = requests.length;
 const test = hook.querySelector('.test');
 assert(!test.disabled, 'Для проверки требуется второе сохранение');
 test.scrollIntoView({block:'center'});
 const tooltip = hover(test);
 assert(tooltip.textContent === translations.ru.testHelp, 'У кнопки теста нет справки');
 const box = tooltip.getBoundingClientRect();
 assert(box.left >= 0 && box.right <= document.documentElement.clientWidth, 'Справка выходит за ширину экрана');
 window.dispatchEvent(new Event('resize'));
 assert(!tooltip.hidden, 'Изменение размера панели закрыло подсказку');
 test.dispatchEvent(new PointerEvent('pointerleave'));
 assert(tooltip.hidden, 'Справка не закрылась после ухода указателя');
 $('reports-tab').click();
 const checkbox = $('reports-enabled');
 const enabled = checkbox.checked;
 hover(checkbox);
 assert(checkbox.checked === enabled, 'Наведение изменило выключатель');
 escape();
 assert(tooltip.hidden, 'Escape не закрыл подсказку');
 delayedHelp(() => $('reports-add').focus());
 assert(!tooltip.hidden, 'Подсказка к добавлению чата недоступна с клавиатуры');
 escape();
 assert(requests.length === count, 'Открытие справки отправило запрос или форму');
 assert($('report-recipients').children.length === 1 && $('recipients').children.length === 1, 'Справка удалила получателя');
 const chat = selector => $('report-recipients').querySelector(selector);
 choose('vi');
 assert(chat('.test').dataset.help === translations.vi.sendHelp &&
  chat('.test').getAttribute('aria-label').includes('Сводка') &&
  $('reports-result').textContent === translations.vi.reportsSaved, 'Dynamic labels were not updated');
 choose('ru');
 assert(!chat('.test').disabled && chat('.chat-enabled').checked, 'Неверное состояние нового чата');
 const savedReports = requests.at(-1).body;
 assert(savedReports.recipients[0].timezone === 'Europe/Moscow' && !('webhooks' in savedReports), 'Неверные настройки сводок');
 chat('.edit').click();
 assert($('zone-value').textContent === 'Europe/Moscow', 'Потерян часовой пояс при редактировании');
 value('data-report','cron','0 35 * * *');
 await submitEditor();
 const cron = $('editor-fields').querySelector('[data-report=cron]');
 assert($('editor').open && cron.getAttribute('aria-invalid') === 'true' &&
  $('editor-fields').querySelector('.cron-error').textContent === translations.ru.fixCron,
  'Ошибка сервера не отмечена в поле расписания');
 value('data-report','cron','0 10 * * 1-5');
 cron.dispatchEvent(new Event('input'));
 rejectSave = true;
 await submitEditor();
 assert($('editor').open && $('editor').querySelector('output').textContent.includes('fixture error') &&
  $('editor-fields').querySelector('[data-report=cron]').value === '0 10 * * 1-5' &&
  chat('.mono').textContent === '0 9 * * 1-5', 'Ошибка сохранения изменила расписание или закрыла редактор');
 rejectSave = false;
 await submitEditor();
 assert(!$('editor').open && reports.recipients[0].cron === '0 10 * * 1-5' &&
  reports.recipients[0].id === 'chat-0', 'Исправленное расписание не сохранено');
 const beforeCancel = requests.length;
 chat('.edit').click();
 value('data-report','name','Отменённая правка');
 $('cancel').click();
 await tick();
 assert(requests.length === beforeCancel && chat('.identity b').textContent === 'Сводка', 'Отмена изменила чат');
 checkVisibleControls();
 const beforeSend = requests.length;
 assert(hover(chat('.test')).textContent.includes('Отправить сейчас'), 'Нет подсказки для ручной отправки');
 escape();
 const pendingSend = chat('.test').onclick();
 assert(chat('.test').disabled, 'Кнопка доступна во время отправки');
 chat('.test').click();
 await pendingSend;
 assert(requests.length === beforeSend+1 && requests.at(-1).path.endsWith('/reports/send') &&
  requests.at(-1).method === 'POST' && JSON.stringify(requests.at(-1).body) === '{"recipientId":"chat-0"}',
  'Повторная отправка или неверный получатель');
 assert(chat('output').textContent.includes('отправлена'), 'Нет результата отправки');
 function switchReport(control) {
  control.click();
  const fields = checkbox.closest('fieldset');
  assert(fields.disabled, 'Возможна параллельная запись сводок');
  return new Promise(resolve => {
   const observer = new MutationObserver(() => {
    if (fields.disabled) return;
    observer.disconnect();
    resolve();
   });
   observer.observe(fields, {attributes:true, attributeFilter:['disabled']});
  });
 }
 rejectSave = true;
 for (const control of [checkbox, chat('.chat-enabled')]) {
  const before = requests.length;
  const pendingSwitch = switchReport(control);
  checkbox.click();
  await pendingSwitch;
  assert(requests.length === before + 1 && control.checked && !checkbox.matches(':disabled') &&
   $('reports-result').textContent.includes('fixture error'), 'Ошибка переключения не восстановила настройки');
 }
 rejectSave = false;
 await switchReport(chat('.chat-enabled'));
 assert(chat('.test').disabled && chat('.next-report').textContent.includes('выключен'), 'Пауза не отражена в строке');
 assert(reports.recipients[0].disabled && !chat('.chat-enabled').checked, 'Пауза не сохранилась');
 const resume = switchReport(chat('.chat-enabled'));
 assert(chat('.test').matches(':disabled'), 'Чат доступен до сохранения включения');
 await resume;
 assert(!reports.recipients[0].disabled && !chat('.test').disabled, 'Чат не возобновлён');
 await switchReport(checkbox);
 assert(!chat('.test').disabled && !reports.enabled && !reports.recipients[0].disabled,
  'Общее расписание блокирует ручной запуск или чат не возобновлён');
 await switchReport(checkbox);
 assert(reports.enabled, 'Расписание не включилось');
 const beforeRemoval = requests.length;
 chat('.remove').click();
 assert($('delete-dialog').open && $('delete-name').textContent === 'Сводка', 'Нет подтверждения удаления чата');
 $('delete-cancel').click();
 await tick();
 assert(requests.length === beforeRemoval && chat('.test'), 'Отмена удалила чат');
 chat('.remove').click();
 rejectSave = true;
 await $('delete-confirm').onclick();
 assert($('delete-dialog').open && chat('.test') &&
  $('delete-dialog').querySelector('output').textContent.includes('fixture error'), 'Потеря чата после ошибки');
 rejectSave = false;
 await $('delete-confirm').onclick();
 assert(!$('delete-dialog').open && !reports.recipients.length && reports.enabled && !chat('.test') &&
  $('threshold').value === '8' && alerts.errorThreshold === 5, 'Удаление чата затронуло другие настройки');
 $('alerts-tab').click();
 hook.querySelector('.edit').click();
 value('data-field','name','Отменённая правка');
 $('cancel').click();
 await tick();
 await $('settings').onsubmit({preventDefault(){}});
 const savedAlerts = requests.at(-1).body;
 assert(savedAlerts.webhooks[0].name === 'Дежурный' && !('recipients' in savedAlerts) &&
  savedAlerts.errorThreshold === 8 && $('save-thresholds').disabled, 'Ошибка сохранения порогов');
 $('add').click();
 value('data-field','type','telegram');
 value('data-field','name','Telegram');
 value('data-field','chatId','-10042');
 value('data-field','botToken','111:fixture-token');
 const editorClosed = new Promise(resolve => $('editor').addEventListener('close',resolve,{once:true}));
 $('editor-submit').click();
 await editorClosed;
 const telegram = selector => $('recipients').lastElementChild.querySelector(selector);
 assert(!telegram('.test').disabled && alerts.webhooks.length === 2, 'Получатель не сохранён');
 const beforeTest = requests.length;
 const pendingTest = telegram('.test').onclick();
 assert(telegram('.test').disabled && visible(telegram('output')) &&
  telegram('output').textContent === translations.ru.testing, 'Нет статуса отправки теста');
 telegram('.test').click();
 await pendingTest;
 assert(requests.length === beforeTest+1 && requests.at(-1).path.endsWith('/test-connection') &&
  requests.at(-1).method === 'POST' && JSON.stringify(requests.at(-1).body) === '{"webhookId":"hook-1"}',
  'Повтор теста или неверный получатель');
 assert(visible(telegram('output')) && telegram('output').textContent.includes(translations.ru.accepted),
  'Нет подтверждения приёма Telegram: ' + telegram('output').textContent);
 $('threshold').dispatchEvent(new Event('input',{bubbles:true}));
 assert(!telegram('.test').disabled, 'Правка порога отключила тест сохранённого получателя');
 testReply = {accountRead:{status:'error'}, delivery:{status:'failed',message:'получатель вернул HTTP 403'}};
 const beforeDelete = requests.length;
 $('recipients').firstElementChild.querySelector('.remove').click();
 assert($('delete-dialog').open && $('delete-name').textContent === 'Дежурный' &&
  document.activeElement === $('delete-cancel'), 'Нет безопасного подтверждения удаления');
 checkVisibleControls();
 $('delete-cancel').click();
 assert(requests.length === beforeDelete && alerts.webhooks.length === 2, 'Отмена удалила получателя');
 $('recipients').firstElementChild.querySelector('.remove').click();
 rejectSave = true;
 await $('delete-confirm').onclick();
 assert($('delete-dialog').open && $('recipients').children.length === 2 &&
  $('delete-dialog').querySelector('output').textContent.includes('fixture error'), 'Потеря получателя после ошибки');
 rejectSave = false;
 const pendingFailure = telegram('.test').onclick();
 await $('delete-confirm').onclick();
 assert(!$('delete-dialog').open && alerts.webhooks.length === 1 && alerts.webhooks[0].name === 'Telegram',
  'Удаление не сохранилось');
 await pendingFailure;
 assert(visible(telegram('output')) && telegram('output').textContent.startsWith(translations.ru.failed) &&
  telegram('output').textContent.includes('HTTP 403') && telegram('output').textContent.includes(translations.ru.accountError),
  'Нет ошибки доставки или чтения аккаунтов');
 testReply = {accountRead:{status:'ok',names:['a'.repeat(500)]},
  delivery:{status:'partial',message:'Принято частей: 1. получатель вернул HTTP 500'}};
 await telegram('.test').onclick();
 assert(telegram('output').textContent.startsWith(translations.ru.partial) &&
  telegram('output').textContent.includes('HTTP 500') && telegram('output').scrollWidth <= telegram('output').clientWidth,
  'Нет статуса частичной отправки или строка выходит за границы');
 choose('en');
 assert(telegram('output').textContent.startsWith(translations.en.partial), 'Статус не переведён');
 choose('ru');
 testReply = {error:'Account Watcher is not running'};
 await telegram('.test').onclick();
 assert(telegram('output').textContent.includes(translations.ru.serviceUnavailable) && !telegram('.test').disabled,
  'Ошибка API не показана или повтор теста заблокирован');
 telegram('.edit').click();
 value('data-field','chatId','-10043');
 await submitEditor();
 assert(!telegram('.test').disabled && telegram('output').hidden && requests.at(-1).body.webhooks[0].chatId === '-10043',
  'Изменённый чат не сохранён или остался результат старого теста');
 assert(!('botToken' in requests.at(-1).body.webhooks[0]) && requests.at(-1).body.errorThreshold === 8,
  'Сохранение повторно передало секрет или сбросило порог');
 document.body.dataset.uiHelpTest = 'passed';
})().catch(error => {
 document.body.dataset.uiHelpTest = 'failed';
 document.body.dataset.uiHelpError = error.message;
});
