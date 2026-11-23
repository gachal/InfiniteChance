// 96 号票:画布 chrome 内联图标集的结构钉子(readFileSync 范式,组件无挂载
// 测试,GenerationComposer.panel.test.ts 同款)。钉八枚齐全、24 画布 + 1.5
// 描边 + currentColor、零硬编码色值、零 npm 依赖(现行纪律:不引图标库)。
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const iconsSource = readFileSync(
  fileURLToPath(new URL('./CanvasIcons.vue', import.meta.url)),
  'utf8',
)
// canvas-web 的包清单(本文件在 src/components/editor/ 下,上三级到包根)。
const packageJson = JSON.parse(
  readFileSync(fileURLToPath(new URL('../../../package.json', import.meta.url)), 'utf8'),
) as { dependencies: Record<string, string>; devDependencies: Record<string, string> }

/** 96 号票开工前 canvas/web 的全部依赖。日后的票若正当新增依赖,把名字
 * 加进这张清单;图标库、挂载测试库不在其列。 */
const KNOWN_DEPENDENCIES = [
  '@infinitechance/api',
  '@infinitechance/ui',
  '@vue-flow/background',
  '@vue-flow/controls',
  '@vue-flow/core',
  '@vue-flow/minimap',
  'three',
  'vue',
  'vue-router',
  '@types/three',
  '@vitejs/plugin-vue',
  'eslint',
  'eslint-plugin-vue',
  'typescript',
  'typescript-eslint',
  'vite',
  'vitest',
  'vue-eslint-parser',
  'vue-tsc',
]

/** 摘图标表里每一枚的名字与路径串(表体 = `const ICON_PATHS` 到 `} as const`)。 */
function iconTable(src: string): { name: string; paths: string[] }[] {
  const start = src.indexOf('const ICON_PATHS')
  expect(start).toBeGreaterThan(-1)
  const end = src.indexOf('} as const', start)
  expect(end).toBeGreaterThan(start)
  return [...src.slice(start, end).matchAll(/^\s+(\w+):\s*\[([^\]]*)\]/gm)].map((m) => ({
    name: m[1],
    paths: [...m[2].matchAll(/'([^']+)'/g)].map((p) => p[1]),
  }))
}

describe('CanvasIcons 内联图标集(96 号票)', () => {
  it('八枚齐全,名字与票面逐一对应,每枚至少一条以 M 起笔的路径', () => {
    const icons = iconTable(iconsSource)
    expect(icons.map((icon) => icon.name)).toEqual([
      'plus',
      'folder',
      'history',
      'upload',
      'fit',
      'minus',
      'map',
      'help',
    ])
    for (const icon of icons) {
      expect(icon.paths.length, icon.name).toBeGreaterThan(0)
      for (const d of icon.paths) {
        expect(d.startsWith('M'), `${icon.name}: ${d}`).toBe(true)
      }
    }
  })

  it('描边参数只在 <svg> 上写一次:24 画布、1.5px 描边、currentColor、不填充', () => {
    // 只看模板:头注释里也提到「<svg>」,别把注释当成标签量。
    const template = iconsSource.slice(iconsSource.indexOf('<template>'))
    const svgTag = template.match(/<svg\b[^>]*>/)?.[0] ?? ''
    expect(svgTag).toContain('viewBox="0 0 24 24"')
    expect(svgTag).toContain('stroke="currentColor"')
    expect(svgTag).toContain('stroke-width="1.5"')
    expect(svgTag).toContain('fill="none"')
    // 各枚只交路径串:描边与填充的属性在模板里各只出现一次(都在 <svg> 上)。
    expect([...template.matchAll(/\bstroke="/g)]).toHaveLength(1)
    expect([...template.matchAll(/\bstroke-width="/g)]).toHaveLength(1)
    expect([...template.matchAll(/\bfill="/g)]).toHaveLength(1)
  })

  it('零硬编码色值:颜色只经 currentColor 跟随按钮,全文件不出现色值字面量', () => {
    expect(iconsSource).not.toMatch(/#[0-9a-f]{3,8}\b/i)
    expect(iconsSource).not.toMatch(/\brgba?\(/)
    expect(iconsSource).not.toMatch(/\bhsla?\(/)
  })

  it('零 npm 依赖:package.json 的依赖仍在既有清单内(没有混进图标库)', () => {
    const deps = { ...packageJson.dependencies, ...packageJson.devDependencies }
    expect(Object.keys(deps).length).toBeGreaterThan(0)
    // 钉「子集」而不是「全等」:后续切片撤除 <Controls> 会删 @vue-flow/controls,
    // 那不该把本钉打红;真正要挡的是「多出来」。
    for (const name of Object.keys(deps)) {
      expect(KNOWN_DEPENDENCIES, `新增依赖 ${name}`).toContain(name)
    }
  })
})
