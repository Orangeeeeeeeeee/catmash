import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const dir = path.dirname(fileURLToPath(import.meta.url));

const leftEar = 'M 318 392 Q 276 290 292 190 Q 300 165 322 176 Q 390 220 470 300 Q 392 302 332 360 Z';
const rightEar = 'M 706 392 Q 748 290 732 190 Q 724 165 702 176 Q 634 220 554 300 Q 632 302 692 360 Z';
const innerLeft = 'M 340 366 Q 308 288 319 222 Q 326 203 342 212 Q 388 248 436 300 Q 380 310 340 366 Z';
const innerRight = 'M 684 366 Q 716 288 705 222 Q 698 203 682 212 Q 636 248 588 300 Q 644 310 684 366 Z';

const options = {
  a: {
    key: 'A',
    file: 'icon-a.svg',
    name: '晴空橘猫',
    lead: '橘猫、晴空蓝与奶油色小铃铛，明亮、好认，适合做主图标。',
    rec: true,
    bg: ['#8AD9FF', '#4AA5F2', '#2E74D8'],
    glow: '0.36',
    decoLight: '#FFFFFF',
    decoLightOp: '0.10',
    decoDark: '#0B3D7A',
    decoDarkOp: '0.10',
    orbit: '#FFFFFF',
    orbitOpacity: '0.42',
    star: '#FFFFFF',
    fur: '#F6A85B',
    stripe: '#E3873A',
    stripeOpacity: '0.88',
    earInner: '#FFB8C8',
    muzzle: '#FFF4E4',
    eye: '#26314B',
    goldEyes: false,
    pupil: '#1B2336',
    nose: '#F17392',
    mouth: '#63372E',
    tongue: '#FF8CA3',
    blush: '#FF7F9F',
    blushOpacity: '0.48',
    collar: '#2B6FD8',
    collarDark: '#184B9E',
    bell: '#FFD166',
    bellDark: '#D99C2B',
    whisker: '#FFF4E4',
    whiskerOpacity: '0.92',
    tail: '#F6A85B',
    shadow: '#062A55',
    shadowOpacity: '0.32',
    palette: [
      ['天空蓝', '#4AA5F2'],
      ['奶油橘', '#F6A85B'],
      ['奶油白', '#FFF4E4'],
      ['莓果粉', '#F17392'],
      ['铃铛黄', '#FFD166'],
      ['深夜蓝', '#184B9E'],
    ],
  },
  b: {
    key: 'B',
    file: 'icon-b.svg',
    name: '蜜桃煤球',
    lead: '蜜桃粉背景配深夜蓝猫，金色眼睛，个性更强、更俏皮。',
    rec: false,
    bg: ['#FFEAD8', '#FFC19F', '#FF9F7A'],
    glow: '0.34',
    decoLight: '#FFFFFF',
    decoLightOp: '0.16',
    decoDark: '#A34725',
    decoDarkOp: '0.10',
    orbit: '#FFFFFF',
    orbitOpacity: '0.58',
    star: '#FFFFFF',
    fur: '#283552',
    stripe: '#40517C',
    stripeOpacity: '0.92',
    earInner: '#FF9FB7',
    muzzle: '#FFF1DC',
    eye: '#FFD166',
    goldEyes: true,
    pupil: '#1C2236',
    nose: '#FF8EA4',
    mouth: '#3C222B',
    tongue: '#FF9DB2',
    blush: '#FF8FA6',
    blushOpacity: '0.36',
    collar: '#2B7A8C',
    collarDark: '#1C5362',
    bell: '#FFE08A',
    bellDark: '#C58F27',
    whisker: '#FFF3E2',
    whiskerOpacity: '0.92',
    tail: '#283552',
    shadow: '#542A18',
    shadowOpacity: '0.30',
    palette: [
      ['蜜桃粉', '#FFB48E'],
      ['煤球蓝', '#283552'],
      ['奶油白', '#FFF1DC'],
      ['莓果粉', '#FF8FA6'],
      ['铃铛黄', '#FFD166'],
      ['湖水青', '#2B7A8C'],
    ],
  },
};

function sparkle(x, y, scale, opacity, color) {
  return `<g transform="translate(${x} ${y}) scale(${scale})" opacity="${opacity}">
    <path d="M0 -12 C2 -4 4 -2 12 0 C4 2 2 4 0 12 C-2 4 -4 2 -12 0 C-4 -2 -2 -4 0 -12 Z" fill="${color}"/>
  </g>`;
}

function dot(x, y, r, opacity, color) {
  return `<circle cx="${x}" cy="${y}" r="${r}" fill="${color}" opacity="${opacity}"/>`;
}

function eyes(p) {
  const eyeFill = p.goldEyes ? p.eye : p.eye;
  const pupil = p.goldEyes
    ? `<ellipse cx="CX" cy="520" rx="19" ry="51" fill="${p.pupil}" opacity="0.94"/>`
    : '';
  const oneEye = (cx) => {
    const withCx = (s) => s.replaceAll('CX', String(cx));
    return `
      <ellipse cx="${cx}" cy="520" rx="54" ry="68" fill="${eyeFill}"/>
      ${withCx(pupil)}
      <circle cx="${cx - 17}" cy="496" r="17" fill="#FFFFFF" opacity="0.95"/>
      <circle cx="${cx + 17}" cy="544" r="8" fill="#FFFFFF" opacity="0.90"/>
    `;
  };
  return `${oneEye(410)}\n${oneEye(614)}`;
}

function iconSvg(p) {
  const sparkles = [
    [180, 272, 1.02, 0.92],
    [812, 270, 0.82, 0.80],
    [858, 154, 0.52, 0.68],
    [132, 512, 0.55, 0.62],
    [850, 548, 0.72, 0.62],
  ]
    .map(([x, y, s, o]) => sparkle(x, y, s, o * Number(p.orbitOpacity) + 0.15, p.star))
    .join('\n');

  const dots = [
    [248, 148, 8, 0.62],
    [782, 414, 6, 0.55],
    [148, 668, 7, 0.58],
    [902, 650, 7, 0.58],
  ]
    .map(([x, y, r, o]) => dot(x, y, r, Math.min(1, o), p.star))
    .join('\n');

  const swatches = p.palette
    .map(
      ([label, color]) =>
        `<span class="swatch" title="${label} ${color}" style="background:${color}"></span>`,
    )
    .join('');

  return `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">
  <title>CatMash icon concept ${p.key}</title>
  <defs>
    <linearGradient id="bg" x1="0.12" y1="0.06" x2="0.88" y2="0.96">
      <stop offset="0" stop-color="${p.bg[0]}"/>
      <stop offset="0.55" stop-color="${p.bg[1]}"/>
      <stop offset="1" stop-color="${p.bg[2]}"/>
    </linearGradient>
    <radialGradient id="glow" cx="0.32" cy="0.22" r="0.72">
      <stop offset="0" stop-color="#FFFFFF" stop-opacity="${p.glow}"/>
      <stop offset="0.55" stop-color="#FFFFFF" stop-opacity="0.10"/>
      <stop offset="1" stop-color="#FFFFFF" stop-opacity="0"/>
    </radialGradient>
    <linearGradient id="topGloss" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0" stop-color="#FFFFFF" stop-opacity="0.18"/>
      <stop offset="1" stop-color="#FFFFFF" stop-opacity="0"/>
    </linearGradient>
    <filter id="catShadow" x="-25%" y="-25%" width="150%" height="150%">
      <feDropShadow dx="0" dy="22" stdDeviation="24" flood-color="${p.shadow}" flood-opacity="${p.shadowOpacity}"/>
    </filter>
    <filter id="soft" x="-60%" y="-60%" width="220%" height="220%">
      <feGaussianBlur stdDeviation="10"/>
    </filter>
    <clipPath id="card">
      <rect width="1024" height="1024" rx="228" ry="228"/>
    </clipPath>
    <clipPath id="headClip">
      <ellipse cx="512" cy="535" rx="260" ry="230"/>
      <path d="${leftEar}"/>
      <path d="${rightEar}"/>
    </clipPath>
  </defs>

  <g clip-path="url(#card)">
    <rect width="1024" height="1024" fill="url(#bg)"/>
    <circle cx="290" cy="230" r="520" fill="url(#glow)"/>
    <circle cx="848" cy="190" r="236" fill="${p.decoLight}" opacity="${p.decoLightOp}"/>
    <circle cx="142" cy="862" r="286" fill="${p.decoDark}" opacity="${p.decoDarkOp}"/>
    <circle cx="900" cy="770" r="110" fill="${p.decoDark}" opacity="${Number(p.decoDarkOp) * 0.7}"/>
    <rect width="1024" height="430" fill="url(#topGloss)"/>
    <path d="M 86 318 C 235 148 394 104 512 104 C 630 104 789 148 938 318"
      fill="none" stroke="${p.orbit}" stroke-width="9" stroke-linecap="round"
      stroke-dasharray="0.1 34" opacity="${p.orbitOpacity}"/>
    ${dots}
    ${sparkles}

    <g filter="url(#catShadow)">
      <!-- tail -->
      <path d="M 662 890 C 758 934 874 876 862 780 C 854 725 822 698 796 706"
        fill="none" stroke="${p.tail}" stroke-width="80" stroke-linecap="round"/>

      <!-- body -->
      <ellipse cx="512" cy="850" rx="204" ry="150" fill="${p.fur}"/>
      <ellipse cx="512" cy="886" rx="132" ry="114" fill="${p.muzzle}"/>

      <!-- paws -->
      <ellipse cx="430" cy="928" rx="53" ry="35" fill="${p.muzzle}"/>
      <ellipse cx="594" cy="928" rx="53" ry="35" fill="${p.muzzle}"/>
      <g fill="none" stroke="${p.mouth}" stroke-width="6" stroke-linecap="round" opacity="0.28">
        <path d="M 414 922 V 944"/>
        <path d="M 430 920 V 947"/>
        <path d="M 446 922 V 944"/>
        <path d="M 578 922 V 944"/>
        <path d="M 594 920 V 947"/>
        <path d="M 610 922 V 944"/>
      </g>

      <!-- collar -->
      <path d="M 326 770 Q 512 846 698 770" fill="none" stroke="${p.collarDark}"
        stroke-width="54" stroke-linecap="round"/>
      <path d="M 326 770 Q 512 846 698 770" fill="none" stroke="${p.collar}"
        stroke-width="40" stroke-linecap="round"/>
      <circle cx="512" cy="826" r="29" fill="${p.bell}" stroke="${p.bellDark}" stroke-width="5"/>
      <path d="M 497 815 Q 512 805 527 815" fill="none" stroke="${p.bellDark}"
        stroke-width="4" stroke-linecap="round" opacity="0.65"/>
      <circle cx="502" cy="817" r="6" fill="#FFFFFF" opacity="0.55"/>

      <!-- head base -->
      <path d="${leftEar}" fill="${p.fur}"/>
      <path d="${rightEar}" fill="${p.fur}"/>
      <ellipse cx="512" cy="535" rx="260" ry="230" fill="${p.fur}"/>

      <!-- tabby stripes (clipped to head; stays off ears) -->
      <g clip-path="url(#headClip)" fill="none" stroke="${p.stripe}"
        stroke-width="28" stroke-linecap="round" opacity="${p.stripeOpacity}">
        <path d="M 512 330 L 512 410"/>
        <path d="M 466 334 L 438 410"/>
        <path d="M 558 334 L 586 410"/>
      </g>

      <!-- inner ears -->
      <path d="${innerLeft}" fill="${p.earInner}"/>
      <path d="${innerRight}" fill="${p.earInner}"/>

      <!-- muzzle and blush -->
      <ellipse cx="512" cy="652" rx="154" ry="106" fill="${p.muzzle}"/>
      <g filter="url(#soft)">
        <ellipse cx="303" cy="660" rx="45" ry="27" fill="${p.blush}" opacity="${p.blushOpacity}"/>
        <ellipse cx="721" cy="660" rx="45" ry="27" fill="${p.blush}" opacity="${p.blushOpacity}"/>
      </g>

      <!-- eyes -->
      ${eyes(p)}

      <!-- nose, tongue, mouth -->
      <path d="M 484 612 Q 512 598 540 612 Q 540 630 512 644 Q 484 630 484 612 Z" fill="${p.nose}"/>
      <ellipse cx="512" cy="672" rx="14" ry="9" fill="${p.tongue}" opacity="0.95"/>
      <g fill="none" stroke="${p.mouth}" stroke-width="8" stroke-linecap="round">
        <path d="M 512 644 L 512 660"/>
        <path d="M 512 660 Q 494 682 468 664"/>
        <path d="M 512 660 Q 530 682 556 664"/>
      </g>
      <ellipse cx="503" cy="607" rx="7" ry="4" fill="#FFFFFF" opacity="0.42"/>

      <!-- whiskers -->
      <g fill="none" stroke="${p.whisker}" stroke-width="9" stroke-linecap="round"
        opacity="${p.whiskerOpacity}">
        <path d="M 292 640 Q 225 622 168 610"/>
        <path d="M 290 680 Q 220 680 160 684"/>
        <path d="M 296 716 Q 232 735 178 760"/>
        <path d="M 732 640 Q 799 622 856 610"/>
        <path d="M 734 680 Q 804 680 864 684"/>
        <path d="M 728 716 Q 792 735 846 760"/>
      </g>
    </g>
  </g>
</svg>
`;
}

function previewHtml() {
  const cards = ['a', 'b']
    .map((key) => {
      const p = options[key];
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
      return `<article class="card card-${key}">
        <div class="card-top">
          <span class="pill pill-${key}">方案 ${p.key}</span>
          ${p.rec ? '<span class="pill pill-rec">推荐</span>' : '<span class="pill pill-alt">备选</span>'}
        </div>
        <h2>${p.name}</h2>
        <p class="lead">${p.lead}</p>
        <div class="icon-stage">
          <img src="./${p.file}" width="430" height="430" alt="${p.name} 图标">
        </div>
        <div class="app-name">CatMash</div>
        <div class="size-row" aria-label="小尺寸图标预览">
          ${sizes}
        </div>
        <div class="swatch-row">
          <span class="swatch-title">UI 取色倾向</span>
          ${swatches}
        </div>
      </article>`;
    })
    .join('\n');

  return `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=1600, initial-scale=1">
  <title>CatMash Icon Concepts</title>
  <style>
    * { box-sizing: border-box; }
    html, body { margin: 0; padding: 0; width: 1600px; height: 1240px; overflow: hidden; }
    body {
      font-family: "DejaVu Sans", "Droid Sans Fallback", sans-serif;
      color: #3B2B24;
      background:
        radial-gradient(circle at 9% 5%, rgba(116, 181, 255, .36), transparent 34%),
        radial-gradient(circle at 93% 9%, rgba(255, 169, 130, .32), transparent 31%),
        linear-gradient(180deg, #FFF9F1 0%, #FBF3EA 100%);
    }
    .sheet {
      width: 1600px; height: 1240px; padding: 50px 70px 34px;
      position: relative; overflow: hidden;
    }
    .sheet::before, .sheet::after {
      content: ""; position: absolute; border-radius: 50%; pointer-events: none;
    }
    .sheet::before {
      width: 330px; height: 330px; right: -150px; top: 410px;
      background: radial-gradient(circle, rgba(255, 166, 128, .18), transparent 70%);
    }
    .sheet::after {
      width: 380px; height: 380px; left: -190px; bottom: 70px;
      background: radial-gradient(circle, rgba(92, 158, 239, .16), transparent 70%);
    }
    .eyebrow {
      display: inline-flex; align-items: center; gap: 10px;
      font-size: 14px; font-weight: 700; letter-spacing: .18em;
      color: #8C6E58; text-transform: uppercase;
    }
    .eyebrow-dot {
      width: 10px; height: 10px; border-radius: 50%;
      background: linear-gradient(135deg, #4AA5F2, #FFA06F);
      box-shadow: 0 0 0 5px rgba(255, 255, 255, .7);
    }
    h1 {
      margin: 12px 0 8px;
      font-size: 58px; line-height: 1.04; letter-spacing: -1.2px;
      color: #30231E; font-weight: 800;
    }
    h1 .thin { color: #B07048; }
    .header-copy {
      margin: 0; max-width: 1220px;
      font-size: 19px; line-height: 1.55; color: #7B6658;
    }
    .cards {
      display: flex; gap: 44px; margin-top: 28px;
      align-items: stretch;
    }
    .card {
      position: relative; flex: 1; min-width: 0;
      padding: 28px 36px 32px; border-radius: 40px;
      background: linear-gradient(165deg, rgba(255,255,255,.96), rgba(252,249,245,.83));
      border: 1px solid rgba(255, 255, 255, .9);
      box-shadow: 0 28px 64px rgba(87, 56, 34, .12), inset 0 1px 0 rgba(255,255,255,.9);
      overflow: hidden;
    }
    .card-a { background: linear-gradient(165deg, rgba(255,255,255,.97), rgba(240, 248, 255, .86)); }
    .card-b { background: linear-gradient(165deg, rgba(255,255,255,.97), rgba(255, 245, 237, .86)); }
    .card::after {
      content: ""; position: absolute; width: 280px; height: 280px;
      right: -130px; top: -150px; border-radius: 50%; pointer-events: none;
    }
    .card-a::after { background: radial-gradient(circle, rgba(78, 161, 244, .20), transparent 68%); }
    .card-b::after { background: radial-gradient(circle, rgba(255, 149, 111, .22), transparent 68%); }
    .card-top { display: flex; align-items: center; gap: 10px; }
    .pill {
      display: inline-flex; align-items: center; height: 30px; padding: 0 14px;
      border-radius: 999px; font-size: 13px; font-weight: 700; letter-spacing: .06em;
    }
    .pill-a { background: #E9F4FF; color: #2069B7; }
    .pill-b { background: #FFEDE3; color: #B65A35; }
    .pill-rec { background: #FFE7C7; color: #A6621E; }
    .pill-alt { background: #F1ECE7; color: #887262; }
    .card h2 {
      margin: 14px 0 5px; font-size: 38px; line-height: 1.15; letter-spacing: -.2px;
      font-weight: 800; color: #32241E;
    }
    .lead {
      margin: 0; min-height: 52px; max-width: 520px;
      font-size: 17px; line-height: 1.5; color: #806B5D;
    }
    .icon-stage {
      display: flex; justify-content: center; align-items: center;
      margin-top: 14px; height: 430px;
    }
    .icon-stage img {
      display: block; width: 430px; height: 430px;
      border-radius: 22.5%;
      filter: drop-shadow(0 24px 24px rgba(61, 36, 21, .20));
    }
    .app-name {
      text-align: center; margin-top: 7px;
      font-size: 25px; font-weight: 800; letter-spacing: .2px; color: #34251F;
    }
    .size-row {
      display: flex; justify-content: center; align-items: flex-end; gap: 30px;
      margin-top: 8px;
    }
    .size-item { display: flex; flex-direction: column; align-items: center; gap: 4px; }
    .size-item img { display: block; border-radius: 22.5%; filter: drop-shadow(0 7px 8px rgba(61,36,21,.16)); }
    .size-item span { font-size: 12px; color: #A28D7E; letter-spacing: .06em; }
    .swatch-row {
      display: flex; justify-content: center; align-items: center; gap: 11px;
      margin-top: 20px;
    }
    .swatch-title {
      font-size: 12px; letter-spacing: .1em; color: #A28D7E;
      font-weight: 700; margin-right: 4px;
    }
    .swatch {
      width: 27px; height: 27px; border-radius: 50%;
      box-shadow: inset 0 0 0 2px rgba(255,255,255,.76), 0 4px 8px rgba(65,41,27,.10);
    }
    .footer-note {
      position: absolute; left: 0; right: 0; bottom: 24px; text-align: center;
      font-size: 14px; color: #A28D7E; letter-spacing: .02em;
    }
  </style>
</head>
<body>
  <div class="sheet">
    <div class="eyebrow"><span class="eyebrow-dot"></span> CatMash · APP ICON</div>
    <h1>CatMash <span class="thin">图标提案</span></h1>
    <p class="header-copy">两个方向先看感觉：一只更清爽的橘猫，一只更俏皮的双色猫。确认后我会换成正式 Android 图标，并把多级页面统一成这套猫系 UI。</p>
    <div class="cards">
      ${cards}
    </div>
    <div class="footer-note">图标为圆角矩形预览，已留出小尺寸安全区；确认方向后再做自适应图标分层。</div>
  </div>
</body>
</html>
`;
}

for (const key of ['a', 'b']) {
  const p = options[key];
  fs.writeFileSync(path.join(dir, p.file), iconSvg(p));
}

fs.writeFileSync(path.join(dir, 'preview.html'), previewHtml());

// Standalone transparent-background render pages for Chromium screenshots.
for (const key of ['a', 'b']) {
  const p = options[key];
  fs.writeFileSync(
    path.join(dir, `render-${key}.html`),
    `<!doctype html><html><head><meta charset="utf-8"><style>
      html, body { margin: 0; padding: 0; width: 1024px; height: 1024px; background: transparent; overflow: hidden; }
      img { display: block; width: 1024px; height: 1024px; }
    </style></head><body><img src="./${p.file}" width="1024" height="1024" alt=""></body></html>`,
  );
}

console.log('Wrote', path.join(dir, 'icon-a.svg'), path.join(dir, 'icon-b.svg'), path.join(dir, 'preview.html'));
