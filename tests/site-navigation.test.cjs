const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const {join} = require('node:path');
const {test} = require('node:test');
const {runInNewContext} = require('node:vm');

const script = readFileSync(join(__dirname, '../site/docs.js'), 'utf8');

function setup({state, blocked = false, wide = true, currentTop = 300} = {}) {
  const element = extra => ({listeners: {}, addEventListener(name, fn) { this.listeners[name] = fn; }, ...extra});
  const rules = element({dataset: {section: 'Rules'}, open: true});
  const manual = element({dataset: {section: 'Manual'}, open: true});
  const current = {
    closest: () => rules,
    getBoundingClientRect: () => ({top: 10 + currentTop - nav.scrollTop, bottom: 40 + currentTop - nav.scrollTop}),
  };
  const nav = element({
    scrollTop: 0,
    querySelector: selector => selector === '.doc-nav-label' ? {getBoundingClientRect: () => ({height: 40})} : current,
    querySelectorAll: () => [manual, rules],
    getBoundingClientRect: () => ({top: 10, bottom: 510}),
  });
  const menu = element({open: true});
  const media = element({matches: wide});
  const window = element({scrollTo() { throw new Error('must not scroll the article'); }});
  const document = element({
    querySelector: selector => selector === '.doc-nav' ? nav : menu,
    querySelectorAll: () => [],
  });
  let stored = typeof state === 'string' ? state : JSON.stringify(state ?? null);
  const sessionStorage = {
    getItem() { if (blocked) throw new Error('storage blocked'); return stored; },
    setItem(key, value) { if (blocked) throw new Error('storage blocked'); stored = value; },
  };
  const context = {document, window, sessionStorage, matchMedia: () => media};
  runInNewContext(script, context);
  return {nav, menu, media, rules, manual, window, document, context, saved: () => JSON.parse(stored)};
}

test('keeps sidebar position across document loads, without scrolling the article', () => {
  const first = setup();
  first.nav.scrollTop = 230;
  first.manual.open = false;
  first.window.listeners.pagehide();
  const second = setup({state: first.saved()});
  assert.equal(second.nav.scrollTop, 230);
  assert.equal(second.manual.open, false);
  assert.equal(second.rules.open, true);
});

test('restores disclosure preferences but always opens the active group', () => {
  const page = setup({state: {groups: {Manual: false, Rules: false}}});
  assert.equal(page.manual.open, false);
  assert.equal(page.rules.open, true);
  page.nav.listeners.click();
  assert.deepEqual(page.saved().groups, {Manual: false, Rules: true});
});

test('reveals an offscreen active link inside the sidebar only', () => {
  const page = setup({currentTop: 1200});
  assert.equal(page.nav.scrollTop, 730);
});

test('keeps the selected item below the sticky sidebar label', () => {
  const page = setup({currentTop: 100, state: {scroll: {desktop: 230}}});
  assert.equal(page.nav.scrollTop, 60);
});

test('works when storage is blocked, corrupt, or contains invalid scroll data', () => {
  for (const options of [{blocked: true}, {state: '{broken'}, {state: {scroll: {desktop: 'not a number'}}}]) {
    const page = setup({...options, currentTop: 1200});
    assert.equal(page.nav.scrollTop, 730);
    assert.doesNotThrow(() => page.window.listeners.pagehide());
  }
});

test('mobile menu opens at the current location and keeps desktop scroll separately', () => {
  const page = setup({wide: false, state: {scroll: {desktop: 230, compact: 80}}});
  assert.equal(page.menu.open, false);
  page.menu.open = true;
  page.menu.listeners.toggle();
  assert.equal(page.nav.scrollTop, 80);
  page.nav.scrollTop = 100;
  page.nav.listeners.click();
  assert.deepEqual(page.saved().scroll, {desktop: 230, compact: 100});
  page.media.matches = true;
  page.media.listeners.change();
  assert.equal(page.menu.open, true);
  assert.equal(page.nav.scrollTop, 230);
});

test('loading the script on a page without a sidebar is harmless', () => {
  assert.doesNotThrow(() => runInNewContext(script, {document: {querySelector: () => null}}));
});

test('the page outline follows the section being read', () => {
  const page = setup();
  const headings = [{top: 100}, {top: 500}].map(heading => ({...heading, getBoundingClientRect() { return {top: this.top}; }}));
  const links = headings.map((heading, index) => ({
    hash: '#section-' + index,
    attributes: {},
    setAttribute(name, value) { this.attributes[name] = value; },
    removeAttribute(name) { delete this.attributes[name]; },
  }));
  let refresh;
  page.window.IntersectionObserver = page.context.IntersectionObserver = class {
    constructor(callback) { refresh = callback; }
    observe() {}
  };
  page.document.querySelectorAll = () => links;
  page.document.getElementById = id => headings[Number(id.slice('section-'.length))];
  page.document.listeners.DOMContentLoaded();
  assert.equal(links[0].attributes['aria-current'], 'location');
  headings[0].top = -300;
  headings[1].top = 100;
  refresh();
  assert.equal(links[1].attributes['aria-current'], 'location');
  assert.equal(links[0].attributes['aria-current'], undefined);
});
