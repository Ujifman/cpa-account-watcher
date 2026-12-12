// Вставить как последний script в локальную копию ui.html.
// Запустить в узком окне браузера. Результат — body[data-ui-help-test="passed"].
(async () => {
 const assert = (ok, message) => { if (!ok) throw new Error(message); };
 const $ = id => document.getElementById(id);
 const visible = element => element.getClientRects().length > 0;
 const helpTip = button => $(button.getAttribute('aria-describedby'));
 function helpFor(control) {
  const id = control.getAttribute('aria-describedby');
  assert(id, 'Нет связи со справкой: ' + control.outerHTML);
  const tip = $(id);
  assert(tip?.textContent.trim(), 'Нет текста справки: ' + id);
  const button = tip.parentElement.querySelector('.help-button');
  assert(button.type === 'button' && visible(button), 'Значок недоступен: ' + id);
  return button;
 }
 function checkVisibleControls() {
  const controls = 'input, select, textarea, button:not(.help-button)';
  for (const control of document.querySelectorAll(controls)) {
   if (visible(control)) helpFor(control);
  }
  for (const field of document.querySelectorAll('.help-field[hidden]')) {
   assert(!visible(field.querySelector('.help-button')), 'Справка скрытого поля видна');
  }
  const ids = [...document.querySelectorAll('[id]')].map(element => element.id);
  assert(new Set(ids).size === ids.length, 'Повторяющийся ID');
 }
 const requests = [];
 const alerts = {errorThreshold:5,errorWindowSeconds:600,quotaRemainingThresholds:[30,20,10],webhooks:[]};
 const reports = {enabled:true,recipients:[]};
 let firstReportRead = true;
 window.fetch = async (path, req) => {
  requests.push({path, method:req.method, body:req.body && JSON.parse(req.body)});
  if (path.endsWith('/reports/settings')) {
   if (req.method === 'GET' && firstReportRead) {
    firstReportRead = false;
    return new Response('{"error":"fixture"}', {status:503});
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

 checkVisibleControls();
 const loginHelp = helpFor($('key'));
 loginHelp.focus();
 assert(!helpTip(loginHelp).hidden, 'Фокус не открыл справку');
 escape();
 assert(helpTip(loginHelp).hidden && document.activeElement === loginHelp, 'Escape изменил фокус или не закрыл справку');
 $('key').value = 'demo-management-key';
 await $('connection').onsubmit({preventDefault(){}});
 await tick();
 assert(visible($('reports-reload')), 'Нет кнопки повторной загрузки');
 checkVisibleControls();
 const reloadHelp = helpFor($('reports-reload'));
 reloadHelp.scrollIntoView({block:'center'});
 reloadHelp.click();
 assert(!helpTip(reloadHelp).hidden && firstReportRead === false && requests.length === 2, 'Справка выполнила повторную загрузку');
 escape();
 await $('reports-reload').onclick();

 $('add').click();
 $('reports-add').click();
 const hook = $('recipients').firstElementChild;
 const report = $('report-recipients').firstElementChild;
 const setType = (row, attr, type) => {
  const select = row.querySelector('[' + attr + '=type]');
  select.value = type;
  select.dispatchEvent(new Event('change', {bubbles:true}));
 };
 for (const hookType of ['json','telegram','rocketchat']) {
  setType(hook, 'data-field', hookType);
  for (const reportType of ['telegram','rocketchat']) {
   setType(report, 'data-report', reportType);
   checkVisibleControls();
  }
 }
 const count = requests.length;
 const test = hook.querySelector('.test');
 assert(test.disabled, 'Несохранённый вебхук доступен для теста');
 const testHelp = helpFor(test);
 testHelp.scrollIntoView({block:'center'});
 testHelp.parentElement.dispatchEvent(new PointerEvent('pointerenter', {pointerType:'mouse'}));
 const tooltip = helpTip(testHelp);
 assert(!tooltip.hidden && tooltip.textContent.includes('сохраните'), 'У отключённой кнопки нет справки');
 const box = tooltip.getBoundingClientRect();
 const target = testHelp.getBoundingClientRect();
 assert(box.left >= 0 && box.right <= document.documentElement.clientWidth, 'Справка выходит за ширину экрана');
 assert(Math.abs(box.top - target.bottom) < 1 || Math.abs(box.bottom - target.top) < 1, 'Нельзя перевести указатель на текст без зазора');
 tooltip.dispatchEvent(new PointerEvent('pointerover', {pointerType:'mouse',bubbles:true}));
 assert(!tooltip.hidden, 'Справка закрылась при наведении на текст');
 testHelp.parentElement.dispatchEvent(new PointerEvent('pointerleave', {pointerType:'mouse'}));
 assert(tooltip.hidden, 'Справка не закрылась после ухода указателя');
 const checkbox = $('reports-enabled');
 const enabled = checkbox.checked;
 const checkboxHelp = helpFor(checkbox);
 checkboxHelp.scrollIntoView({block:'center'});
 checkboxHelp.click();
 assert(!helpTip(checkboxHelp).hidden && checkbox.checked === enabled, 'Касание изменило выключатель');
 checkboxHelp.click();
 assert(helpTip(checkboxHelp).hidden, 'Повторное нажатие не закрыло справку');
 checkboxHelp.click();
 $('report-section').click();
 assert(helpTip(checkboxHelp).hidden, 'Нажатие вне подсказки не закрыло её');

 const save = $('reports-form').querySelector('.actions > .help-action:last-child > button');
 const saveHelp = helpFor(save);
 saveHelp.scrollIntoView({block:'center'});
 saveHelp.focus();
 assert(!helpTip(saveHelp).hidden, 'Подсказка к сохранению недоступна с клавиатуры');
 escape();
 assert(requests.length === count, 'Открытие справки отправило запрос или форму');
 assert($('report-recipients').children.length === 1 && $('recipients').children.length === 1, 'Справка удалила получателя');
 document.body.dataset.uiHelpTest = 'passed';
})().catch(error => {
 document.body.dataset.uiHelpTest = 'failed';
 document.body.dataset.uiHelpError = error.message;
});
