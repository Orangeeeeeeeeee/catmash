import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { spawn } from 'node:child_process';

const dir = path.dirname(fileURLToPath(import.meta.url));
const CHROME = process.env.CHROME_PATH || 'chromium';
const LD = process.env.CHROME_LD_LIBRARY_PATH || '';
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function waitForEndpoint(port) {
  for (let i = 0; i < 100; i++) {
    try {
      const res = await fetch(`http://127.0.0.1:${port}/json/list`);
      if (res.ok) return await res.json();
    } catch {}
    await sleep(150);
  }
  throw new Error('CDP endpoint did not start');
}

async function render(key, port) {
  const profile = `/tmp/chrome-catmash-png-${key}-${Date.now()}`;
  const chrome = spawn(
    CHROME,
    [
      '--headless=new', '--no-sandbox', '--disable-gpu', '--disable-dev-shm-usage',
      '--hide-scrollbars', '--no-first-run', '--no-default-browser-check',
      '--disable-background-networking', '--disable-sync', '--disable-extensions',
      `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`,
      'about:blank',
    ],
    { env: { ...process.env, LD_LIBRARY_PATH: LD }, stdio: ['ignore', 'ignore', 'ignore'] },
  );

  let ws;
  try {
    const targets = await waitForEndpoint(port);
    const page = targets.find((t) => t.type === 'page');
    if (!page) throw new Error('no page target');
    ws = new WebSocket(page.webSocketDebuggerUrl);
    await new Promise((resolve, reject) => {
      ws.onopen = resolve;
      ws.onerror = reject;
    });

    let seq = 0;
    const pending = new Map();
    ws.onmessage = (ev) => {
      const msg = JSON.parse(ev.data);
      if (msg.id && pending.has(msg.id)) {
        const { resolve, reject } = pending.get(msg.id);
        pending.delete(msg.id);
        if (msg.error) reject(new Error(JSON.stringify(msg.error)));
        else resolve(msg.result);
      }
    };
    const send = (method, params = {}) =>
      new Promise((resolve, reject) => {
        const id = ++seq;
        pending.set(id, { resolve, reject });
        ws.send(JSON.stringify({ id, method, params }));
      });

    await send('Page.enable');
    await send('Emulation.setDeviceMetricsOverride', {
      width: 1024, height: 1024, deviceScaleFactor: 1, mobile: false,
    });
    await send('Page.navigate', {
      url: pathToFileURL(path.join(dir, `render-rev-${key}.html`)).href,
    });

    let loaded = false;
    for (let i = 0; i < 100; i++) {
      const r = await send('Runtime.evaluate', {
        expression:
          'Boolean(document.images[0] && document.images[0].complete && document.images[0].naturalWidth > 0)',
        returnByValue: true,
      });
      if (r.result.value) {
        loaded = true;
        break;
      }
      await sleep(80);
    }
    if (!loaded) throw new Error(`image not loaded for ${key}`);

    await send('Emulation.setDefaultBackgroundColorOverride', {
      color: { r: 0, g: 0, b: 0, a: 0 },
    });
    const shot = await send('Page.captureScreenshot', {
      format: 'png',
      fromSurface: true,
      captureBeyondViewport: false,
      clip: { x: 0, y: 0, width: 1024, height: 1024, scale: 1 },
    });
    const target = path.join(dir, `rev-${key}-1024.png`);
    fs.writeFileSync(target, Buffer.from(shot.data, 'base64'));
    console.log('rendered', target);
  } finally {
    try {
      ws?.close();
    } catch {}
    chrome.kill('SIGTERM');
    await sleep(200);
    try {
      chrome.kill('SIGKILL');
    } catch {}
    try {
      fs.rmSync(profile, { recursive: true, force: true });
    } catch {}
  }
}

await render('01', 9333);
await render('02', 9334);
await render('03', 9335);
