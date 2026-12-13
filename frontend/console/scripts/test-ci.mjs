#!/usr/bin/env node
// Runs the stable frontend CI test slice (`npm run test:ci`).
//
// The files are listed in tests/ci-tests.txt, one path per line in byte order
// (`LC_ALL=C sort`), so two branches that each add a test touch different lines and do
// not conflict. A test that is not listed does not run in CI.
//
//   node scripts/test-ci.mjs          check the list, then run the tests
//   node scripts/test-ci.mjs --list   check the list and print it

import { spawnSync } from 'node:child_process'
import { existsSync, readFileSync, realpathSync, statSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

export const LIST_FILE = 'tests/ci-tests.txt'

// parseTestList returns the paths in the list text, skipping blank lines and
// lines that start with '#'.
export function parseTestList(text) {
  return text
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter((line) => line !== '' && !line.startsWith('#'))
}

// checkTestList returns one problem per bad entry: a path outside tests/, a
// path listed twice, a path out of sorted order, or a file that does not
// exist (`exists` is asked with the path as written). An empty array means
// the list is good.
export function checkTestList(paths, exists) {
  const problems = []
  const seen = new Set()
  let previous = ''
  for (const entry of paths) {
    if (!entry.startsWith('tests/') || !entry.endsWith('.test.ts') || entry.includes('..')) {
      problems.push(`${entry}: not a tests/*.test.ts path`)
    }
    if (seen.has(entry)) {
      problems.push(`${entry}: listed twice`)
    } else if (previous !== '' && entry < previous) {
      problems.push(`${entry}: out of sorted order (comes after ${previous})`)
    }
    if (!exists(entry)) {
      problems.push(`${entry}: file does not exist`)
    }
    seen.add(entry)
    if (entry > previous) previous = entry
  }
  return problems
}

function main(argv) {
  const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
  const paths = parseTestList(readFileSync(path.join(root, LIST_FILE), 'utf8'))
  const problems = checkTestList(paths, (entry) => {
    const full = path.join(root, entry)
    return existsSync(full) && statSync(full).isFile()
  })
  if (problems.length > 0) {
    console.error(`${LIST_FILE} has problems:`)
    for (const problem of problems) console.error(`  ${problem}`)
    if (problems.some((problem) => problem.includes('out of sorted order'))) {
      console.error('Keep the list in byte order, as `LC_ALL=C sort` gives it; a plain `sort` in a')
      console.error('language locale puts some lines elsewhere (focusTemplates before focusTemplateEdit).')
    }
    return 1
  }
  if (paths.length === 0) {
    console.error(`${LIST_FILE} lists no tests`)
    return 1
  }
  if (argv.includes('--list')) {
    console.log(paths.join('\n'))
    return 0
  }
  const result = spawnSync(process.execPath, ['--experimental-strip-types', '--test', ...paths], {
    cwd: root,
    stdio: 'inherit',
  })
  if (result.error) {
    console.error(result.error.message)
    return 1
  }
  return result.status ?? 1
}

// Run only when started as a script (not when a test imports this module).
// Real paths, because the script may be started through a symlinked folder.
if (process.argv[1] && realpathSync(process.argv[1]) === realpathSync(fileURLToPath(import.meta.url))) {
  process.exit(main(process.argv.slice(2)))
}
