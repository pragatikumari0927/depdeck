const assert = require('node:assert/strict');
const { spawn, spawnSync } = require('node:child_process');
const { mkdir, mkdtemp, readFile, rm, writeFile } = require('node:fs/promises');
const { tmpdir } = require('node:os');
const path = require('node:path');
const { setTimeout: delay } = require('node:timers/promises');
const { pathToFileURL } = require('node:url');

const [chrome] = process.argv.slice(2);
assert.ok(chrome, 'Usage: node scripts/verify-deck-reflow.cjs <Chromium executable>');
const repo = path.resolve(__dirname, '..');
const npmGroups = {
  '': ['runtime-legendary', 'vite', "<script>alert('fixture')</script>", 'development-epic', 'development-unknown', 'optional-rare', 'optional-unknown'],
  dependencies: ['runtime-legendary', 'vite', "<script>alert('fixture')</script>"],
  devDependencies: ['development-epic', 'development-unknown'],
  optionalDependencies: ['optional-rare', 'optional-unknown'],
};
const npmAtlas = { Legendary: '1 Card', Epic: '1 Card', Rare: '1 Card', Common: '1 Card', Unknown: '3 Cards' };
const npmWeight = {
  heading: 'Package weight',
  coverage: '3 of 7 known · 4 unavailable',
  rows: [['optional-rare', '512 KiB'], ['runtime-legendary', '240 KiB'], ['vite', '0 B']],
};

const cargoGroups = {
  normal: ["<script>alert('fixture')</script>", 'codec', 'vite'],
  dev: ['local-tests', 'test-utils'],
  build: ['build-codec', 'generator'],
};
const cargoWeight = {
  heading: 'Package weight',
  coverage: '3 of 7 Cards measured · 2 distinct crate versions',
  rows: [['serde', '240 KiB'], ['vite', '0 B']],
};

function makeFixture(mode) {
  const args = ['run', './scripts/browser-fixture'];
  if (mode) args.push(mode);
  const result = spawnSync('go', args, {
    cwd: repo,
    encoding: 'buffer',
    maxBuffer: 4 * 1024 * 1024,
    windowsHide: true,
  });
  assert.equal(result.status, 0, `Go fixture renderer failed:\n${result.stderr?.toString() ?? ''}`);
  return result.stdout;
}

async function checkBrowser(mode, rootNameStyle) {
  const grouped = mode === '--workspaces';
  const weighted = mode === '--cargo-weights';
  const cargo = mode === '--cargo' || weighted;
  const expected = cargo ? { '': Object.values(cargoGroups).flat(), ...cargoGroups } : npmGroups;
  const expectedAtlas = cargo ? { Cards: '7', Runtime: '3', Development: '2', Build: '2' } : npmAtlas;
  const expectedWeight = cargo ? (weighted ? cargoWeight : null) : (grouped ? null : npmWeight);
  const appendix = mode === '--appendix';
  console.log(mode || 'Single-Roster Deck');
  const profile = await mkdtemp(path.join(tmpdir(), 'depdeck-browser-'));
  const firstDeck = path.join(profile, 'deck.html');
  const first = makeFixture(mode);
  const second = makeFixture(mode);
  assert.deepEqual(first, second, 'identical fixture assessments must produce identical HTML bytes');
  await writeFile(firstDeck, first);

  const browserProfile = path.join(profile, 'chromium-profile');
  await mkdir(browserProfile);
  const browserArgs = [
    '--headless', '--remote-debugging-port=0', '--disable-background-networking',
    '--disable-crash-reporter', '--disable-breakpad', '--no-first-run',
    '--disable-extensions', '--disable-default-apps',
    '--user-data-dir=' + browserProfile, 'about:blank',
  ];
  if (process.env.DEPDECK_CHROMIUM_NO_SANDBOX === '1') browserArgs.push('--no-sandbox');
  const browser = spawn(chrome, browserArgs, { windowsHide: true, stdio: ['ignore', 'ignore', 'pipe'] });
  let browserDiagnostics = '';
  browser.stderr.setEncoding('utf8');
  browser.stderr.on('data', chunk => { browserDiagnostics += chunk; });
  const stopped = new Promise(resolve => {
    browser.once('error', resolve);
    browser.once('exit', resolve);
  });
  let socket;
  try {
    let page;
    for (let attempt = 0; attempt < 120 && !page; attempt++) {
      try {
        const portFile = await readFile(path.join(browserProfile, 'DevToolsActivePort'), 'utf8');
        const port = portFile.split('\n')[0];
        const response = await fetch('http://127.0.0.1:' + port + '/json/list', { signal: AbortSignal.timeout(1000) });
        page = (await response.json()).find(item => item.type === 'page');
      } catch {
        await delay(100);
      }
    }
    assert.ok(page, 'Chromium DevTools did not start. ' + browserDiagnostics);
    socket = new WebSocket(page.webSocketDebuggerUrl);
    await new Promise((resolve, reject) => {
      socket.addEventListener('open', resolve, { once: true });
      socket.addEventListener('error', reject, { once: true });
    });
    const pending = new Map();
    const requests = [];
    const failedRequests = [];
    const requestURLs = new Map();
    let id = 0;
    socket.addEventListener('message', ({ data }) => {
      const message = JSON.parse(data);
      if (message.method === 'Network.requestWillBeSent') {
        requests.push(message.params.request.url);
        requestURLs.set(message.params.requestId, message.params.request.url);
      }
      if (message.method === 'Network.loadingFailed') failedRequests.push(requestURLs.get(message.params.requestId));
      pending.get(message.id)?.(message);
    });
    async function send(method, params = {}) {
      const request = { id: ++id, method, params };
      let timer;
      try {
        const message = await new Promise((resolve, reject) => {
          timer = setTimeout(() => reject(new Error(method + ' timed out')), 10000);
          pending.set(request.id, resolve);
          socket.send(JSON.stringify(request));
        });
        assert.ok(!message.error, JSON.stringify(message.error));
        return message.result;
      } finally {
        clearTimeout(timer);
        pending.delete(request.id);
      }
    }
    async function evaluate(expression) {
      const result = await send('Runtime.evaluate', { expression, returnByValue: true });
      assert.ok(!result.exceptionDetails, JSON.stringify(result.exceptionDetails));
      return result.result.value;
    }
    async function clickFilter(tag) {
      const encoded = JSON.stringify(tag);
      await evaluate('[...document.querySelectorAll(".filters button")].find(button => button.getAttribute("data-filter") === ' + encoded + ').click()');
    }
    async function activeAtlas() {
      if (cargo) {
        return evaluate(`Object.fromEntries([...document.querySelectorAll(".summary dt")].map(dt =>
          [dt.textContent, dt.nextElementSibling.textContent]))`);
      }
      return evaluate('Object.fromEntries([...document.querySelectorAll(".atlas-row")].map(row => [row.dataset.rarity, row.querySelector(".atlas-count").textContent.trim()]))');
    }
    async function checkWeight(scenario) {
      const weight = await evaluate(`(() => {
        const section = document.querySelector(".weight");
        if (!section) return null;
        const text = node => node?.checkVisibility() && node.textContent.trim();
        return {
          heading: text(section.querySelector("#weight-heading")),
          coverage: text(section.querySelector(".weight-coverage")),
          rows: [...section.querySelectorAll("ol > li")].map(row =>
            [text(row.querySelector("bdi")), text(row.querySelector("data"))]),
        };
      })()`);
      assert.deepEqual(weight, expectedWeight, 'Package weight ' + scenario);
    }
    async function visibleNames() {
      return evaluate('[...document.querySelectorAll(".card:not([hidden]) .name")].map(node => node.textContent)');
    }

    await send('Network.enable');
    await send('Network.setBlockedURLs', { urls: ['http://*', 'https://*'] });
    const deckURL = pathToFileURL(firstDeck).href;
    const navigation = await send('Page.navigate', { url: deckURL });
    assert.ok(!navigation.errorText, navigation.errorText);
    for (let attempt = 0; attempt < 120; attempt++) {
      if (await evaluate('document.readyState === "complete" && Boolean(document.querySelector(".masthead"))')) break;
      await delay(50);
    }
    assert.equal(await evaluate('document.querySelectorAll(".card").length'), 7, 'fixture should contain seven Cards');
    const nameStyle = await evaluate(`(() => {
      const name = document.querySelector(".card ${grouped ? 'h4' : 'h3'}.name");
      const { fontFamily, fontSize, fontWeight } = getComputedStyle(name);
      return { fontFamily, fontSize, fontWeight };
    })()`);
    if (grouped) {
      assert.deepEqual(nameStyle, rootNameStyle, 'Workspace Card names must match single-Roster Card typography');
      const margins = await evaluate('[...document.querySelectorAll(".card h5")].map(h => getComputedStyle(h).marginBottom)');
      assert.ok(margins.length && margins.every(margin => margin === '0px'), 'Workspace Card subheadings have no bottom margin');
    }
    assert.deepEqual(await activeAtlas(), expectedAtlas, 'Atlas counts must match the complete assessed Deck');
    await checkWeight('on load');
    if (!grouped) {
      assert.deepEqual(await visibleNames(), cargo ? expected[''] : [...expected['']].sort(), 'weight ranking preserves Card order');
    }
    if (cargo) {
      assert.ok(first.length <= 2 * 1024 * 1024, 'Cargo HTML size limit');
      assert.equal(await evaluate('document.querySelector("#summary-heading").textContent'), 'Cargo Atlas');
      assert.equal(await evaluate('document.querySelectorAll(".cargo-card").length'), 7);
      assert.equal(await evaluate('document.querySelectorAll("[data-rarity], .rarity-seal, .flavor, .atlas-row").length'), 0);
      const cards = await evaluate(`[...document.querySelectorAll(".cargo-card")].map(card => {
        const art = card.querySelector(".package-art");
        return {
          role: card.querySelector(".rarity").textContent.trim(),
          fallback: art.getBBox().width > 0 && art.querySelector("use").getAttribute("href").startsWith("#art-fallback-"),
          stats: Object.fromEntries([...card.querySelectorAll(".stats dt")].map(dt =>
            [dt.textContent, dt.nextElementSibling.textContent.trim()])),
        };
      })`);
      assert.ok(cards.every(card => card.fallback), 'even the crate named vite uses generated artwork');
      assert.deepEqual(cards.map(card => card.role),
        ['Runtime', 'Runtime · Optional', 'Runtime', 'Development', 'Development', 'Build', 'Build']);
      assert.equal(cards[1].stats.Optional, 'Yes');
      assert.equal(cards[3].stats.Source, 'Local path');
      assert.equal(cards[4].stats.Target, 'cfg(unix)');
      assert.equal(cards[6].stats.Target, 'cfg(windows)');
      const sizes = cards.map(({ stats }) => [stats['Package contents'], stats['Compressed archive']]);
      if (weighted) {
        const missing = ['Unavailable', 'Unavailable'];
        const measured = ['240 KiB', '64 KiB'];
        assert.deepEqual(sizes, [missing, measured, ['0 B', '100 B'], missing, missing, measured, missing]);
      } else {
        assert.ok(sizes.flat().every(value => value === undefined), 'no measurements without opt-in');
      }
    } else {
      const sizes = await evaluate(`Object.fromEntries([...document.querySelectorAll(".card")].map(card => {
        const label = [...card.querySelectorAll(".stats dt")].find(dt => dt.textContent === "Package size (unpacked)");
        const value = label?.nextElementSibling;
        return [card.querySelector(".name").textContent, value?.matches("dd") && value.checkVisibility() && value.textContent];
      }))`);
      assert.equal(sizes['runtime-legendary'], '240 KiB');
      assert.equal(sizes['optional-rare'], '512 KiB');
      assert.equal(sizes.vite, '0 B');
      assert.equal(sizes['development-epic'], 'Unavailable');
      const packageArtwork = await evaluate('(() => {' +
        'const arts = [...document.querySelectorAll(".package-art")];' +
        'const curated = arts.find(art => art.dataset.artwork === "vite");' +
        'const fallback = arts.find(art => art.dataset.artwork === "generated");' +
        'return { curatedHref: curated?.querySelector("use")?.getAttribute("href"),' +
        'fallbackCount: arts.filter(art => art.dataset.artwork === "generated").length,' +
        'curatedBox: curated?.getBBox().width,' +
        'fallbackBox: fallback?.getBBox().width,' +
        'separateSeal: curated?.closest(".card")?.querySelector(".rarity-seal") !== null' +
        '};' +
      '})()');
      assert.equal(packageArtwork.curatedHref, '#art-vite', 'exact vite package uses curated artwork');
      assert.equal(packageArtwork.fallbackCount, 6, 'unsupported package identities use generated artwork');
      assert.ok(packageArtwork.curatedBox > 0 && packageArtwork.fallbackBox > 0,
        'curated and fallback artwork have visible geometry at Card size');
      assert.equal(packageArtwork.separateSeal, true, 'Rarity seal remains separate from package artwork');
      console.log('Curated Vite and fallback artwork rendered visibly beside separate Rarity seals: passed');
    }

    const semantics = await evaluate('(() => ({' +
      'main: document.querySelectorAll("main").length,' +
      'navigation: document.querySelector("[role=group][aria-label=\\"Filter Cards by dependency group\\"]") !== null,' +
      'buttons: [...document.querySelectorAll(".filters button")].map(button => ({name: button.textContent.trim(), type: button.type, pressed: button.getAttribute("aria-pressed")})),' +
      'headings: [...document.querySelectorAll("h1,h2,h3")].map(heading => heading.tagName)' +
    '}))()');
    assert.equal(semantics.main, 1, 'Deck has one main landmark');
    assert.equal(semantics.navigation, true, 'filters have an accessible group label');
    assert.deepEqual(semantics.buttons.map(button => button.name), ['All Cards', 'Runtime', 'Development', cargo ? 'Build' : 'Optional']);
    assert.ok(semantics.buttons.every(button => button.type === 'button'));
    assert.ok(semantics.headings.includes('H1') && semantics.headings.includes('H2') && semantics.headings.includes('H3'));

    const repositoryRows = await evaluate(`[...document.querySelectorAll('.stats dt')]
      .filter(label => label.textContent === 'GitHub repository')
      .map(label => [label.nextElementSibling.textContent.trim(), Boolean(label.closest('.card').querySelector('.notice'))])`);
    assert.deepEqual(repositoryRows, grouped ? [
      ['fixture/zero · 0 stars', false],
      ['fixture/offline · Stars unavailable', false],
    ] : [], 'only opted-in Cards show repository data and GitHub failures keep npm assessment intact');
    const hostile = await evaluate('({' +
      'name: [...document.querySelectorAll(".name")].find(node => node.textContent.includes("<script>"))?.textContent,' +
      'version: [...document.querySelectorAll(".version")].find(node => node.textContent.includes("<img"))?.textContent,' +
      'scripts: document.scripts.length,' +
      'injectedImages: [...document.images].filter(image => image.getAttribute("src") === "x").length' +
    '})');
    assert.equal(hostile.name, "<script>alert('fixture')</script>", 'hostile package name remains text');
    assert.ok(hostile.version.includes('<img src=x onerror=alert(1)>'), 'hostile declared version remains text');
    assert.equal(hostile.scripts, 1, 'only the static filter script exists');
    assert.equal(hostile.injectedImages, 0, 'hostile version did not create an image element');
    assert.ok(first.toString('utf8').includes('&lt;script&gt;alert(&#39;fixture&#39;)&lt;/script&gt;'), 'source HTML contains escaped hostile name');

    assert.equal(await evaluate('document.querySelectorAll(".appendix").length'), appendix ? 1 : 0);
    if (appendix) {
      assert.ok(first.length <= 512 * 1024);
      assert.deepEqual(await evaluate(`[...document.querySelectorAll(".appendix summary")].map(n => n.textContent)`),
        ['Peer requirements', 'Bundled declarations']);
      assert.equal(await evaluate('document.querySelectorAll(".appendix img").length'), 0);
      assert.equal(await evaluate('document.querySelector(".appendix dl").textContent.includes("<img src=x onerror=alert(2)>")'), true);
      assert.equal(await evaluate('document.querySelector(".appendix .warning").checkVisibility()'), true);
    }
    for (const [tag, names] of Object.entries(expected)) {
      if (appendix) {
        assert.equal(await evaluate('[...document.querySelectorAll(".appendix dt")].filter(n => n.checkVisibility()).length'), 3);
      }
      await clickFilter(tag);
      const actual = await visibleNames();
      assert.deepEqual([...actual].sort(), [...names].sort(), `visible Cards for filter ${tag || 'all'}`);
      assert.deepEqual(await activeAtlas(), expectedAtlas, `Atlas totals changed under filter ${tag || 'all'}`);
      await checkWeight('under filter ' + (tag || 'all'));
      assert.equal(await evaluate('document.querySelector(".filters [aria-pressed=\\"true\\"]").getAttribute("data-filter")'), tag);
      const visibleCount = names.length;
      assert.equal(await evaluate('document.getElementById("view-count").textContent'), `${visibleCount} of 7 in view`);
      assert.equal(await evaluate('([...document.querySelectorAll(".card")].every(card => card.hidden ? card.getBoundingClientRect().height === 0 : card.getBoundingClientRect().height > 0))'), true,
        `visible and hidden Cards have correct layout for filter ${tag || 'all'}`);
    }

    await clickFilter('');
    let focusedFilter = false;
    for (let attempt = 0; attempt < 24; attempt++) {
      await send('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9 });
      await send('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9 });
      focusedFilter = await evaluate('(() => { const el = document.activeElement; return Boolean(el?.matches(".filters button") && getComputedStyle(el).outlineStyle !== "none" && getComputedStyle(el).outlineWidth !== "0px"); })()');
      if (focusedFilter) break;
    }
    assert.equal(focusedFilter, true, 'keyboard navigation reaches a filter with a visible focus outline');

    if (appendix) {
      for (let i = 0; i < 12 && !await evaluate('document.activeElement.matches(".appendix summary")'); i++) {
        for (const type of ['keyDown', 'keyUp']) await send('Input.dispatchKeyEvent', { type, key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9 });
      }
      assert.equal(await evaluate('document.activeElement.matches(".appendix summary") && getComputedStyle(document.activeElement).outlineStyle !== "none"'), true);
      const enter = { key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13 };
      for (const open of [false, true]) {
        await send('Input.dispatchKeyEvent', { ...enter, type: 'keyDown', text: '\r' });
        await send('Input.dispatchKeyEvent', { ...enter, type: 'keyUp' });
        assert.equal(await evaluate('document.activeElement.closest("details").open'), open);
      }
      console.log('Appendix rows, escaping, warnings and keyboard disclosure: passed');
    }
    if (grouped) {
      assert.equal(await evaluate('document.querySelectorAll(".workspace-section").length'), 3);
      const local = await evaluate('(() => {' +
        'const card = [...document.querySelectorAll(".card")].find(item => item.textContent.includes("Local workspace reference"));' +
        'return {rarity: card.dataset.rarity, hasStats: Boolean(card.querySelector(".stats,.notice,.flavor"))};' +
      '})()');
      assert.deepEqual(local, {rarity: 'Unknown', hasStats: false}, 'local references have no npm statistics, warning, or Flavor');
      let focusedSection = false;
      for (let attempt = 0; attempt < 12; attempt++) {
        await send('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9 });
        await send('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9 });
        focusedSection = await evaluate('(() => { const el = document.activeElement; return Boolean(el?.matches(".workspace-nav a") && getComputedStyle(el).outlineStyle !== "none"); })()');
        if (focusedSection) break;
      }
      assert.ok(focusedSection, 'keyboard navigation reaches a workspace link with visible focus');
      await send('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13 });
      await send('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13 });
      assert.equal(await evaluate('location.hash'), '#workspace-section-1');
      assert.equal(await evaluate('document.activeElement.id'), 'workspace-section-1');
      console.log('Workspace sections and keyboard navigation: passed');
    }

    for (const width of [320, 390, 768, 1024, 1440]) {
      await send('Emulation.setDeviceMetricsOverride', { width, height: 1050, deviceScaleFactor: 1, mobile: false });
      for (const scale of [100, 200]) {
        const result = await evaluate('(() => {' +
          'document.documentElement.style.fontSize = ' + JSON.stringify(scale + '%') + ';' +
          'const root = document.documentElement;' +
          'const targets = document.querySelectorAll(".masthead, .masthead h1, .summary dt, .atlas-row, .weight, .weight-coverage, .weight li, .weight bdi, .weight data, .name, .stats dd, .notice, .workspace-section-heading, .appendix dt, .appendix dd, .appendix summary, .cargo-guide p, .cargo-card .resolved, .cargo-card .version");' +
          'return { width: root.clientWidth, scrollWidth: root.scrollWidth,' +
          'overflow: [...targets].filter(e => e.scrollWidth > e.clientWidth + 1).map(e => e.textContent.trim()) };' +
          '})()');
        const scenario = width + ' CSS px at ' + scale + '% text';
        assert.equal(result.scrollWidth, result.width, 'Document overflow at ' + scenario);
        assert.deepEqual(result.overflow, [], 'Content clipped at ' + scenario);
        if (cargo && process.env.DEPDECK_SCREENSHOT_DIR && scale === 100 && (width === 390 || width === 1440)) {
          const dir = process.env.DEPDECK_SCREENSHOT_DIR;
          await mkdir(dir, { recursive: true });
          const height = await evaluate('document.documentElement.scrollHeight');
          const { data } = await send('Page.captureScreenshot', {
            format: 'png', captureBeyondViewport: true, clip: { x: 0, y: 0, width, height, scale: 1 },
          });
          await writeFile(path.join(dir, mode.slice(2) + '-' + width + '.png'), Buffer.from(data, 'base64'));
        }
        console.log(scenario + ': passed');
      }
    }
    await send('Emulation.setEmulatedMedia', { features: [
      { name: 'forced-colors', value: 'active' },
      { name: 'prefers-reduced-motion', value: 'reduce' },
    ] });
    await checkWeight('with forced colors and reduced motion');
    assert.equal(await evaluate('getComputedStyle(document.documentElement).scrollBehavior'), 'auto');
    assert.equal(await evaluate('getComputedStyle(document.querySelector(".filters [aria-pressed=true]")).borderStyle'), 'double',
      'forced colors distinguish the selected filter');
    // A resize alone misses the phone layout chosen when the file first opens.
    await send('Emulation.setDeviceMetricsOverride', { width: 390, height: 844, deviceScaleFactor: 1, mobile: false });
    await send('Page.reload');
    for (let attempt = 0; attempt < 120; attempt++) {
      if (await evaluate('document.readyState === "complete" && document.querySelector(".reference")?.open === false')) break;
      await delay(50);
    }
    assert.equal(await evaluate('document.querySelector(".reference")?.open'), false, 'phone starts with reference panels folded');
    assert.ok(await evaluate('document.querySelector(".summary").offsetHeight > 0'), 'collection counts remain visible');
    await evaluate('document.querySelector(".collection-jump").focus()');
    for (const [key, code, windowsVirtualKeyCode] of [['Tab', 'Tab', 9], [' ', 'Space', 32]]) {
      for (const type of ['keyDown', 'keyUp']) {
        await send('Input.dispatchKeyEvent', { type, key, code, windowsVirtualKeyCode });
      }
    }
    assert.ok(await evaluate('document.activeElement.matches(".reference summary:focus-visible")'), 'keyboard focus reaches the reference panels');
    const guide = cargo ? '.cargo-guide' : '.atlas-row';
    assert.ok(await evaluate(`document.querySelector("${guide}").checkVisibility()`), 'Space reveals the guide');
    await checkWeight('after opening the phone reference panels');
    await send('Emulation.setDeviceMetricsOverride', { width: 1024, height: 900, deviceScaleFactor: 1, mobile: false });
    assert.ok(await evaluate('document.activeElement.matches(".reference summary") && document.activeElement.checkVisibility()'),
      'resizing preserves the focused guide control');
    const finder = 'document.getElementById("find")';
    assert.ok(await evaluate(finder + '?.labels.length'), 'finder has a visible label');
    await evaluate(finder + '.focus()');
    await send('Input.insertText', { text: '<SCRIPT>' });
    assert.deepEqual(await evaluate('[...document.querySelectorAll(".card:not([hidden]) .name")].map(n => n.textContent)'),
      [hostile.name], 'search treats markup as literal text');
    if (cargo) {
      // Use the actual search input so filtering also exercises the input handler.
      const search = async text => {
        await evaluate(finder + '.select()');
        await send('Input.insertText', { text });
      };
      await search('SERDE');
      assert.deepEqual(await visibleNames(), ['codec', 'build-codec'], 'find a renamed crate in both roles');
      await clickFilter('build');
      assert.deepEqual(await visibleNames(), ['build-codec'], 'search intersects with the active role');
      await search('generator');
      assert.deepEqual(await visibleNames(), ['generator'], 'search by local name');
      await clickFilter('dev');
      assert.deepEqual(await visibleNames(), []);
      assert.equal(await evaluate('document.querySelector("#filter-empty").checkVisibility()'), true);
      assert.equal(await evaluate('document.querySelector("#view-count").textContent'), '0 of 7 in view');
      assert.deepEqual(await activeAtlas(), expectedAtlas);
      console.log('Cargo roles, crate aliases, artwork and measurement coverage: passed');
    }
    const external = requests.filter(url => url !== deckURL && !url.startsWith('data:'));
    const failedExternal = failedRequests.filter(url => url && /^https?:/i.test(url));
    assert.deepEqual(external, [], 'Deck attempted to load resources outside the HTML file');
    assert.deepEqual(failedExternal, [], 'Deck attempted blocked external requests');
    console.log('No external network requests: passed');
    console.log('Filters, Atlas totals, keyboard focus, semantics, hostile text, and deterministic output: passed');
    return nameStyle;
  } finally {
    socket?.close();
    browser.kill();
    await stopped;
    await rm(profile, { recursive: true, force: true, maxRetries: 6, retryDelay: 200 });
  }
}

async function main() {
  const rootNameStyle = await checkBrowser();
  for (const mode of ['--workspaces', '--appendix', '--cargo', '--cargo-weights']) {
    await checkBrowser(mode, rootNameStyle);
  }
}

main().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
