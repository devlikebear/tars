// The two-column board's components use only design tokens app.css
// defines: an undefined custom property with no fallback computes to
// nothing (a menu with no background floated its items over the board).
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const defined = new Set([...readFileSync('src/app.css', 'utf8').matchAll(/(--[a-z0-9-]+)\s*:/gi)].map((m) => m[1]))

const files = [
  'src/components/focus/FocusBoardDetail.svelte',
  'src/components/focus/FocusHome.svelte',
  'src/components/focus/FocusMainInput.svelte',
  'src/components/focus/FocusNav.svelte',
]

test('the board components use only defined tokens', () => {
  for (const file of files) {
    const text = readFileSync(file, 'utf8')
    // A component may set a property of its own (--tint) and read it.
    const own = new Set([...text.matchAll(/(--[a-z0-9-]+)\s*:/gi)].map((m) => m[1]))
    const unknown = [...text.matchAll(/var\((--[a-z0-9-]+)\s*([,)])/gi)]
      .filter((m) => m[2] === ')' && !defined.has(m[1]) && !own.has(m[1]))
      .map((m) => m[1])
    assert.deepEqual([...new Set(unknown)], [], file)
  }
})
