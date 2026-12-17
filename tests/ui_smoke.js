// Run with Node.js and Chrome. Set CHROME_BIN if Chrome is outside PATH.
const { spawn } = require('node:child_process');
const { mkdtempSync, readFileSync, rm } = require('node:fs');
const { createServer } = require('node:http');
const { tmpdir } = require('node:os');
const { join } = require('node:path');

const ui = readFileSync(join(__dirname, '..', 'src', 'ui.html'), 'utf8');
const test = readFileSync(join(__dirname, 'ui_help_smoke.js'), 'utf8');
const profile = mkdtempSync(join(tmpdir(), 'account-watcher-ui-'));
const page = ui.replace('</body>', () => `<script>
  const report = window.fetch.bind(window);
  const check = ${test}
  check.finally(() => report('/result', {
    method:'POST',
    body:document.body.dataset.uiHelpTest === 'passed' ? '' : document.body.dataset.uiHelpError || 'Unknown failure',
  }));
</script></body>`);

let browser;
let completed = false;
function finish(error) {
  if (completed) return;
  completed = true;
  clearTimeout(timeout);
  server.close();
  browser.kill();
  if (error) {
    console.error(error);
    process.exitCode = 1;
  } else console.log('Account Watcher UI smoke test passed');
}
const timeout = setTimeout(() => finish('UI smoke test timed out'), 30000);
const server = createServer((req, res) => {
  if (req.url === '/') {
    res.writeHead(200, {'Content-Type':'text/html; charset=utf-8'});
    res.end(page);
  } else if (req.method === 'POST' && req.url === '/result') {
    let error = '';
    req.setEncoding('utf8');
    req.on('data', chunk => { error += chunk; });
    req.on('end', () => {
      res.end();
      finish(error);
    });
  } else res.writeHead(404).end();
});
server.listen(0, '127.0.0.1', () => {
  browser = spawn(process.env.CHROME_BIN || 'google-chrome', [
    '--headless', '--window-size=420,900', '--no-first-run', '--disable-background-networking',
    '--disable-dev-shm-usage', '--disable-extensions', '--user-data-dir=' + profile,
    'http://127.0.0.1:' + server.address().port,
  ], {windowsHide:true, stdio:['ignore', 'ignore', 'inherit']});
  browser.on('error', finish);
  browser.on('close', () => {
    finish('Chrome exited before the UI smoke test completed');
    // Chrome subprocesses may still write files after the main process exits.
    rm(profile, {recursive:true, force:true, maxRetries:10, retryDelay:100}, error => {
      if (!error) return;
      console.error('Chrome profile cleanup failed:', error);
      process.exitCode = 1;
    });
  });
});
