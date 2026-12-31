import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const dir = path.dirname(fileURLToPath(import.meta.url));

const leftEar = 'M 347 334 Q 322 250 344 164 Q 355 140 379 151 Q 401 160 418 182 Q 454 230 490 280 Z';
const rightEar = 'M 686 354 Q 708 250 680 164 Q 669 140 645 151 Q 623 160 606 182 Q 570 230 534 280 Z';
const innerLeft = 'M 366 320 Q 362 262 377 210 Q 381 198 392 203 Q 401 208 408 219 Q 424 243 439 266 Q 405 286 366 320 Z';
const innerRight = 'M 658 320 Q 662 262 647 210 Q 643 198 632 203 Q 623 208 616 219 Q 600 243 585 266 Q 619 286 658 320 Z';
const patch = 'M 320 390 C 318 342 350 300 402 292 C 440 286 468 303 474 336 C 478 364 466 396 458 430 C 454 446 452 462 446 480 C 440 500 430 516 414 532 L 410 554 L 396 530 L 380 548 L 368 522 C 344 520 322 504 310 480 C 300 462 298 424 306 400 Z';
const tail = 'M 642 850 C 740 906 818 842 806 742 C 798 686 766 664 740 682';
const body = 'M 384 606 C 350 674 326 766 336 836 C 342 884 372 912 420 922 C 450 928 474 922 512 922 C 550 922 574 928 604 922 C 652 912 682 884 688 836 C 698 766 674 674 640 606 Z';
const bodyFat = 'M 384 606 C 340 678 306 770 318 838 C 326 886 360 914 410 924 C 444 930 474 924 512 924 C 550 924 580 930 614 924 C 664 914 698 886 706 838 C 718 770 684 678 640 606 Z';

const variants = {
  a: {
    file: 'final-a.svg', label: 'FA · 胖橘猫（推荐）', note: '无白斑、无举爪；身体加宽，保留奶油项圈与双内耳',
    patch: false, bothInnerEars: true, innerLeft: '#FFF4E4', innerRight: '#FFF4E4', fat: true,
  },
  b: {
    file: 'final-b.svg', label: 'FB · 橘猫标准体型（对照）', note: '同样无白斑、无举爪；保留原体型供对比',
    patch: false, bothInnerEars: true, innerLeft: '#FFF4E4', innerRight: '#FFF4E4', fat: false,
  },
};

const palette = {
  tile: '#1F2B4D',
  cat: '#F68B30',
  detail: '#1F2B4D',
  patch: '#FFF4E4',
  collar: '#FFF4E4',
  earLeft: '#FFF4E4',
  earRight: '#F68B30',
};

function svg(v) {
  return `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">
  <title>${v.label}</title>
  <defs>
    <clipPath id="tile"><rect width="1024" height="1024" rx="228" ry="228"/></clipPath>
    <clipPath id="faceClip"><ellipse cx="512" cy="450" rx="212" ry="190"/></clipPath>
  </defs>
  <g clip-path="url(#tile)">
    <rect width="1024" height="1024" fill="${palette.tile}"/>
    <g transform="translate(-42 0)">
      <!-- tail -->
      <path d="${tail}" fill="none" stroke="${palette.cat}" stroke-width="86" stroke-linecap="round"/>
      <!-- body -->
      <path d="${v.fat ? bodyFat : body}" fill="${palette.cat}"/>
      <ellipse cx="438" cy="920" rx="62" ry="36" fill="${palette.cat}"/>
      <ellipse cx="586" cy="920" rx="62" ry="36" fill="${palette.cat}"/>
      <!-- ears + head -->
      <path d="${leftEar}" fill="${v.patch ? palette.earLeft : palette.cat}"/>
      <path d="${rightEar}" fill="${palette.earRight}"/>
      <ellipse cx="512" cy="450" rx="212" ry="190" fill="${palette.cat}"/>
      ${v.patch ? `<path d="${patch}" fill="${palette.patch}" clip-path="url(#faceClip)"/>` : ''}
      ${v.innerLeft ? `<path d="${innerLeft}" fill="${v.innerLeft}"/>` : ''}
      <path d="${innerRight}" fill="${v.innerRight}"/>
      <!-- collar -->
      <path d="M 374 640 Q 512 712 650 640" fill="none" stroke="${palette.collar}" stroke-width="60" stroke-linecap="round"/>
      <!-- face -->
      <circle cx="414" cy="448" r="32" fill="${palette.detail}"/>
      <circle cx="610" cy="448" r="32" fill="${palette.detail}"/>
      <path d="M 486 502 Q 499 525 512 508 Q 525 525 538 502" fill="none" stroke="${palette.detail}" stroke-width="28" stroke-linecap="round" stroke-linejoin="round"/>
    </g>
  </g>
</svg>
`;
}

for (const [key, v] of Object.entries(variants)) {
  fs.writeFileSync(path.join(dir, v.file), svg(v));
  fs.writeFileSync(
    path.join(dir, `render-final-${key}.html`),
    `<!doctype html><html><head><meta charset="utf-8"><style>
      html, body { margin: 0; padding: 0; width: 1024px; height: 1024px; background: transparent; overflow: hidden; }
      img { display: block; width: 1024px; height: 1024px; }
    </style></head><body><img src="./${v.file}" width="1024" height="1024" alt=""></body></html>`,
  );
}

const cards = Object.values(variants).map((v) => `
  <article class="card">
    <div class="name">${v.label}</div>
    <p>${v.note}</p>
    <div class="hero"><img src="./${v.file}" width="420" height="420" alt=""></div>
    <div class="small">
      <img src="./${v.file}" width="104" height="104" alt="">
      <img src="./${v.file}" width="72" height="72" alt="">
      <img src="./${v.file}" width="48" height="48" alt="">
    </div>
  </article>`).join('');

fs.writeFileSync(
  path.join(dir, 'final-preview.html'),
  `<!doctype html><html><head><meta charset="utf-8"><style>
    * { box-sizing: border-box; }
    html, body { margin: 0; width: 1600px; height: 1000px; overflow: hidden; background: #F8F3EB; color: #1F2B4D; font-family: "DejaVu Sans", "Droid Sans Fallback", sans-serif; }
    .sheet { width: 1600px; height: 1000px; padding: 48px 64px; }
    h1 { margin: 0 0 8px; font-size: 48px; font-weight: 800; letter-spacing: -1px; }
    .sub { margin: 0 0 28px; color: #6E635B; font-size: 18px; }
    .cards { display: flex; gap: 32px; }
    .card { flex: 1; background: #fff; border: 2px solid #E4E9F2; border-radius: 30px; padding: 24px 24px 22px; }
    .name { font-size: 22px; font-weight: 800; margin-bottom: 6px; }
    .card p { margin: 0; color: #7A6A5E; font-size: 14px; min-height: 42px; }
    .hero { display: flex; justify-content: center; margin: 16px 0 4px; }
    .hero img { border-radius: 22.5%; }
    .small { display: flex; justify-content: center; align-items: flex-end; gap: 22px; }
    .small img { border-radius: 22.5%; }
  </style></head><body><div class="sheet">
    <h1>CatMash 图标 · 无白斑胖橘版</h1>
    <p class="sub">按用户要求去掉举爪与白斑，身体加宽；保留奶油项圈、双内耳与嘴线修订。</p>
    <div class="cards">${cards}</div>
  </div></body></html>`,
);
console.log('Wrote final icon candidates');
