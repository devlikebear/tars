import test from 'node:test'
import assert from 'node:assert/strict'

import { nextMenuIndex } from '../src/lib/popupMenu.ts'

test('arrow keys move through a menu and wrap; Home and End jump', () => {
  assert.equal(nextMenuIndex(-1, 3, 'ArrowDown'), 0)
  assert.equal(nextMenuIndex(0, 3, 'ArrowDown'), 1)
  assert.equal(nextMenuIndex(2, 3, 'ArrowDown'), 0)
  assert.equal(nextMenuIndex(-1, 3, 'ArrowUp'), 2)
  assert.equal(nextMenuIndex(0, 3, 'ArrowUp'), 2)
  assert.equal(nextMenuIndex(1, 3, 'Home'), 0)
  assert.equal(nextMenuIndex(1, 3, 'End'), 2)
  assert.equal(nextMenuIndex(1, 3, 'Tab'), null)
  assert.equal(nextMenuIndex(0, 0, 'ArrowDown'), null)
})
