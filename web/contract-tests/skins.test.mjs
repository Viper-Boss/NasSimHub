import assert from 'node:assert/strict'
import { readFile, readdir } from 'node:fs/promises'
import test from 'node:test'

const folder = new URL('../src/styles/skins/', import.meta.url)

test('skin sheets never reach the classic interface', async () => {
  for (const name of (await readdir(folder)).filter(file => file.endsWith('.css'))) {
    const css = (await readFile(new URL(name, folder), 'utf8')).replace(/\/\*[\s\S]*?\*\//g, '')
    const scope = name === 'shared.css' ? /^html\[data-skin\]/ : new RegExp(`^html\\[data-skin="${name.slice(0, -4)}"\\]`)
    for (const [, selector] of css.matchAll(/(?:^|[{};])\s*([^{};@]+?)\s*\{/g)) {
      let depth = 0
      const parts = [...selector].reduce((all, char) => {
        if ('(['.includes(char)) depth++
        if (')]'.includes(char)) depth--
        if (char === ',' && !depth) all.push('')
        else all[all.length - 1] += char
        return all
      }, [''])
      for (const part of parts) assert.match(part.trim(), scope, `${name}: ${part.trim()}`)
    }
  }
})

test('skins define the same tokens in both modes and fonts stay on our origin', async () => {
  const tokens = body => [...body.matchAll(/(--(?:background|surface[\w-]*|text|muted|border|accent[\w-]*|on-accent)):/g)].map(match => match[1]).sort()
  for (const id of ['cards', 'night', 'signal']) {
    const css = await readFile(new URL(`${id}.css`, folder), 'utf8')
    const dark = css.match(new RegExp(`html\\[data-skin="${id}"\\] \\{([^}]+)`))[1]
    const light = css.match(new RegExp(`html\\[data-skin="${id}"\\]\\[data-theme="light"\\] \\{([^}]+)`))[1]
    assert.deepEqual(tokens(light), tokens(dark), id)
    assert.doesNotMatch(css, /https?:|data:/)
  }
  assert.match(await readFile(new URL('../vite.config.ts', import.meta.url), 'utf8'), /assetsInlineLimit[^\n]*woff2/)
})
