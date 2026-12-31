import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const dir = path.dirname(fileURLToPath(import.meta.url));

const leftEar = 'M 338 354 Q 316 250 344 164 Q 355 140 379 151 Q 401 160 418 182 Q 454 230 490 280 Z';
const rightEar = 'M 686 354 Q 708 250 680 164 Q 669 140 645 151 Q 623 160 606 182 Q 570 230 534 280 Z';
const innerLeft = 'M 366 320 Q 362 262 377 210 Q 381 198 392 203 Q 401 208 408 219 Q 424 243 439 266 Q 405 286 366 320 Z';
const innerRight = 'M 658 320 Q 662 262 647 210 Q 643 198 632 203 Q 623 208 616 219 Q 600 243 585 266 Q 619 286 658 320 Z';
const patch = 'M 298 448 C 298 382 330 318 390 288 C 438 264 490 278 522 314 C 550 346 552 400 532 446 C 510 496 464 530 410 536 C 366 540 322 520 304 488 C 299 474 298 460 298 448 Z';
const tail = 'M 642 850 C 740 906 818 842 806 742 C 798 686 766 664 740 682';
const body = 'M 384 606 C 350 674 326 766 336 836 C 342 884 372 912 420 922 C 450 928 474 922 512 922 C 550 922 574 928 604 922 C 652 912 682 884 688 836 C 698 766 674 674 640 606 Z';

const variants = {
  '01': {
    file: 'rev-01.svg', name: 'R1 最小修订', note: '无斑块，奶油项圈，无铃铛',
    tile: '#1F2B4D', cat: '#FF9E4A', detail: '#1F2B4D',
    innerL: '#FFF4E4', innerR: '#FFF4E4',
    leftEarFill: '#FF9E4A', rightEarFill: '#FF9E4A',
    patch: null, collar: '#FFF4E4', bell: null,
  },
  '02': {
    file: 'rev-02.svg', name: 'R2 橘白花猫', note: '左耳+左眼奶油斑块，奶油项圈，无铃铛',
    tile: '#1F2B4D', cat: '#FF9E4A', detail: '#1F2B4D',
    innerL: '#FF9E4A', innerR: '#FFF4E4',
    leftEarFill: '#FFF4E4', rightEarFill: '#FF9E4A',
    patch: '#FFF4E4', collar: '#FFF4E4', bell: null,
  },
  '03': {
    file: 'rev-03.svg', name: 'R3 橘白花猫 · 深蓝项圈', note: '左耳+左眼奶油斑块，深蓝项圈+大黄铃铛',
    tile: '#1F2B4D', cat: '#FF9E4A', detail: '#1F2B4D',
    innerL: '#FF9E4A', innerR: '#FFF4E4',
    leftEarFill: '#FFF4E4', rightEarFill: '#FF9E4A',
    patch: '#FFF4E4', collar: '#1F2B4D', bell: { r: 46, fill: '#FFD166', detail: '#1F2B4D' },
  },
};

function svg(p) {
  const patchSvg = p.patch
    ? `<path d="${patch}" fill="${p.patch}" clip-path="url(#faceClip)"/>`
    : '';
  const bell = p.bell
    ? `<circle cx="512" cy="692" r="${p.bell.r}" fill="${p.bell.fill}"/>
       <circle cx="512" cy="${692 + p.bell.r - 15}" r="8" fill="${p.bell.detail}"/>`
    : '';
  const bellAttach = p.bell ? `<path d="M 512 650 L 512 664" stroke="${p.bell.detail}" stroke-width="8"/>` : '';
  return `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">
  <title>CatMash revision ${p.name}</title>
  <defs>
    <clipPath id="tile"><rect width="1024" height="1024" rx="228" ry="228"/></clipPath>
    <clipPath id="faceClip"><ellipse cx="512" cy="450" rx="212" ry="190"/></clipPath>
  </defs>
  <g clip-path="url(#tile)">
    <rect width="1024" height="1024" fill="${p.tile}"/>
    <g transform="translate(-42 0)">
      <path d="${tail}" fill="none" stroke="${p.cat}" stroke-width="86" stroke-linecap="round"/>
      <path d="${body}" fill="${p.cat}"/>
      <ellipse cx="438" cy="920" rx="62" ry="36" fill="${p.cat}"/>
      <ellipse cx="586" cy="920" rx="62" ry="36" fill="${p.cat}"/>
      <path d="${leftEar}" fill="${p.leftEarFill}"/>
      <path d="${rightEar}" fill="${p.rightEarFill}"/>
      <ellipse cx="512" cy="450" rx="212" ry="190" fill="${p.cat}"/>
      ${patchSvg}
      <path d="${innerLeft}" fill="${p.innerL}"/>
      <path d="${innerRight}" fill="${p.innerR}"/>
      <path d="M 374 640 Q 512 712 650 640" fill="none" stroke="${p.collar}" stroke-width="56" stroke-linecap="round"/>
      ${bellAttach}
      ${bell}
      <circle cx="414" cy="448" r="30" fill="${p.detail}"/>
      <circle cx="610" cy="448" r="30" fill="${p.detail}"/>
      <path d="M 486 502 Q 499 525 512 508 Q 525 525 538 502" fill="none" stroke="${p.detail}" stroke-width="13" stroke-linecap="round" stroke-linejoin="round"/>
    </g>
  </g>
</svg>
`;
}

for (const [key, p] of Object.entries(variants)) {
  fs.writeFileSync(path.join(dir, p.file), svg(p));
  fs.writeFileSync(
    path.join(dir, `render-${p.file.replace('.svg', '')}.html`),
    `<!doctype html><html><head><meta charset="utf-8"><style>
      html, body { margin: 0; padding: 0; width: 1024px; height: 1024px; background: transparent; overflow: hidden; }
      img { display: block; width: 1024px; height: 1024px; }
    </style></head><body><img src="./${p.file}" width="1024" height="1024" alt=""></body></html>`,
  );
}

const cards = Object.values(variants).map((p) => `
  <article class="card">
    <div class="name">${p.name}</div>
    <p>${p.note}</p>
    <div class="hero"><img src="./${p.file}" width="392" height="392" alt=""></div>
    <div class="small">
      <img src="./${p.file}" width="72" height="72" alt="">
      <img src="./${p.file}" width="48" height="48" alt="">
    </div>
  </article>`).join('');

fs.writeFileSync(
  path.join(dir, 'revisions-preview.html'),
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
    <h1>CatMash 图标 · 审查修订稿</h1>
    <p class="sub">按评审 P0/P1 做的最小修改试验：去掉假 M 纹；深蓝五官；项圈加深加粗；补脚部轮廓；缩短并重新居中尾巴。</p>
    <div class="cards">${cards}</div>
  </div></body></html>`,
);
console.log('Wrote revision SVGs');
