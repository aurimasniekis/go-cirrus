// Checks the BUILT pages (.vitepress/dist), which check-shots.mjs cannot: that no <Shot> came out as escaped text and
// that every screenshot a page asks for in its markdown is rendered there as an <img>.
import fs from 'node:fs';
import path from 'node:path';

const site = path.resolve(import.meta.dirname, '..');
const dist = path.join(site, '.vitepress', 'dist');
if (!fs.existsSync(dist)) {
  console.error('no .vitepress/dist: run vitepress build first');
  process.exit(1);
}
const bad = [];

// Expected pages: every markdown page of the site that uses <Shot>.
const walk = (d, out = []) => {
  for (const e of fs.readdirSync(d, { withFileTypes: true })) {
    if (e.name === 'node_modules' || e.name.startsWith('.') || e.name === 'public') continue;
    const p = path.join(d, e.name);
    if (e.isDirectory()) walk(p, out);
    else if (p.endsWith('.md')) out.push(p);
  }
  return out;
};
let pages = 0;
for (const md of walk(site)) {
  const text = fs.readFileSync(md, 'utf8');
  const names = [...text.matchAll(/<Shot\b[^>]*?\bname="([^"]+)"/g)].map((m) => m[1]);
  if (!names.length) continue;
  const rel = path.relative(site, md).replace(/\.md$/, '');
  const htmlFile = path.join(dist, rel + '.html');
  if (!fs.existsSync(htmlFile)) {
    bad.push(`${rel}: built page is missing`);
    continue;
  }
  pages++;
  const html = fs.readFileSync(htmlFile, 'utf8');
  for (const name of new Set(names)) {
    if (!html.includes(`/screenshots/${name}.png`) || !new RegExp(`<img[^>]*screenshots/${name}\\.png`).test(html))
      bad.push(`${rel}: screenshot ${name} is not rendered as an <img>`);
  }
}
// Anywhere in dist: a component left as escaped text.
const scan = (d) => {
  for (const e of fs.readdirSync(d, { withFileTypes: true })) {
    const p = path.join(d, e.name);
    if (e.isDirectory()) scan(p);
    else if (p.endsWith('.html') && /&lt;\/?Shot\b|&amp;lt;Shot\b/.test(fs.readFileSync(p, 'utf8')))
      bad.push(`${path.relative(dist, p)}: contains an escaped <Shot> (rendered as text)`);
  }
};
scan(dist);
if (bad.length) {
  console.error(bad.join('\n'));
  process.exit(1);
}
console.log(`built pages ok (${pages} pages with screenshots)`);
