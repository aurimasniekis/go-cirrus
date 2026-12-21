// Adapted from go-orbit's site/.vitepress/config.mts (Apache-2.0, same author).
import { defineConfig } from 'vitepress';

const repo = 'https://github.com/aurimasniekis/go-cirrus';

// The documents in ../docs are included into site pages (<!--@include: ...-->), not copied. They link to each other with
// relative paths (pulse.md, weather-model.md#rules); this table says which site page holds each of them.
const docPages: Record<string, string> = {
  'architecture': '/development/architecture',
  'backup-restore': '/operators/backup',
  'configuration': '/operators/configuration',
  'data-licensing': '/guide/data-licensing',
  'event-model': '/reference/events',
  'installation': '/operators/install',
  'integrations': '/reference/integrations',
  'mcp': '/guide/mcp',
  'providers': '/guide/providers',
  'pulse': '/guide/pulse',
  'terralink': '/guide/terralink',
  'weather-model': '/guide/weather-model',
};

// rewriteDocLink maps a relative link written for the repository to its place on the site, or returns undefined to
// leave the link alone. Site pages themselves link with absolute paths (/guide/mcp), which never match.
export function rewriteDocLink(href: string): string | undefined {
  if (/^([a-z][a-z0-9+.-]*:|\/|#)/i.test(href)) return undefined;
  const [, rawPath, hash = ''] = href.match(/^([^#]*)(#.*)?$/)!;
  const path = rawPath.replace(/^(\.\/|\.\.\/)+/, '').replace(/^docs\//, '');
  if (!path) return undefined;
  const m = path.match(/^([a-z-]+)\.md$/);
  if (m && docPages[m[1]]) return docPages[m[1]] + hash;
  if (path === 'SECURITY.md') return '/operators/security' + hash;
  if (path === 'CONTRIBUTING.md') return '/development/contributing' + hash;
  // Anything else is a file of the repository (the Compose file, the OpenAPI document, the licence, ...). A link
  // written inside docs/ to a file there ("implementation-plan.md") is also a file of docs/.
  const inDocs = !rawPath.includes('/') || /^\.\/[^/]+$/.test(rawPath);
  return `${repo}/blob/main/${inDocs && /\.md$/.test(path) && path !== 'README.md' ? 'docs/' : ''}${path}${hash}`;
}

// Heading anchors as GitHub makes them, so a link such as configuration.md#master-key in ../docs resolves both in the
// repository and here.
export function githubSlug(text: string): string {
  return text
    .trim()
    .toLowerCase()
    .replace(/[^\p{L}\p{N}\s_-]/gu, '')
    .replace(/\s/g, '-');
}

// The Vue components the theme registers (site/.vitepress/theme/index.ts): real markup, so their tags pass through.
// Any other PascalCase tag outside code is a placeholder such as <Name> and stays escaped.
const components = ['Shot'];
const componentTag = new RegExp(`^<\\/?(${components.join('|')})\\b`);

const inlineTags = new Set([
  'a', 'abbr', 'b', 'badge', 'br', 'code', 'del', 'em', 'i', 'img', 'ins', 'kbd', 'mark', 's', 'small', 'span',
  'strong', 'sub', 'sup', 'u', 'wbr',
]);

export default defineConfig({
  title: 'Cirrus',
  description:
    'A self-hosted weather service: forecasts, observations, history, official warnings and nearby road and river sensors from several providers, with provenance on every value.',
  lang: 'en-US',
  // GitHub Pages project site: https://aurimasniekis.github.io/go-cirrus/
  base: '/go-cirrus/',
  cleanUrls: true,
  lastUpdated: false,
  head: [
    ['link', { rel: 'icon', type: 'image/svg+xml', href: '/go-cirrus/logo.svg' }],
    ['meta', { name: 'theme-color', content: '#0C0E12' }],
  ],
  // Cirrus's web interface identity is dark, and so is this site: no theme switch.
  appearance: 'force-dark',
  markdown: {
    theme: 'github-dark-default',
    anchor: { slugify: githubSlug },
    toc: { slugify: githubSlug },
    config: (md) => {
      // The documents hold placeholders such as <data.dir> outside code. They are not HTML: show them as text instead
      // of handing Vue an unknown, unclosed element.
      md.renderer.rules.html_inline = (tokens, idx) => {
        const content = tokens[idx].content;
        const tag = content.match(/^<\/?([A-Za-z][\w-]*)/)?.[1].toLowerCase();
        // A registered Vue component (such as <Shot />) is real markup and passes through.
        if (componentTag.test(content)) return content;
        return tag && !inlineTags.has(tag) ? md.utils.escapeHtml(content) : content;
      };
      // Inline code may wrap after _ . / and : so a long key or path does not force a table wider than the page.
      // <wbr> adds no character, so copying the text is unchanged.
      const codeInline = md.renderer.rules.code_inline!;
      md.renderer.rules.code_inline = (tokens, idx, options, env, self) =>
        codeInline(tokens, idx, options, env, self).replace(
          /(<code[^>]*>)([\s\S]*?)(<\/code>)/,
          (_m, open, body, close) => open + body.replace(/([_./:])(?=[A-Za-z0-9{<&])/g, '$1<wbr>') + close,
        );
      const original = md.renderer.rules.link_open!;
      md.renderer.rules.link_open = (tokens, idx, options, env, self) => {
        const href = tokens[idx].attrGet('href');
        const target = href ? rewriteDocLink(href) : undefined;
        if (target) tokens[idx].attrSet('href', target);
        return original(tokens, idx, options, env, self);
      };
    },
  },
  themeConfig: {
    logo: { src: '/logo.svg', alt: '' },
    nav: [
      { text: 'Guide', link: '/guide/what-is-cirrus' },
      { text: 'Operators', link: '/operators/install' },
      { text: 'Reference', link: '/reference/api' },
      { text: 'Development', link: '/development/testing' },
    ],
    sidebar: [
      {
        text: 'Guide',
        items: [
          { text: 'What is Cirrus?', link: '/guide/what-is-cirrus' },
          { text: 'A tour of the web interface', link: '/guide/tour' },
          { text: 'Concepts', link: '/guide/concepts' },
          { text: 'Weather model', link: '/guide/weather-model' },
          { text: 'Providers and source order', link: '/guide/providers' },
          { text: 'Data licensing', link: '/guide/data-licensing' },
          { text: 'MCP for assistants', link: '/guide/mcp' },
          { text: 'Pulse', link: '/guide/pulse' },
          { text: 'Terraform (TerraLink)', link: '/guide/terralink' },
        ],
      },
      {
        text: 'Operators',
        items: [
          { text: 'Installation', link: '/operators/install' },
          { text: 'Configuration', link: '/operators/configuration' },
          { text: 'Security', link: '/operators/security' },
          { text: 'Backup and restore', link: '/operators/backup' },
          { text: 'Upgrading', link: '/operators/upgrade' },
        ],
      },
      {
        text: 'Reference',
        items: [
          { text: 'HTTP API', link: '/reference/api' },
          { text: 'Integrations', link: '/reference/integrations' },
          { text: 'MCP tools', link: '/guide/mcp#tools' },
          { text: 'Configuration', link: '/operators/configuration#reference' },
          { text: 'Events', link: '/reference/events' },
        ],
      },
      {
        text: 'Development',
        items: [
          { text: 'Building and testing', link: '/development/testing' },
          { text: 'Architecture', link: '/development/architecture' },
          { text: 'Contributing', link: '/development/contributing' },
          { text: 'Publishing the site', link: '/development/publishing' },
          { text: 'Release notes', link: '/development/changelog' },
        ],
      },
    ],
    outline: { level: [2, 3] },
    socialLinks: [{ icon: 'github', link: repo }],
    search: { provider: 'local' },
    footer: { message: 'Apache-2.0' },
  },
});
