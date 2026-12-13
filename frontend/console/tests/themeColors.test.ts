import test from 'node:test'
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'

import { mermaidThemeVariables, terminalSearchDecorations, terminalTheme, themeColors } from '../src/lib/themeColors.ts'

const appCss = readFileSync(new URL('../src/app.css', import.meta.url), 'utf8')

function token(name: string): string {
  const match = new RegExp(`--${name}:\\s*([^;]+);`).exec(appCss)
  assert.ok(match, `app.css defines --${name}`)
  return match[1].trim().toLowerCase()
}

test('literal theme colors match the app.css tokens', () => {
  const pairs: [keyof typeof themeColors, string][] = [
    ['surfaceBase', 'surface-base'],
    ['surface', 'surface'],
    ['surfaceElevated', 'surface-elevated'],
    ['surfaceHover', 'surface-hover'],
    ['surfaceInset', 'surface-inset'],
    ['borderDefault', 'border-default'],
    ['borderStrong', 'border-strong'],
    ['textPrimary', 'text-primary'],
    ['textSecondary', 'text-secondary'],
    ['textTertiary', 'text-tertiary'],
    ['primary', 'primary'],
    ['primaryHover', 'primary-hover'],
    ['primaryContrast', 'primary-contrast'],
  ]
  for (const [key, name] of pairs) assert.equal(themeColors[key], token(name), key)
})

test('--primary-rgb is the same color as --primary', () => {
  const hex = token('primary').slice(1)
  const rgb = [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16)).join(', ')
  assert.equal(token('primary-rgb'), rgb)
})

test('canvas and mermaid colors are plain hex, never CSS variables', () => {
  for (const [name, value] of Object.entries({ ...terminalTheme, ...terminalSearchDecorations, ...mermaidThemeVariables })) {
    if (typeof value !== 'string') continue
    assert.match(value, /^#[0-9a-f]{6}$/i, `${name} must be #RRGGBB`)
  }
})

// The old amber accent must not creep back in as a literal.
test('no component hard-codes the retired amber accent', () => {
  const root = new URL('../src/', import.meta.url)
  const files = readdirSync(root, { recursive: true, encoding: 'utf8' }).filter((f) => /\.(svelte|css|ts)$/.test(f))
  for (const file of files) {
    const source = readFileSync(new URL(file, root), 'utf8')
    assert.doesNotMatch(source, /#e09145|224,\s*145,\s*69/i, file)
  }
})

test('muted labels and primary actions meet normal text contrast', () => {
  function luminance(name: string) {
    const hex = token(name).slice(1)
    return [0.2126, 0.7152, 0.0722].reduce((sum, weight, i) => {
      const channel = parseInt(hex.slice(i * 2, i * 2 + 2), 16) / 255
      return sum + weight * (channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4)
    }, 0)
  }
  for (const [light, dark] of [['text-tertiary', 'surface-elevated'], ['primary', 'primary-contrast'], ['primary-text', 'surface-hover']]) {
    assert.ok((luminance(light) + 0.05) / (luminance(dark) + 0.05) >= 4.5, light)
  }
})

test('published design colors match the console, including translucent fills over cards', () => {
  const read = (file: string) => readFileSync(new URL('../' + file, import.meta.url), 'utf8')
  const design = read('DESIGN.md')
  const tailwind = JSON.parse(read('tailwind.theme.json')).theme.extend.colors
  const tokens = JSON.parse(read('tokens.json')).color
  const surface = token('surface').slice(1)
  for (const [name, hex] of Object.entries(tailwind)) {
    let expected = token(name)
    if (expected.startsWith('rgba(')) {
      const channels = expected.slice(5, -1).split(',').map(Number)
      const alpha = channels[3]
      expected = '#' + channels.slice(0, 3).map((value, i) => {
        const bg = parseInt(surface.slice(i * 2, i * 2 + 2), 16)
        return Math.round(value * alpha + bg * (1 - alpha)).toString(16).padStart(2, '0')
      }).join('')
    }
    assert.equal(hex, expected, name)
    assert.equal(tokens[name].$value.hex, expected, name)
    assert.ok(design.includes(`  ${name}: "${expected}"`), name)
  }
})

test('browser and installed console use the base surface at launch', () => {
  const html = readFileSync(new URL('../index.html', import.meta.url), 'utf8')
  const manifest = JSON.parse(readFileSync(new URL('../public/manifest.webmanifest', import.meta.url), 'utf8'))
  const base = token('surface-base')
  assert.equal(manifest.background_color, base)
  assert.equal(manifest.theme_color, base)
  assert.ok(html.includes(`name="theme-color" content="${base}"`))
})
