import test from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

import { checkTestList, parseTestList, LIST_FILE } from '../scripts/test-ci.mjs'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const present = (files: string[]) => (entry: string) => files.includes(entry)

test('parseTestList skips blank lines and comments', () => {
  assert.deepEqual(parseTestList('# stable tests\n\ntests/a.test.ts\r\n  tests/b.test.ts  \n'), [
    'tests/a.test.ts',
    'tests/b.test.ts',
  ])
})

test('checkTestList accepts a sorted list of existing files', () => {
  const files = ['tests/a.test.ts', 'tests/b.test.ts']
  assert.deepEqual(checkTestList(files, present(files)), [])
})

test('checkTestList reports a missing file', () => {
  const problems = checkTestList(['tests/a.test.ts', 'tests/gone.test.ts'], present(['tests/a.test.ts']))
  assert.deepEqual(problems, ['tests/gone.test.ts: file does not exist'])
})

test('checkTestList reports a file listed twice', () => {
  const files = ['tests/a.test.ts', 'tests/b.test.ts']
  const problems = checkTestList(['tests/a.test.ts', 'tests/b.test.ts', 'tests/a.test.ts'], present(files))
  assert.deepEqual(problems, ['tests/a.test.ts: listed twice'])
})

test('checkTestList reports a list out of sorted order', () => {
  const files = ['tests/a.test.ts', 'tests/b.test.ts', 'tests/c.test.ts']
  const problems = checkTestList(['tests/a.test.ts', 'tests/c.test.ts', 'tests/b.test.ts'], present(files))
  assert.deepEqual(problems, ['tests/b.test.ts: out of sorted order (comes after tests/c.test.ts)'])
})

test('checkTestList reports a path that is not a test under tests/', () => {
  const problems = checkTestList(['src/lib/a.ts', 'tests/../x.test.ts'], () => true)
  assert.deepEqual(problems, ['src/lib/a.ts: not a tests/*.test.ts path', 'tests/../x.test.ts: not a tests/*.test.ts path'])
})

test('the real CI test list is valid and includes this test', () => {
  const paths = parseTestList(readFileSync(path.join(root, LIST_FILE), 'utf8'))
  assert.deepEqual(checkTestList(paths, (entry: string) => existsSync(path.join(root, entry))), [])
  assert.ok(paths.includes('tests/ciTestList.test.ts'))
})
