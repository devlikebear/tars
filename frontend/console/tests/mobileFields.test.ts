// The phone app's fields (iOS Simulator check, 2026-12-07): iOS WebKit zooms
// the page into a focused field whose font is below 16px, and the New
// screen's controls must be named by their own visible text, not a URL or
// "on".
//
// jsdom ignores !important and specificity when it computes styles, so the
// 16px floor is proven from the cascade instead: one !important rule in
// mobile.css, nothing in the phone bundle that could outrank it, and the
// desktop console never loading it. The names are read from the New screen
// mounted in jsdom.
import test from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { JSDOM } from 'jsdom'

import { hiddenWordsIn } from '../src/lib/easy.ts'
import { mobileAppEn, mobileAppKo } from '../src/i18n/sections/mobileApp.ts'
import { phoneEn, phoneKo } from '../src/i18n/sections/phone.ts'

const consoleRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const src = (path: string) => resolve(consoleRoot, 'src', path)

// importGraph lists every file reachable from an entry through relative
// imports (static, side-effect, re-export and dynamic).
function importGraph(entry: string): Set<string> {
  const seen = new Set<string>()
  const queue = [entry]
  while (queue.length > 0) {
    const file = queue.pop() as string
    if (seen.has(file)) continue
    seen.add(file)
    if (file.endsWith('.css')) continue
    // Comments mention imports too; leave out whole comment lines and blocks.
    const text = readFileSync(file, 'utf8')
      .replace(/\/\*[\s\S]*?\*\//g, '')
      .replace(/^\s*\/\/.*$/gm, '')
    const specifiers = [
      ...text.matchAll(/(?:\bfrom\s*|\bimport\s*\(?\s*)['"](\.{1,2}\/[^'"]+)['"]/g),
    ].map((m) => m[1])
    for (const spec of specifiers) {
      const base = resolve(dirname(file), spec)
      const found = [base, `${base}.ts`, `${base}.svelte`, `${base}.js`, join(base, 'index.ts')].find(
        (candidate) => existsSync(candidate) && statSync(candidate).isFile(),
      )
      assert.ok(found, `cannot resolve ${spec} from ${file}`)
      // Images and other assets carry no styles or imports.
      if (/\.(ts|svelte|js|css)$/.test(found)) queue.push(found)
    }
  }
  return seen
}

const phoneFiles = importGraph(src('mobile/main.ts'))

// minimumPx reads the smallest size a font-size value can compute to:
// `Npx`, `Nrem` (16px root) or `max(...)` of those and other terms.
function minimumPx(value: string): number {
  const size = (term: string): number => {
    const m = term.trim().match(/^([\d.]+)(px|rem)$/)
    if (!m) return Number.NEGATIVE_INFINITY
    return Number(m[1]) * (m[2] === 'rem' ? 16 : 1)
  }
  const max = value.match(/^max\((.*)\)$/)
  if (max) return Math.max(...max[1].split(',').map(size))
  return size(value)
}

test('mobile.css holds every input, textarea and select at 16px or more, above any scoped rule', () => {
  assert.ok(phoneFiles.has(src('mobile/mobile.css')), 'the phone bundle loads mobile.css')
  const css = readFileSync(src('mobile/mobile.css'), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '')
  const floors = [...css.matchAll(/([^{}]+)\{([^}]*)\}/g)].filter(([, selector, body]) => {
    const parts = selector.split(',').map((s) => s.trim())
    const decl = body.match(/font-size\s*:\s*([^;!]+?)\s*!important/)
    return ['input', 'textarea', 'select'].every((el) => parts.includes(el)) && decl !== null && minimumPx(decl[1]) >= 16
  })
  assert.equal(floors.length, 1, 'one !important font-size rule for input, textarea and select with a 16px minimum')
  // Pinch zoom stays: the fix is never a locked viewport.
  const html = readFileSync(resolve(consoleRoot, 'mobile.html'), 'utf8')
  assert.doesNotMatch(html, /maximum-scale|user-scalable/)
})

test('nothing in the phone bundle can outrank the 16px floor on a field', () => {
  const offenders: string[] = []
  for (const file of phoneFiles) {
    if (file === src('mobile/mobile.css')) continue
    const text = readFileSync(file, 'utf8')
    let styles = ''
    if (file.endsWith('.css')) styles = text
    if (file.endsWith('.svelte')) {
      styles = [...text.matchAll(/<style[^>]*>([\s\S]*?)<\/style>/g)].map((m) => m[1]).join('\n')
      // An inline style or style: directive on a field beats any sheet.
      for (const tag of text.matchAll(/<(input|textarea|select)\b[^>]*>/g)) {
        if (/style(:font|=["'{][^>]*font)/.test(tag[0])) offenders.push(`${file}: inline font on <${tag[1]}>`)
      }
    }
    for (const m of styles.matchAll(/font(?:-size)?\s*:[^;}]*!important/g)) offenders.push(`${file}: ${m[0]}`)
  }
  assert.deepEqual(offenders, [])
})

test('the desktop console never loads the phone-only rule', () => {
  const desktopFiles = importGraph(src('main.ts'))
  assert.ok(desktopFiles.size > 50, 'the walk reached the console')
  assert.ok(!desktopFiles.has(src('mobile/mobile.css')))
})

test('the New screen calls a desk a computer, like the other phone screens', () => {
  assert.equal(mobileAppEn.newTask.computerLabel, 'Computer')
  assert.equal(mobileAppKo.newTask.computerLabel, '컴퓨터')
  // The same word as the Computers tab.
  assert.ok(phoneEn.computers.title.startsWith(mobileAppEn.newTask.computerLabel))
  assert.equal(phoneKo.computers.title, mobileAppKo.newTask.computerLabel)
  for (const text of [mobileAppEn.newTask.computerLabel, mobileAppKo.newTask.computerLabel]) {
    assert.deepEqual(hiddenWordsIn(text), [])
  }
  assert.ok(!('desktopLabel' in mobileAppEn), 'the old "Desktop" label is gone')
})

// --- The New screen, mounted --------------------------------------------

type NewScreen = {
  mount: (component: unknown, options: { target: Element; props: Record<string, unknown> }) => unknown
  unmount: (instance: unknown) => void
  flushSync: () => void
  NewTaskView: unknown
  setLocale: (locale: 'en' | 'ko') => void
}

// The component's own imports omit file extensions, as Vite allows, so it
// is bundled for the browser the way the phone bundle is, then imported.
async function loadNewScreen(): Promise<NewScreen> {
  const { build } = await import('vite')
  const { svelte } = await import('@sveltejs/vite-plugin-svelte')
  const entry = `
    export { mount, unmount, flushSync } from 'svelte'
    export { default as NewTaskView } from ${JSON.stringify(src('mobile/NewTaskView.svelte'))}
    export { setLocale } from ${JSON.stringify(src('i18n/index.ts'))}
  `
  const result = await build({
    configFile: false,
    root: consoleRoot,
    logLevel: 'silent',
    plugins: [
      svelte({ compilerOptions: { css: 'injected' } }),
      { name: 'new-screen-entry', resolveId: (id: string) => (id === 'new-screen-entry' ? '\0new-screen-entry' : null), load: (id: string) => (id === '\0new-screen-entry' ? entry : null) },
    ],
    resolve: { conditions: ['browser'] },
    build: {
      write: false,
      minify: false,
      rollupOptions: {
        input: 'new-screen-entry',
        // Keep the entry's exports: they are what the test calls.
        preserveEntrySignatures: 'strict',
        output: { format: 'es', codeSplitting: false },
      },
    },
  })
  const outputs = Array.isArray(result) ? result : [result]
  const chunk = outputs.flatMap((o) => ('output' in o ? o.output : [])).find((o) => o.type === 'chunk' && o.isEntry)
  assert.ok(chunk && chunk.type === 'chunk')
  const dir = mkdtempSync(join(tmpdir(), 'tars-new-screen-'))
  const file = join(dir, 'new-screen.mjs')
  writeFileSync(file, chunk.code)
  try {
    return (await import(pathToFileURL(file).href)) as NewScreen
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

const dom = new JSDOM('<!doctype html><html><body></body></html>', { url: 'https://phone.invalid/' })
const globals = globalThis as Record<string, unknown>
// The browser globals Svelte's client runtime reads, from jsdom's window;
// Node's own globals (setTimeout, URL, fetch, ...) stay.
const jsdomWindow = dom.window as unknown as Record<string, unknown>
for (const key of Object.getOwnPropertyNames(dom.window)) {
  if (key in globals && key !== 'navigator') continue
  Object.defineProperty(globalThis, key, { value: jsdomWindow[key], configurable: true, writable: true })
}
globals.window = dom.window

const screen = await loadNewScreen()

// accessibleName follows the parts of the name computation these controls
// use: aria-labelledby, then aria-label, then a wrapping or for= label.
function accessibleName(el: Element): string {
  const doc = el.ownerDocument
  const ids = el.getAttribute('aria-labelledby')
  if (ids) return ids.split(/\s+/).map((id) => doc.getElementById(id)?.textContent ?? '').join(' ').replace(/\s+/g, ' ').trim()
  const label = el.getAttribute('aria-label')
  if (label) return label.trim()
  const wrapping = el.closest('label') ?? (el.id ? doc.querySelector(`label[for="${el.id}"]`) : null)
  return (wrapping?.textContent ?? '').replace(/\s+/g, ' ').trim()
}

function byRole(root: Element, role: 'radio' | 'checkbox' | 'switch'): Array<{ el: HTMLInputElement; name: string }> {
  return [...root.querySelectorAll('input')]
    .filter((el) => (el.getAttribute('role') ?? el.type) === role)
    .map((el) => ({ el: el as HTMLInputElement, name: accessibleName(el) }))
}

function getByRole(root: Element, role: 'radio' | 'checkbox' | 'switch', name: string): HTMLInputElement {
  const found = byRole(root, role).filter((c) => c.name === name)
  assert.equal(found.length, 1, `one ${role} named "${name}" (found: ${JSON.stringify(byRole(root, role).map((c) => c.name))})`)
  return found[0].el
}

async function settle() {
  for (let i = 0; i < 5; i++) {
    await new Promise((r) => setTimeout(r, 0))
    screen.flushSync()
  }
}

async function mountNew(locale: 'en' | 'ko', online: Array<{ id: string; name: string }>) {
  screen.setLocale(locale)
  const target = document.createElement('div')
  document.body.append(target)
  const api = {
    folders: async () => ({ goalMode: true, folders: [
      { path: '/code/app', name: 'app', exists: true },
      { path: '/code/docs', name: 'docs', exists: true },
    ] }),
    templates: async () => [],
    create: async () => ({ session_id: 's1' }),
  }
  const instance = screen.mount(screen.NewTaskView, {
    target,
    props: {
      api,
      ideas: { ideas: [] },
      online: online.map((d) => ({ ...d, baseURL: d.id, token: 't', deviceID: 'dev', pairedAt: '2026-12-07T00:00:00Z' })),
      readiness: {},
      onOpen: () => {},
      onNotice: () => {},
    },
  })
  await settle()
  return { target, close: () => { screen.unmount(instance); target.remove() } }
}

test('the New screen names each computer, folder and the goal-mode switch by its visible text', async () => {
  const { target, close } = await mountNew('en', [{ id: 'https://demo-desk.invalid', name: 'Demo desk' }])
  try {
    assert.equal(target.querySelector('legend')?.textContent, 'Computer')
    const desk = getByRole(target, 'radio', 'Demo desk')
    assert.ok(desk.checked, 'the one computer is picked')
    assert.ok(!desk.outerHTML.includes('demo-desk.invalid'), 'the URL is not exposed on the radio')
    getByRole(target, 'checkbox', 'app')
    getByRole(target, 'checkbox', 'docs')
    getByRole(target, 'switch', mobileAppEn.newTask.goalMode)
    for (const role of ['radio', 'checkbox', 'switch'] as const) {
      for (const { el, name } of byRole(target, role)) {
        // A wrapping <label> names the control by the spec, yet iOS read the
        // radio's value and "on" for these: each points at its text itself.
        const labelledBy = el.getAttribute('aria-labelledby') ?? ''
        assert.ok(labelledBy && document.getElementById(labelledBy), `${role} "${name}" names itself with aria-labelledby`)
        assert.notEqual(name, 'on')
        assert.doesNotMatch(name, /^https?:/)
      }
    }
  } finally {
    close()
  }
})

test('two computers each get their own name, and in Korean the header says 컴퓨터', async () => {
  const { target, close } = await mountNew('ko', [
    { id: 'https://mac.invalid', name: 'Mac' },
    { id: 'https://mini.invalid', name: 'Mini' },
  ])
  try {
    assert.equal(target.querySelector('legend')?.textContent, '컴퓨터')
    const mac = getByRole(target, 'radio', 'Mac')
    getByRole(target, 'radio', 'Mini')
    mac.click()
    await settle()
    getByRole(target, 'checkbox', 'app')
    getByRole(target, 'switch', mobileAppKo.newTask.goalMode)
  } finally {
    close()
    screen.setLocale('en')
  }
})
