const { test } = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { join } = require('node:path');

const css = readFileSync(join(__dirname, '../site/styles.css'), 'utf8');
const tokens = block => Object.fromEntries([...block.matchAll(/--([\w-]+):\s*#([\da-f]{6});/gi)].map(([, name, hex]) => [name, hex]));
const blocks = [...css.matchAll(/(:root[^{}]*)\{([^}]+)\}/g)];
const palettes = [
  ['light', false], ['dark', false], ['light', true], ['dark', true],
].map(([theme, safe]) => {
  const colors = {};
  for (const [, selector, body] of blocks) {
    if (selector.includes('data-theme="dark"') && theme !== 'dark') continue;
    if (selector.includes('data-color-safe="true"') && !safe) continue;
    Object.assign(colors, tokens(body));
  }
  return {name: `${theme}${safe ? ' color-safe' : ''}`, colors};
});
function luminance(hex) {
  return hex.match(/../g).map(value => parseInt(value, 16) / 255)
    .map(value => value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4)
    .reduce((sum, value, index) => sum + value * [0.2126, 0.7152, 0.0722][index], 0);
}

for (const {name, colors} of palettes) {
  for (const [foreground, background] of [
    ['ink', 'bg'], ['muted', 'bg'], ['muted', 'sink'], ['accent', 'bg'], ['accent', 'mark'],
    ['code-ink', 'code-bg'], ['code-muted', 'code-bg'], ['code-num', 'code-bg'],
    ['code-num', 'code-mark'], ['code-keyword', 'code-bg'], ['code-string', 'code-bg'],
  ]) {
    test(`${name}: ${foreground} on ${background} meets AA text contrast`, () => {
      const values = [luminance(colors[foreground]), luminance(colors[background])].sort((a, b) => b - a);
      const ratio = (values[0] + 0.05) / (values[1] + 0.05);
      assert.ok(ratio >= 4.5, `contrast ${ratio.toFixed(2)}:1 is below 4.5:1`);
    });
  }
}
