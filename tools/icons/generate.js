#!/usr/bin/env node
/**
 * Generator ikon Kontenara (logo.svg + favicon.svg).
 *
 * Skrip ini membangun dua berkas SVG secara parametrik lalu memusatkan glifnya
 * secara terukur (mengukur bounding box hasil render, bukan menebak koordinat).
 * Jalankan dari direktori mana pun:
 *
 *   node tools/icons/generate.js
 *
 * Prasyarat (devDependencies opsional, tidak dipakai saat runtime):
 *   npm i --no-save @resvg/resvg-js pngjs
 *
 * Berkas keluaran ditulis ke internal/ui/assets/.
 */
"use strict";

const { Resvg } = require("@resvg/resvg-js");
const { PNG } = require("pngjs");
const fs = require("fs");
const path = require("path");

const OUT_DIR = path.join(__dirname, "..", "..", "internal", "ui", "assets");

// ---------------------------------------------------------------- geometri

/** Sparkle empat sudut (kilau AI) dengan sudut membulat via kurva kuadratik. */
function sparkle(cx, cy, r, k) {
  const f = (n) => n.toFixed(2);
  return (
    `M${f(cx)} ${f(cy - r)} Q${f(cx + k)} ${f(cy - k)} ${f(cx + r)} ${f(cy)} ` +
    `Q${f(cx + k)} ${f(cy + k)} ${f(cx)} ${f(cy + r)} ` +
    `Q${f(cx - k)} ${f(cy + k)} ${f(cx - r)} ${f(cy)} ` +
    `Q${f(cx - k)} ${f(cy - k)} ${f(cx)} ${f(cy - r)}Z`
  );
}

// ---------------------------------------------------------------- pengukuran

/** Mask piksel "tinta" (hampir putih, tidak tersaturasi) dari hasil render. */
function inkMask(png) {
  const { width, height, data } = png;
  const m = new Uint8Array(width * height);
  for (let i = 0; i < width * height; i++) {
    const R = data[i * 4], G = data[i * 4 + 1], B = data[i * 4 + 2], A = data[i * 4 + 3];
    const mn = Math.min(R, G, B), mx = Math.max(R, G, B);
    m[i] = A > 80 && mn > 160 && mx - mn < 60 ? 1 : 0;
  }
  return { width, height, m };
}

function bbox({ width, height, m }) {
  let a = 1e9, b = 1e9, c = -1, d = -1;
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      if (m[y * width + x]) {
        if (x < a) a = x;
        if (x > c) c = x;
        if (y < b) b = y;
        if (y > d) d = y;
      }
    }
  }
  return { a, b, c, d };
}

/**
 * Mengukur glif pada resolusi tinggi lalu mengembalikan pergeseran yang
 * diperlukan agar glif tepat di tengah viewBox (dalam satuan viewBox).
 */
function centerShift(svg, viewBox = 64, probe = 512) {
  const png = PNG.sync.read(
    new Resvg(svg, { fitTo: { mode: "width", value: probe } }).render().asPng()
  );
  const bb = bbox(inkMask(png));
  const cx = ((bb.a + bb.c) / 2 / (probe - 1)) * viewBox;
  const cy = ((bb.b + bb.d) / 2 / (probe - 1)) * viewBox;
  return { dx: viewBox / 2 - cx, dy: viewBox / 2 - cy, w: bb.c - bb.a + 1, h: bb.d - bb.b + 1 };
}

// ---------------------------------------------------------------- ikon

/** Logo utama (sidebar, halaman masuk, dokumen). */
function buildLogo() {
  const defs = `<defs>
    <linearGradient id="kt-bg" gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="64" y2="64">
      <stop offset="0" stop-color="#22d3ee"/><stop offset="0.55" stop-color="#6366f1"/><stop offset="1" stop-color="#a855f7"/>
    </linearGradient>
    <linearGradient id="kt-ink" gradientUnits="userSpaceOnUse" x1="32" y1="6" x2="32" y2="58">
      <stop offset="0" stop-color="#ffffff"/><stop offset="1" stop-color="#dcf1ff"/>
    </linearGradient>
  </defs>`;
  // Catatan: gradient pada <line> WAJIB gradientUnits="userSpaceOnUse", karena
  // gradient objectBoundingBox tidak dirender pada elemen dengan bbox nol tinggi.
  const mark = `
    <path d="${sparkle(32, 22, 13, 3.2)}" fill="url(#kt-ink)"/>
    <g stroke="url(#kt-ink)" stroke-width="4.4" stroke-linecap="round">
      <line x1="20" y1="42" x2="44" y2="42"/>
      <line x1="20" y1="49" x2="44" y2="49"/>
      <line x1="20" y1="56" x2="38" y2="56"/>
    </g>`;
  const base = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" role="img" aria-label="Kontenara">${defs}
  <rect width="64" height="64" rx="15" fill="url(#kt-bg)"/>
  <g id="kt-mark">${mark}</g></svg>`;
  const s = centerShift(base);
  return base.replace(
    '<g id="kt-mark">',
    `<g id="kt-mark" transform="translate(${s.dx.toFixed(2)} ${s.dy.toFixed(2)})">`
  );
}

/** Favicon: bentuk lebih tebal & sederhana agar terbaca pada 16-32 px. */
function buildFavicon() {
  const defs = `<defs>
    <linearGradient id="fv-bg" gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="64" y2="64">
      <stop offset="0" stop-color="#22d3ee"/><stop offset="0.55" stop-color="#6366f1"/><stop offset="1" stop-color="#a855f7"/>
    </linearGradient>
  </defs>`;
  const mark = `
    <path d="${sparkle(32, 22, 15, 4)}" fill="#ffffff"/>
    <g stroke="#ffffff" stroke-width="6.5" stroke-linecap="round">
      <line x1="18" y1="45" x2="46" y2="45"/>
      <line x1="18" y1="55" x2="38" y2="55"/>
    </g>`;
  const base = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" role="img" aria-label="Kontenara">${defs}
  <rect width="64" height="64" rx="15" fill="url(#fv-bg)"/>
  <g id="fv-mark">${mark}</g></svg>`;
  const s = centerShift(base);
  return base.replace(
    '<g id="fv-mark">',
    `<g id="fv-mark" transform="translate(${s.dx.toFixed(2)} ${s.dy.toFixed(2)})">`
  );
}

// ---------------------------------------------------------------- main

function main() {
  fs.mkdirSync(OUT_DIR, { recursive: true });
  const logo = buildLogo();
  const favicon = buildFavicon();
  fs.writeFileSync(path.join(OUT_DIR, "logo.svg"), logo + "\n");
  fs.writeFileSync(path.join(OUT_DIR, "favicon.svg"), favicon + "\n");
  console.log("ditulis:", path.join(OUT_DIR, "logo.svg"));
  console.log("ditulis:", path.join(OUT_DIR, "favicon.svg"));
}

main();
