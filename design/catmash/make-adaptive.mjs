import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const dir = path.dirname(fileURLToPath(import.meta.url));

// Keep these shapes in sync with make-final.mjs (FA).
const C = {
  tile: '#1F2B4D', cat: '#F68B30', detail: '#1F2B4D', cream: '#FFF4E4',
};
const leftEar = 'M 347 334 Q 322 250 344 164 Q 355 140 379 151 Q 401 160 418 182 Q 454 230 490 280 Z';
const rightEar = 'M 686 354 Q 708 250 680 164 Q 669 140 645 151 Q 623 160 606 182 Q 570 230 534 280 Z';
const innerLeft = 'M 366 320 Q 362 262 377 210 Q 381 198 392 203 Q 401 208 408 219 Q 424 243 439 266 Q 405 286 366 320 Z';
const innerRight = 'M 658 320 Q 662 262 647 210 Q 643 198 632 203 Q 623 208 616 219 Q 600 243 585 266 Q 619 286 658 320 Z';
const tail = 'M 642 850 C 740 906 818 842 806 742 C 798 686 766 664 740 682';
const bodyFat = 'M 384 606 C 340 678 306 770 318 838 C 326 886 360 914 410 924 C 444 930 474 924 512 924 C 550 924 580 930 614 924 C 664 914 698 886 706 838 C 718 770 684 678 640 606 Z';

const coloredCat = (defsId = '') => `
  <g transform="translate(-42 0)">
    <path d="${tail}" fill="none" stroke="${C.cat}" stroke-width="86" stroke-linecap="round"/>
    <path d="${bodyFat}" fill="${C.cat}"/>
    <ellipse cx="438" cy="920" rx="62" ry="36" fill="${C.cat}"/>
    <ellipse cx="586" cy="920" rx="62" ry="36" fill="${C.cat}"/>
    <path d="${leftEar}" fill="${C.cat}"/>
    <path d="${rightEar}" fill="${C.cat}"/>
    <ellipse cx="512" cy="450" rx="212" ry="190" fill="${C.cat}"/>
    <path d="${innerLeft}" fill="${C.cream}"/>
    <path d="${innerRight}" fill="${C.cream}"/>
    <path d="M 374 640 Q 512 712 650 640" fill="none" stroke="${C.cream}" stroke-width="60" stroke-linecap="round"/>
    <circle cx="414" cy="448" r="32" fill="${C.detail}"/>
    <circle cx="610" cy="448" r="32" fill="${C.detail}"/>
    <path d="M 486 502 Q 499 525 512 508 Q 525 525 538 502" fill="none" stroke="${C.detail}" stroke-width="28" stroke-linecap="round" stroke-linejoin="round"/>
  </g>`;

const foregroundSvg = `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">
  <g transform="translate(512 512) scale(0.70) translate(-512 -512)">
    ${coloredCat()}
  </g>
</svg>
`;

const backgroundSvg = `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">
  <rect width="1024" height="1024" fill="${C.tile}"/>
</svg>
`;

// Monochrome adaptive layer: silhouette with cut-outs for inner ears, eyes and mouth;
// the collar stays part of the silhouette so the head and body remain connected.
const monoMask = `
  <mask id="m" maskUnits="userSpaceOnUse" x="0" y="0" width="1024" height="1024">
    <g transform="translate(-42 0)">
      <path d="${tail}" fill="none" stroke="#fff" stroke-width="86" stroke-linecap="round"/>
      <path d="${bodyFat}" fill="#fff"/>
      <ellipse cx="438" cy="920" rx="62" ry="36" fill="#fff"/>
      <ellipse cx="586" cy="920" rx="62" ry="36" fill="#fff"/>
      <path d="${leftEar}" fill="#fff"/>
      <path d="${rightEar}" fill="#fff"/>
      <ellipse cx="512" cy="450" rx="212" ry="190" fill="#fff"/>
      <!-- cut-outs -->
      <path d="${innerLeft}" fill="#000"/>
      <path d="${innerRight}" fill="#000"/>
      <circle cx="414" cy="448" r="32" fill="#000"/>
      <circle cx="610" cy="448" r="32" fill="#000"/>
      <path d="M 486 502 Q 499 525 512 508 Q 525 525 538 502" fill="none" stroke="#000" stroke-width="28" stroke-linecap="round" stroke-linejoin="round"/>
    </g>
  </mask>`;

const mono = (color) => `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">
  <defs>${monoMask}</defs>
  <g transform="translate(512 512) scale(0.70) translate(-512 -512)">
    <rect width="1024" height="1024" fill="${color}" mask="url(#m)"/>
  </g>
</svg>
`;

fs.writeFileSync(path.join(dir, 'final-a-foreground.svg'), foregroundSvg);
fs.writeFileSync(path.join(dir, 'final-a-background.svg'), backgroundSvg);
fs.writeFileSync(path.join(dir, 'final-a-monochrome-white.svg'), mono('#FFFFFF'));
fs.writeFileSync(path.join(dir, 'final-a-monochrome-dark.svg'), mono(C.detail));

const sizes = [48, 72, 104];
const sizeRow = (cls) => sizes.map((s) => `<span class="sizebox"><span class="lbl">${s}px</span><span class="${cls}" style="width:${s}px;height:${s}px"></span></span>`).join('');

const masks = [
  ['circle', '圆形'], ['rounded', '圆角方'], ['squircle', '方圆'],
].map(([cls, label]) => `<figure class="${cls}"><div class="maskicon"><img src="./final-a-foreground.svg" alt=""></div><figcaption>${label}</figcaption></figure>`).join('');

const adaptiveSize = sizes.map((s) => `<span class="sizebox"><span class="lbl">${s}px</span><span class="adapt circle" style="width:${s}px;height:${s}px"><img src="./final-a-foreground.svg" alt=""></span></span>`).join('');

const html = `<!doctype html><html><head><meta charset="utf-8"><style>
  * { box-sizing: border-box; }
  html, body { margin: 0; width: 1600px; height: 1510px; overflow: hidden; background: #F8F3EB; color: #1F2B4D; font-family: "DejaVu Sans", "Droid Sans Fallback", sans-serif; }
  .sheet { width: 1600px; padding: 34px 56px 30px; }
  h1 { margin: 0 0 4px; font-size: 38px; font-weight: 800; letter-spacing: -0.8px; }
  .sub { margin: 0 0 18px; color: #6E635B; font-size: 15px; }
  h2 { margin: 0 0 10px; font-size: 17px; font-weight: 800; }
  .row { display: flex; gap: 22px; }
  .card { background: #fff; border: 2px solid #E4E9F2; border-radius: 24px; padding: 16px 20px; }
  .hero { width: 540px; display: flex; gap: 22px; align-items: center; }
  .hero .big { width: 320px; height: 320px; flex: none; }
  .hero .big img { display: block; width: 320px; height: 320px; }
  .hero p { margin: 0 0 8px; font-size: 14px; color: #5F534A; line-height: 1.55; }
  .hero .tag { display: inline-block; margin-top: 4px; padding: 4px 10px; border-radius: 999px; background: #EAF2FF; color: #245C9A; font-size: 12px; font-weight: 700; }
  .pix { flex: 1; display: grid; gap: 12px; }
  .strip { border-radius: 16px; padding: 12px 16px 10px; display: flex; gap: 18px; align-items: flex-end; }
  .strip.light { background: #F1ECE4; color: #3C322C; }
  .strip.dark { background: #0D1119; color: #E8EDF5; }
  .strip .label { font-size: 12px; font-weight: 700; margin-bottom: 4px; }
  .strip .icons { display: flex; gap: 18px; align-items: flex-end; }
  .strip .zoom { margin-left: auto; display: flex; flex-direction: column; align-items: flex-end; }
  .strip .zoom img { image-rendering: pixelated; width: 192px; height: 192px; }
  .strip .zoom span { font-size: 11px; opacity: .72; margin-top: -2px; }
  .sizebox { display: flex; flex-direction: column; align-items: flex-start; gap: 4px; }
  .lbl { font-size: 10px; opacity: .65; }
  .legacy { display: inline-block; background: transparent; }
  .legacy img { display: block; width: 100%; height: 100%; }
  .mid { margin-top: 18px; display: grid; grid-template-columns: 1.15fr 1fr .95fr; gap: 22px; }
  .mid .card { height: 430px; }
  .masks { display: flex; justify-content: space-between; align-items: flex-start; margin-top: 10px; }
  .masks figure { margin: 0; text-align: center; }
  .masks figcaption { margin-top: 8px; font-size: 12px; color: #5F534A; }
  .maskicon, .adapt { position: relative; overflow: hidden; background: ${C.tile}; display: inline-block; }
  .maskicon { width: 112px; height: 112px; }
  .maskicon img, .adapt img { position: absolute; inset: 0; width: 100%; height: 100%; display: block; }
  .maskicon.circle, .adapt.circle { border-radius: 50%; }
  .maskicon.rounded { border-radius: 24px; }
  .maskicon.squircle { border-radius: 38px; }
  .adaptline { margin-top: 22px; padding-top: 14px; border-top: 1px dashed #D9E2EF; }
  .adaptline .icons { display: flex; gap: 18px; align-items: flex-end; margin-top: 6px; }
  .safe { display: flex; gap: 22px; align-items: center; }
  .safe .diagram { width: 254px; height: 254px; flex: none; position: relative; background: ${C.tile}; overflow: hidden; }
  .safe .diagram img { width: 100%; height: 100%; display: block; }
  .safe .safeCircle { position: absolute; left: 50%; top: 50%; width: 61.1%; height: 61.1%; transform: translate(-50%, -50%); border: 3px dashed #F6DE8D; border-radius: 50%; }
  .safe p { margin: 0 0 8px; font-size: 13px; color: #5F534A; line-height: 1.55; }
  .monoRow { display: flex; gap: 18px; align-items: flex-end; margin-top: 12px; }
  .monoItem { text-align: center; }
  .monoItem .tile { width: 104px; height: 104px; border-radius: 24px; display: flex; align-items: center; justify-content: center; overflow: hidden; }
  .monoItem .tile img { width: 100%; height: 100%; display: block; }
  .monoItem .tile.a { background: #DCEFFF; }
  .monoItem .tile.b { background: ${C.tile}; }
  .monoItem .cap { margin-top: 6px; font-size: 11px; color: #5F534A; }
  .bottom { margin-top: 18px; display: grid; grid-template-columns: 240px 1fr; gap: 22px; align-items: center; }
  .bottom .zoom { width: 240px; height: 360px; overflow: hidden; border-radius: 18px; background: #F1ECE4; }
  .bottom .zoom img { display: block; width: 240px; height: 360px; object-fit: contain; }
  .bottom p { margin: 0 0 6px; font-size: 13px; color: #5F534A; line-height: 1.55; }
</style></head><body><div class="sheet">
  <h1>CatMash 图标 FA · 尺寸与自适应自检</h1>
  <p class="sub">按用户要求去掉举爪与白斑，身体加宽；保留奶油项圈、双内耳与嘴线修订。以下为真实像素与分层预览。</p>
  <div class="row">
    <div class="card hero">
      <div class="big"><img src="./final-a.svg" alt="CatMash FA"></div>
      <div>
        <h2>FA · 胖橘猫</h2>
        <p>纯橘胖猫，无白斑、无举爪。<br>背景：深海蓝；猫：橘 + 奶油；<br>无面纹 M、无铃铛。</p>
        <p>1024 主视觉；关键结构：<br>圆身 / 项圈 / 尾弧 / 双脚</p>
        <span class="tag">推荐方向 · 无白斑 · 加宽身体</span>
      </div>
    </div>
    <div class="card pix">
      <div class="strip light">
        <div><div class="label">浅色壁纸 · 旧版/兜底图（圆角瓦片）</div><div class="icons"><span class="sizebox"><span class="lbl">48px</span><span class="legacy" style="width:48px;height:48px"><img src="./final-a.svg" alt=""></span></span><span class="sizebox"><span class="lbl">72px</span><span class="legacy" style="width:72px;height:72px"><img src="./final-a.svg" alt=""></span></span><span class="sizebox"><span class="lbl">104px</span><span class="legacy" style="width:104px;height:104px"><img src="./final-a.svg" alt=""></span></span></div></div>
        <div class="zoom"><img src="./final-a.svg" alt=""><span>放大检视（矢量）</span></div>
      </div>
      <div class="strip dark">
        <div><div class="label">深色壁纸 · 旧版/兜底图（圆角瓦片）</div><div class="icons"><span class="sizebox"><span class="lbl">48px</span><span class="legacy" style="width:48px;height:48px"><img src="./final-a.svg" alt=""></span></span><span class="sizebox"><span class="lbl">72px</span><span class="legacy" style="width:72px;height:72px"><img src="./final-a.svg" alt=""></span></span><span class="sizebox"><span class="lbl">104px</span><span class="legacy" style="width:104px;height:104px"><img src="./final-a.svg" alt=""></span></span></div></div>
        <div class="zoom"><img src="./final-a.svg" alt=""><span>放大检视（矢量）</span></div>
      </div>
    </div>
  </div>
  <div class="mid">
    <div class="card">
      <h2>自适应图标 · 三种遮罩</h2>
      <div class="masks">${masks}</div>
      <div class="adaptline"><h2>圆形遮罩真实像素</h2><div class="icons">${adaptiveSize}</div></div>
    </div>
    <div class="card">
      <h2>66dp 安全圈</h2>
      <div class="safe"><div class="diagram"><img src="./final-a-foreground.svg" alt=""><div class="safeCircle"></div></div><div><p>前景层：透明底猫形；<br>背景层：全出血深蓝。</p><p>虚线圆 = 66dp（占 108dp 图层的 61.1%）。</p><p>所有关键图形在安全圈内。</p></div></div>
    </div>
    <div class="card">
      <h2>单色前景（Android 13）</h2>
      <div class="monoRow"><div class="monoItem"><div class="tile a"><img src="./final-a-monochrome-dark.svg" alt=""></div><div class="cap">深蓝 · 浅色主题</div></div><div class="monoItem"><div class="tile b"><img src="./final-a-monochrome-white.svg" alt=""></div><div class="cap">白色 · 深色主题</div></div></div>
      <p style="font-size:12px;color:#5F534A;line-height:1.5;margin-top:18px">无白斑版：双内耳、眼、嘴切空；项圈保留为剪影，头部与身体连成一体。</p>
    </div>
  </div>
  <div class="card bottom">
    <div class="zoom"><img src="./zoom-a.png" alt=""></div>
    <div>
      <h2>300% 细节核对</h2>
      <p>无白斑：花斑与左耳大块奶油色已移除；保留双内耳与项圈。</p>
      <p>身体加宽约 40px；项圈宽度 60px，嘴线 28px。</p>
    </div>
  </div>
</div></body></html>`;

fs.writeFileSync(path.join(dir, 'adaptive-preview.html'), html);
console.log('Wrote adaptive layers and preview');
