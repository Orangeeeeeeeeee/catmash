import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const dir = path.dirname(fileURLToPath(import.meta.url));

const earLeft = 'M 312 368 Q 300 250 338 162 Q 350 140 376 150 Q 398 158 416 180 Q 451 228 490 282 Z';
const earRight = 'M 712 368 Q 724 250 686 162 Q 674 140 648 150 Q 626 158 608 180 Q 573 228 534 282 Z';
const innerLeft = 'M 352 340 Q 348 254 370 192 Q 377 174 390 182 Q 399 187 407 198 Q 432 236 454 276 Q 403 294 352 340 Z';
const innerRight = 'M 672 340 Q 676 254 654 192 Q 647 174 634 182 Q 625 187 617 198 Q 592 236 570 276 Q 621 294 672 340 Z';

const options = {
  '01': {
    file: 'flat-01.svg',
    key: '01',
    name: '夜色橘猫',
    tagline: '深蓝底 · 橘猫剪影',
    lead: '像 Clash 一样只用剪影说话，但换上 CatMash 的橘色、项圈铃铛和额头 M 纹。',
    rec: true,
    tile: '#1F2B4D',
    cat: '#FFA24C',
    detail: '#FFF4E4',
    earInner: '#FFD0A4',
    mark: '#FFD0A4',
    collar: '#FFF4E4',
    bell: '#FFD166',
    bellDetail: '#1F2B4D',
    palette: [
      ['深夜蓝', '#1F2B4D'],
      ['橘猫橘', '#FFA24C'],
      ['奶油白', '#FFF4E4'],
      ['蜜桃耳', '#FFD0A4'],
      ['铃铛黄', '#FFD166'],
    ],
  },
  '02': {
    file: 'flat-02.svg',
    key: '02',
    name: '奶油夜猫',
    tagline: '奶油底 · 深夜蓝猫',
    lead: '把 CatMash 的浅色界面直接穿在猫身上，橘色项圈和 M 纹负责点亮。',
    rec: false,
    tile: '#FFF6EA',
    cat: '#1F2B4D',
    detail: '#FFF6EA',
    earInner: '#FF9E65',
    mark: '#FF9E65',
    collar: '#FF9E52',
    bell: '#FFD166',
    bellDetail: '#1F2B4D',
    palette: [
      ['奶油白', '#FFF6EA'],
      ['深夜蓝', '#1F2B4D'],
      ['橘子橙', '#FF9E52'],
      ['蜜桃橙', '#FF9E65'],
      ['铃铛黄', '#FFD166'],
    ],
  },
};

function flatIconSvg(p) {
  return `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">
  <title>CatMash ${p.name} flat icon</title>
  <defs>
    <clipPath id="tile"><rect width="1024" height="1024" rx="228" ry="228"/></clipPath>
  </defs>
  <g clip-path="url(#tile)">
    <rect width="1024" height="1024" fill="${p.tile}"/>

    <!-- tail -->
    <path d="M 654 856 C 788 916 886 820 858 704 C 844 642 800 618 772 654"
      fill="none" stroke="${p.cat}" stroke-width="82" stroke-linecap="round"/>

    <!-- body -->
    <path d="M 384 606 C 348 680 326 778 340 846 C 354 900 414 922 512 922
             C 610 922 670 900 684 846 C 698 778 676 680 640 606 Z" fill="${p.cat}"/>

    <!-- head with ears -->
    <path d="${earLeft}" fill="${p.cat}"/>
    <path d="${earRight}" fill="${p.cat}"/>
    <ellipse cx="512" cy="450" rx="212" ry="190" fill="${p.cat}"/>

    <!-- inner ears -->
    <path d="${innerLeft}" fill="${p.earInner}"/>
    <path d="${innerRight}" fill="${p.earInner}"/>

    <!-- flat forehead M -->
    <g fill="none" stroke="${p.mark}" stroke-width="22" stroke-linecap="round">
      <path d="M 512 328 L 512 398"/>
      <path d="M 472 332 L 450 398"/>
      <path d="M 552 332 L 574 398"/>
    </g>

    <!-- collar and bell -->
    <path d="M 374 634 Q 512 704 650 634" fill="none" stroke="${p.collar}"
      stroke-width="28" stroke-linecap="round"/>
    <circle cx="512" cy="692" r="33" fill="${p.bell}"/>
    <path d="M 500 678 Q 512 670 524 678" fill="none" stroke="${p.bellDetail}"
      stroke-width="6" stroke-linecap="round"/>
    <circle cx="512" cy="707" r="7" fill="${p.bellDetail}"/>

    <!-- face -->
    <circle cx="424" cy="448" r="29" fill="${p.detail}"/>
    <circle cx="600" cy="448" r="29" fill="${p.detail}"/>
    <path d="M 486 500 Q 499 523 512 506 Q 525 523 538 500" fill="none"
      stroke="${p.detail}" stroke-width="11" stroke-linecap="round" stroke-linejoin="round"/>
  </g>
</svg>
`;
}

function previewHtml() {
  const cards = Object.values(options)
    .map((p) => {
      const swatches = p.palette
        .map(
          ([label, color]) =>
            `<span class="swatch" title="${label} ${color}" style="background:${color}"></span>`,
        )
        .join('');
      const sizes = [104, 72, 48]
        .map(
          (s) => `<div class="size-item">
            <img src="./${p.file}" width="${s}" height="${s}" alt="">
            <span>${s}</span>
          </div>`,
        )
        .join('');
      return `<article class="card card-${p.key}">
        <div class="card-top">
          <span class="pill pill-${p.key}">Flat ${p.key}</span>
          ${p.rec ? '<span class="pill pill-rec">推荐</span>' : '<span class="pill pill-alt">备选</span>'}
        </div>
        <h2>${p.name}</h2>
        <p class="tagline">${p.tagline}</p>
        <p class="lead">${p.lead}</p>
        <div class="icon-stage">
          <img src="./${p.file}" width="430" height="430" alt="${p.name} 图标">
        </div>
        <div class="app-name">CatMash</div>
        <div class="size-row" aria-label="小尺寸图标预览">
          ${sizes}
        </div>
        <div class="swatch-row">
          <span class="swatch-title">图标取色</span>
          ${swatches}
        </div>
      </article>`;
    })
    .join('\n');

  return `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <title>CatMash Flat Icon Concepts</title>
  <style>
    * { box-sizing: border-box; }
    html, body { margin: 0; padding: 0; width: 1600px; height: 1220px; overflow: hidden; }
    body {
      font-family: "DejaVu Sans", "Droid Sans Fallback", sans-serif;
      color: #1F2B4D;
      background: #F8F3EB;
    }
    .sheet { width: 1600px; height: 1220px; padding: 50px 64px 30px; position: relative; overflow: hidden; }
    .sheet::before, .sheet::after { content: ""; position: absolute; border-radius: 50%; pointer-events: none; z-index: -1; }
    .sheet::before { width: 290px; height: 290px; left: -120px; top: -120px; background: #E8F0FA; }
    .sheet::after { width: 340px; height: 340px; right: -160px; bottom: -120px; background: #FFE8D9; }
    .kicker {
      font-size: 14px; font-weight: 700; letter-spacing: .18em; color: #7A6A5E;
      text-transform: uppercase; display: inline-flex; align-items: center; gap: 10px;
    }
    .kicker-dot { width: 10px; height: 10px; border-radius: 50%; background: #FF9E52; }
    h1 {
      margin: 10px 0 0; font-size: 62px; line-height: 1.05; letter-spacing: -1.2px;
      font-weight: 800; color: #1F2B4D;
    }
    h1 span { color: #FF9E52; }
    .header-copy {
      margin: 9px 0 0; max-width: 1270px; font-size: 19px; line-height: 1.5;
      color: #6E635B;
    }
    .cards { display: flex; gap: 36px; margin-top: 28px; align-items: stretch; }
    .card {
      flex: 1; min-width: 0; position: relative; overflow: hidden;
      padding: 26px 32px 26px; border-radius: 36px; border: 2px solid transparent;
    }
    .card-01 { background: #E9F1FC; border-color: #D2E2F7; }
    .card-02 { background: #FFE9D8; border-color: #F0CFB4; }
    .card-top { display: flex; align-items: center; gap: 10px; }
    .pill {
      display: inline-flex; align-items: center; height: 29px; padding: 0 13px;
      border-radius: 999px; font-size: 12px; font-weight: 700; letter-spacing: .07em;
    }
    .pill-01 { background: #1F2B4D; color: #FFF4E4; }
    .pill-02 { background: #FF9E52; color: #FFF6EA; }
    .pill-rec { background: #FFD166; color: #3B2A16; }
    .pill-alt { background: #EADFD2; color: #7B6758; }
    .card h2 { margin: 12px 0 0; font-size: 37px; line-height: 1.1; letter-spacing: -.2px; font-weight: 800; }
    .tagline { margin: 5px 0 0; font-size: 15px; font-weight: 700; color: #FF8F3F; letter-spacing: .01em; }
    .lead { margin: 7px 0 0; min-height: 50px; max-width: 560px; font-size: 16px; line-height: 1.5; color: #6E635B; }
    .icon-stage { display: flex; justify-content: center; align-items: center; height: 430px; margin-top: 12px; }
    .icon-stage img { display: block; width: 430px; height: 430px; border-radius: 22.5%; }
    .app-name { text-align: center; margin-top: 3px; font-size: 25px; font-weight: 800; letter-spacing: .2px; color: #1F2B4D; }
    .size-row { display: flex; justify-content: center; align-items: flex-end; gap: 27px; margin-top: 5px; }
    .size-item { display: flex; flex-direction: column; align-items: center; gap: 3px; }
    .size-item img { display: block; border-radius: 22.5%; }
    .size-item span { font-size: 12px; color: #8E7B6C; letter-spacing: .05em; }
    .swatch-row { display: flex; justify-content: center; align-items: center; gap: 11px; margin-top: 15px; }
    .swatch-title { font-size: 12px; font-weight: 700; letter-spacing: .1em; color: #8E7B6C; margin-right: 3px; }
    .swatch { width: 24px; height: 24px; border-radius: 50%; box-shadow: inset 0 0 0 2px rgba(255,255,255,.65); }
    .footer-note {
      position: absolute; left: 0; right: 0; bottom: 22px; text-align: center;
      font-size: 14px; color: #8E7B6C; letter-spacing: .01em;
    }
  </style>
</head>
<body>
  <div class="sheet">
    <div class="kicker"><span class="kicker-dot"></span> CatMash · Flat Icon</div>
    <h1>CatMash <span>扁平图标</span></h1>
    <p class="header-copy">参考 Clash 的小猫剪影语言，但保留 CatMash 自己的圆润坐姿、项圈铃铛、右侧翘尾和额头 M 纹。</p>
    <div class="cards">
      ${cards}
    </div>
    <div class="footer-note">纯色扁平稿，无渐变、无阴影；先看方向，确认后再按 Android 自适应图标规范分层导出。</div>
  </div>
</body>
</html>`;
}

for (const key of Object.keys(options)) {
  const p = options[key];
  fs.writeFileSync(path.join(dir, p.file), flatIconSvg(p));
  fs.writeFileSync(
    path.join(dir, `render-flat-${key}.html`),
    `<!doctype html><html><head><meta charset="utf-8"><style>
      html, body { margin: 0; padding: 0; width: 1024px; height: 1024px; background: transparent; overflow: hidden; }
      img { display: block; width: 1024px; height: 1024px; }
    </style></head><body><img src="./${p.file}" width="1024" height="1024" alt=""></body></html>`,
  );
}

fs.writeFileSync(path.join(dir, 'preview-flat.html'), previewHtml());
console.log('Wrote flat icons and preview-flat.html');
