// The home-screen app's launch images (SPEC.md R129; ADR 0075): what iOS
// shows while the app opens from the Home Screen, one per iPhone screen
// size, light and dark. Each is the page's background (ArchiveUx Harbour's
// --bg, read from its tokens) with the app's icon in the middle, as the
// Android app's launch screen has it. They're made at build time into
// static/launch/ (not kept in git), so the repo holds only this script,
// and app.html links each one with its device's media query.
//
//   node scripts/launch-images.mjs        (npm run build runs it first)
//
// Node's own zlib only: no image library. The icon is an 8-bit RGB or RGBA
// PNG; it's scaled with bilinear sampling and given iOS's rounded corners.
import { deflateSync, inflateSync } from 'node:zlib';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const web = fileURLToPath(new URL('..', import.meta.url));

/**
 * iPhone screens in portrait, as CSS points and pixel ratio: every iPhone
 * on iOS 16 and later. Keep app.html's apple-touch-startup-image links in
 * step (the browser tests check each link against its image).
 */
export const devices = [
	{ w: 440, h: 956, r: 3 }, // 16 Pro Max, 17 Pro Max
	{ w: 402, h: 874, r: 3 }, // 16 Pro, 17, 17 Pro
	{ w: 430, h: 932, r: 3 }, // 14 Pro Max, 15 Plus, 15 Pro Max, 16 Plus
	{ w: 393, h: 852, r: 3 }, // 14 Pro, 15, 15 Pro, 16, 16e
	{ w: 428, h: 926, r: 3 }, // 12 Pro Max, 13 Pro Max, 14 Plus
	{ w: 390, h: 844, r: 3 }, // 12, 12 Pro, 13, 13 Pro, 14
	{ w: 375, h: 812, r: 3 }, // X, XS, 11 Pro, 12 mini, 13 mini
	{ w: 414, h: 896, r: 3 }, // XS Max, 11 Pro Max
	{ w: 414, h: 896, r: 2 }, // XR, 11
	{ w: 375, h: 667, r: 2 } // 8, SE (2nd and 3rd)
];

/** The file a device's image is in, under static/. */
export const fileOf = (d, scheme) => `launch/${d.w * d.r}x${d.h * d.r}-${scheme}.png`;

/** Harbour's --bg, light and dark, from ArchiveUx's tokens: the first look's (Harbour, the default). */
function background() {
	const css = readFileSync(join(web, 'node_modules/archiveux/src/tokens.css'), 'utf8');
	const m = css.match(/--bg:\s*light-dark\(\s*#([0-9a-f]{6})\s*,\s*#([0-9a-f]{6})\s*\)/i);
	if (!m) throw new Error("launch-images: no --bg: light-dark(…) in ArchiveUx's tokens.css");
	const rgb = (hex) => [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16));
	return { light: rgb(m[1]), dark: rgb(m[2]) };
}

const CRC = new Int32Array(256).map((_, n) => {
	let c = n;
	for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
	return c;
});
function crc32(buf) {
	let c = -1;
	for (const b of buf) c = CRC[(c ^ b) & 0xff] ^ (c >>> 8);
	return (c ^ -1) >>> 0;
}
function chunk(type, data) {
	const len = Buffer.alloc(4);
	len.writeUInt32BE(data.length);
	const body = Buffer.concat([Buffer.from(type, 'ascii'), data]);
	const crc = Buffer.alloc(4);
	crc.writeUInt32BE(crc32(body));
	return Buffer.concat([len, body, crc]);
}

/** An 8-bit RGB or RGBA PNG as { width, height, px: RGBA bytes }. */
function decode(buf) {
	let at = 8;
	let width = 0;
	let height = 0;
	let type = 0;
	const idat = [];
	while (at < buf.length) {
		const len = buf.readUInt32BE(at);
		const name = buf.toString('ascii', at + 4, at + 8);
		const data = buf.subarray(at + 8, at + 8 + len);
		if (name === 'IHDR') {
			width = data.readUInt32BE(0);
			height = data.readUInt32BE(4);
			type = data[9];
			if (data[8] !== 8 || (type !== 2 && type !== 6) || data[12] !== 0) throw new Error('launch-images: the icon must be an 8-bit RGB or RGBA PNG, not interlaced');
		} else if (name === 'IDAT') idat.push(data);
		at += 12 + len;
	}
	const bpp = type === 6 ? 4 : 3;
	const raw = inflateSync(Buffer.concat(idat));
	const stride = width * bpp;
	const out = Buffer.alloc(width * height * 4);
	let prev = Buffer.alloc(stride);
	for (let y = 0; y < height; y++) {
		const f = raw[y * (stride + 1)];
		const row = Buffer.from(raw.subarray(y * (stride + 1) + 1, (y + 1) * (stride + 1)));
		for (let x = 0; x < stride; x++) {
			const a = x >= bpp ? row[x - bpp] : 0;
			const b = prev[x];
			const c = x >= bpp ? prev[x - bpp] : 0;
			const p = a + b - c;
			const pa = Math.abs(p - a);
			const pb = Math.abs(p - b);
			const pc = Math.abs(p - c);
			const add = [0, a, b, (a + b) >> 1, pa <= pb && pa <= pc ? a : pb <= pc ? b : c][f];
			if (add === undefined) throw new Error(`launch-images: unknown PNG filter ${f}`);
			row[x] = (row[x] + add) & 0xff;
		}
		for (let x = 0; x < width; x++) {
			const o = (y * width + x) * 4;
			out[o] = row[x * bpp];
			out[o + 1] = row[x * bpp + 1];
			out[o + 2] = row[x * bpp + 2];
			out[o + 3] = bpp === 4 ? row[x * bpp + 3] : 255;
		}
		prev = row;
	}
	return { width, height, px: out };
}

/** An RGB image as PNG bytes. Each row after the first is filtered Up, so a plain background packs to almost nothing. */
function encode(width, height, rgb) {
	const stride = width * 3;
	const raw = Buffer.alloc((stride + 1) * height);
	for (let y = 0; y < height; y++) {
		const o = y * (stride + 1);
		raw[o] = y === 0 ? 0 : 2;
		for (let x = 0; x < stride; x++) {
			const v = rgb[y * stride + x];
			raw[o + 1 + x] = y === 0 ? v : (v - rgb[(y - 1) * stride + x]) & 0xff;
		}
	}
	const ihdr = Buffer.alloc(13);
	ihdr.writeUInt32BE(width, 0);
	ihdr.writeUInt32BE(height, 4);
	ihdr[8] = 8;
	ihdr[9] = 2;
	return Buffer.concat([
		Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
		chunk('IHDR', ihdr),
		chunk('IDAT', deflateSync(raw, { level: 9 })),
		chunk('IEND', Buffer.alloc(0))
	]);
}

/** The launch image: the background, and the icon a quarter of the width across, in the middle, with iOS's corner radius. */
function launchImage(width, height, bg, icon) {
	const rgb = Buffer.alloc(width * height * 3);
	for (let i = 0; i < width * height; i++) rgb.set(bg, i * 3);
	const size = Math.round(width / 4);
	const left = Math.round((width - size) / 2);
	const top = Math.round((height - size) / 2);
	const radius = size * 0.2237;
	const scale = icon.width / size;
	for (let y = 0; y < size; y++) {
		for (let x = 0; x < size; x++) {
			// How much of this pixel is inside the rounded square (corners only).
			const cx = Math.max(radius - (x + 0.5), 0, x + 0.5 - (size - radius));
			const cy = Math.max(radius - (y + 0.5), 0, y + 0.5 - (size - radius));
			const cover = cx > 0 && cy > 0 ? Math.min(1, Math.max(0, radius - Math.hypot(cx, cy) + 0.5)) : 1;
			if (cover <= 0) continue;
			// Bilinear sample of the icon at this pixel's middle.
			const sx = Math.min(icon.width - 1, Math.max(0, (x + 0.5) * scale - 0.5));
			const sy = Math.min(icon.height - 1, Math.max(0, (y + 0.5) * scale - 0.5));
			const x0 = Math.floor(sx);
			const y0 = Math.floor(sy);
			const x1 = Math.min(icon.width - 1, x0 + 1);
			const y1 = Math.min(icon.height - 1, y0 + 1);
			const fx = sx - x0;
			const fy = sy - y0;
			const o = ((top + y) * width + left + x) * 3;
			const at = (px, py, c) => icon.px[(py * icon.width + px) * 4 + c];
			const alpha = (((1 - fx) * (1 - fy) * at(x0, y0, 3) + fx * (1 - fy) * at(x1, y0, 3) + (1 - fx) * fy * at(x0, y1, 3) + fx * fy * at(x1, y1, 3)) / 255) * cover;
			for (let c = 0; c < 3; c++) {
				const v = (1 - fx) * (1 - fy) * at(x0, y0, c) + fx * (1 - fy) * at(x1, y0, c) + (1 - fx) * fy * at(x0, y1, c) + fx * fy * at(x1, y1, c);
				rgb[o + c] = Math.round(v * alpha + bg[c] * (1 - alpha));
			}
		}
	}
	return encode(width, height, rgb);
}

const icon = decode(readFileSync(join(web, 'static/icons/icon-512.png')));
const colours = background();
mkdirSync(join(web, 'static/launch'), { recursive: true });
for (const d of devices)
	for (const scheme of /** @type {const} */ (['light', 'dark']))
		writeFileSync(join(web, 'static', fileOf(d, scheme)), launchImage(d.w * d.r, d.h * d.r, colours[scheme], icon));
console.log(`launch-images: ${devices.length * 2} images in static/launch/`);
