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
   assert(delay === 3000, 'Задержка подсказки должна составлять 3 секунды');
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
 let keySource = 'missing';
 const dataDir = '/plugins/data/<em>測試</em>/' + 'a'.repeat(100);
 window.fetch = async (path, req) => {
  requests.push({path, method:req.method, body:req.body && JSON.parse(req.body)});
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
    reports = JSON.parse(req.body);
    reports.recipients.forEach((item,i) => { item.id ||= 'chat-' + i; });
   }
   return new Response(JSON.stringify(reports));
  }
  if (path.endsWith('/settings')) return new Response(JSON.stringify(alerts));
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
 await new Promise(resolve => setTimeout(resolve, 3100));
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
 $('editor-form').requestSubmit();
 await tick();
 const hook = $('recipients').firstElementChild;
 $('reports-tab').click();
 $('reports-add').click();
 for (const type of ['telegram','rocketchat']) {
  value('data-report','type',type);
  checkVisibleControls();
 }
 value('data-report','name','Сводка');
 value('data-report','cron','0 9 * * 1-5');
 choose('ko');
 assert($('editor-fields').querySelector('[data-report="name"]').value === 'Сводка' &&
  $('editor-title').textContent === translations.ko.chatSettings, 'Switching lost the report draft');
 choose('ru');
 $('editor-form').requestSubmit();
 await tick();
 $('alerts-tab').click();
 const count = requests.length;
 const test = hook.querySelector('.test');
 assert(test.disabled, 'Несохранённый вебхук доступен для теста');
 test.scrollIntoView({block:'center'});
 const tooltip = hover(test);
 assert(tooltip.textContent.includes('сохраните'), 'У отключённой кнопки нет справки');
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
 delayedHelp(() => $('reports-save').focus());
 assert(!tooltip.hidden, 'Подсказка к сохранению недоступна с клавиатуры');
 escape();
 assert(requests.length === count, 'Открытие справки отправило запрос или форму');
 assert($('report-recipients').children.length === 1 && $('recipients').children.length === 1, 'Справка удалила получателя');
 const chat = selector => $('report-recipients').querySelector(selector);
 choose('vi');
 assert(chat('.test').dataset.help === translations.vi.saveFirst &&
  chat('.test').getAttribute('aria-label').includes('Сводка') &&
  $('reports-result').textContent === translations.vi.dirty, 'Dynamic labels were not updated');
 choose('ru');
 assert(chat('.test').disabled && chat('.chat-enabled').checked, 'Неверное состояние нового чата');
 await $('reports-form').onsubmit({preventDefault(){}});
 const savedReports = requests.at(-1).body;
 assert(savedReports.recipients[0].timezone === 'UTC' && !('webhooks' in savedReports), 'Неверный черновик сводок');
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
 chat('.chat-enabled').click();
 assert(chat('.test').disabled && chat('.next-report').textContent.includes('выключен'), 'Пауза не отражена в строке');
 await $('reports-form').onsubmit({preventDefault(){}});
 assert(reports.recipients[0].disabled && !chat('.chat-enabled').checked, 'Пауза не сохранилась');
 chat('.chat-enabled').click();
 assert(chat('.test').disabled, 'Чат доступен до сохранения включения');
 checkbox.click();
 await $('reports-form').onsubmit({preventDefault(){}});
 assert(!chat('.test').disabled && !reports.enabled && !reports.recipients[0].disabled,
  'Общее расписание блокирует ручной запуск или чат не возобновлён');
 $('alerts-tab').click();
 hook.querySelector('.edit').click();
 value('data-field','name','Отменённая правка');
 $('cancel').click();
 await tick();
 await $('settings').onsubmit({preventDefault(){}});
 const savedAlerts = requests.at(-1).body;
 assert(savedAlerts.webhooks[0].name === 'Дежурный' && !('recipients' in savedAlerts), 'Черновик алертов изменился');
 document.body.dataset.uiHelpTest = 'passed';
})().catch(error => {
 document.body.dataset.uiHelpTest = 'failed';
 document.body.dataset.uiHelpError = error.message;
});
