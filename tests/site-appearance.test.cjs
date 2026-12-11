const { test } = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { join } = require('node:path');
const { runInNewContext } = require('node:vm');
const script = readFileSync(join(__dirname, '../site/theme.js'), 'utf8');

function setup(saved, dark = false, blocked = false) {
  const events = {};
  const root = {dataset: {}};
  const select = {addEventListener: (_, fn) => { events.select = fn; }};
  const checkbox = {addEventListener: (_, fn) => { events.checkbox = fn; }};
  let focused = false;
  const menu = {hidden: true, open: true, contains: target => target === select,
    querySelector: () => ({focus: () => { focused = true; }})};
  const media = {matches: dark, addEventListener: (_, fn) => { events.system = fn; }};
  const storage = {value: saved, getItem() { if (blocked) throw Error(); return this.value; },
    setItem(_, value) { if (blocked) throw Error(); this.value = value; }};
  runInNewContext(script, {
    matchMedia: () => media, localStorage: storage,
    window: {addEventListener: (name, fn) => { events[name] = fn; }},
    document: {documentElement: root, querySelector: selector => selector === '.appearance' ? menu : null,
      getElementById: id => id === 'theme-mode' ? select : checkbox,
      addEventListener: (name, fn) => { events[name] = fn; }},
  });
  return {events, root, select, checkbox, menu, media, storage, focused: () => focused};
}

test('applies saved preferences before DOM readiness, then initializes controls', () => {
  const app = setup('{"mode":"dark","safe":true}');
  assert.equal(app.root.dataset.theme, 'dark');
  assert.equal(app.root.dataset.colorSafe, 'true');
  app.events.DOMContentLoaded();
  assert.equal(app.menu.hidden, false);
  assert.equal(app.select.value, 'dark');
  assert.equal(app.checkbox.checked, true);
  app.select.value = 'light';
  app.events.select();
  assert.equal(app.root.dataset.theme, 'light');
  assert.deepEqual(JSON.parse(app.storage.value), {mode: 'light', safe: true});
});

test('system changes apply only when system mode is selected', () => {
  const app = setup(null, true);
  app.events.DOMContentLoaded();
  assert.equal(app.root.dataset.theme, 'dark');
  app.media.matches = false;
  app.events.system();
  assert.equal(app.root.dataset.theme, 'light');
  app.select.value = 'dark';
  app.events.select();
  app.events.system();
  assert.equal(app.root.dataset.theme, 'dark');
});

test('blocked, malformed, and invalid storage still allow changing appearance', () => {
  for (const [saved, blocked] of [['bad', false], ['{"mode":"invalid","safe":"true"}', false], [null, true]]) {
    const app = setup(saved, false, blocked);
    assert.equal(app.root.dataset.theme, 'light');
    assert.equal(app.root.dataset.colorSafe, 'false');
    app.events.DOMContentLoaded();
    app.checkbox.checked = true;
    app.events.checkbox();
    assert.equal(app.root.dataset.colorSafe, 'true');
  }
});

test('syncs other tabs and restores system defaults when storage is cleared', () => {
  const app = setup(null);
  app.events.DOMContentLoaded();
  app.storage.value = '{"mode":"dark","safe":true}';
  app.events.storage({key: 'unsuite.appearance.v1'});
  assert.equal(app.select.value, 'dark');
  assert.equal(app.checkbox.checked, true);
  app.storage.value = null;
  app.events.storage({key: null});
  assert.equal(app.select.value, 'system');
  assert.equal(app.checkbox.checked, false);
});

test('Escape closes the menu and returns focus; outside clicks dismiss it', () => {
  const app = setup(null);
  app.events.DOMContentLoaded();
  app.events.keydown({key: 'Escape'});
  assert.equal(app.menu.open, false);
  assert.equal(app.focused(), true);
  app.menu.open = true;
  app.events.click({target: app.select});
  assert.equal(app.menu.open, true);
  app.events.click({target: {}});
  assert.equal(app.menu.open, false);
});
