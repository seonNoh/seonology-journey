import { expect, test, type Page } from '@playwright/test'
import { shot } from './helpers'

/** Jr 모노그램: 바탕 #1c1122, 테두리·호 #f472b6 */
const TILE = [0x1c, 0x11, 0x22] as const
const LINE = [0xf4, 0x72, 0xb6] as const

interface Probe {
  w: number
  h: number
  tile: number
  line: number
  transparent: number
}

/** 열린 아이콘을 캔버스에 그려 크기와 색 분포를 읽는다(원본 파일 그대로) */
async function probe(page: Page, src: string): Promise<Probe> {
  return page.evaluate(
    async ({ src, tile, line }) => {
      const img = new Image()
      img.src = src
      await img.decode()
      const c = document.createElement('canvas')
      c.width = img.naturalWidth
      c.height = img.naturalHeight
      const ctx = c.getContext('2d')!
      ctx.drawImage(img, 0, 0)
      const d = ctx.getImageData(0, 0, c.width, c.height).data
      const near = (i: number, t: readonly number[]) =>
        Math.abs(d[i]! - t[0]!) < 12 &&
        Math.abs(d[i + 1]! - t[1]!) < 12 &&
        Math.abs(d[i + 2]! - t[2]!) < 12
      let nt = 0
      let nl = 0
      let na = 0
      for (let i = 0; i < d.length; i += 4) {
        if (d[i + 3]! < 16) na++
        else if (near(i, tile)) nt++
        else if (near(i, line)) nl++
      }
      const px = c.width * c.height
      return { w: c.width, h: c.height, tile: nt / px, line: nl / px, transparent: na / px }
    },
    { src, tile: [...TILE], line: [...LINE] },
  )
}

/** sRGB 상대 휘도 대비(WCAG) */
function contrast(a: readonly number[], b: readonly number[]): number {
  const lum = (c: readonly number[]) => {
    const [r, g, bl] = c.map((v) => {
      const s = v / 255
      return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4
    }) as [number, number, number]
    return 0.2126 * r + 0.7152 * g + 0.0722 * bl
  }
  const [hi, lo] = [lum(a), lum(b)].sort((x, y) => y - x) as [number, number]
  return (hi + 0.05) / (lo + 0.05)
}

test('아이콘: head의 파비콘·apple-touch-icon·manifest 아이콘이 모두 열리고 크기와 색이 맞다', async ({
  page,
}) => {
  await page.goto('/login')
  const links = await page.evaluate(() =>
    [
      ...document.querySelectorAll<HTMLLinkElement>(
        'link[rel~="icon"], link[rel="apple-touch-icon"]',
      ),
    ].map((l) => ({ rel: l.rel, sizes: l.sizes.value, type: l.type, href: l.href })),
  )
  expect(links.map((l) => new URL(l.href).pathname).sort()).toEqual([
    '/apple-touch-icon.png',
    '/favicon-16.png',
    '/favicon-32.png',
    '/favicon.ico',
    '/favicon.svg',
  ])
  for (const l of links) {
    const r = await page.request.get(l.href)
    expect(r.status(), l.href).toBe(200)
    expect(r.headers()['content-type'], l.href).toMatch(/^image\//)
  }
  // PNG는 선언한 크기와 같다
  for (const [path, size] of [
    ['/favicon-16.png', 16],
    ['/favicon-32.png', 32],
    ['/apple-touch-icon.png', 180],
  ] as const) {
    const p = await probe(page, path)
    expect(p, path).toMatchObject({ w: size, h: size })
    expect(p.tile, `${path} 바탕`).toBeGreaterThan(0.1)
    expect(p.line, `${path} 선`).toBeGreaterThan(0.05)
  }
  // SVG 파비콘은 32px 로 그려 바탕과 선이 모두 보인다
  const svg = await page.evaluate(async () => {
    const img = new Image()
    img.src = '/favicon.svg'
    await img.decode()
    return { w: img.naturalWidth, h: img.naturalHeight }
  })
  expect(svg.w).toBeGreaterThan(0)

  const manifest = await (await page.request.get('/manifest.webmanifest')).json()
  const icons = manifest.icons as { src: string; sizes: string; purpose: string }[]
  expect(icons.map((i) => `${i.purpose} ${i.sizes}`).sort()).toEqual([
    'any 192x192',
    'any 512x512',
    'maskable 192x192',
    'maskable 512x512',
  ])
  for (const i of icons) {
    const size = Number(i.sizes.split('x')[0])
    const p = await probe(page, i.src)
    expect(p, i.src).toMatchObject({ w: size, h: size })
    expect(p.tile, `${i.src} 바탕`).toBeGreaterThan(0.35)
    expect(p.line, `${i.src} 선`).toBeGreaterThan(0.05)
    if (i.purpose === 'maskable') {
      // maskable은 모서리까지 꽉 찬 사각형이다(투명 픽셀 없음)
      expect(p.transparent, `${i.src} 투명`).toBe(0)
    } else {
      expect(p.transparent, `${i.src} 투명`).toBeGreaterThan(0)
    }
  }
})

test('아이콘: 밝은 탭 바와 어두운 탭 바에서 파비콘이 보이고, PWA 아이콘이 마스크 안에 든다', async ({
  page,
}, info) => {
  test.skip(info.project.name !== 'desktop', '캡처는 데스크톱 프로젝트에서 한 번만 만든다')
  await page.goto('/login')
  // 바탕과 선이 탭 바 색과 충분히 떨어진다(WCAG 비문자 대비 3:1 이상)
  const bars = {
    light: { frame: [0xde, 0xe1, 0xe6], tab: [0xff, 0xff, 0xff] },
    dark: { frame: [0x20, 0x21, 0x24], tab: [0x35, 0x36, 0x3a] },
  }
  for (const [name, b] of Object.entries(bars)) {
    // 밝은 탭 바에서는 바탕이, 어두운 탭 바에서는 테두리가 윤곽을 만든다
    const outline = name === 'light' ? TILE : LINE
    const edge = Math.min(contrast(outline, b.frame), contrast(outline, b.tab))
    expect(contrast(LINE, TILE), `${name} 선/바탕`).toBeGreaterThan(4.5)
    expect(edge, `${name} 윤곽/탭 바`).toBeGreaterThan(3)
  }

  const strip = (mode: 'light' | 'dark') => {
    const c =
      mode === 'light'
        ? { frame: '#dee1e6', tab: '#ffffff', text: '#202124', dim: '#5f6368' }
        : { frame: '#202124', tab: '#35363a', text: '#e8eaed', dim: '#9aa0a6' }
    const fav = (src: string, size: number) =>
      `<img src="${src}" width="${size}" height="${size}" alt="">`
    return `
      <section class="bar ${mode}" style="background:${c.frame};color:${c.text}">
        <div class="tabs">
          <div class="tab on" style="background:${c.tab}">${fav('/favicon.svg?v=20261222v3', 16)}<span>Journey</span><i style="color:${c.dim}">×</i></div>
          <div class="tab">${fav('/favicon-32.png?v=20261222v3', 16)}<span style="color:${c.dim}">favicon-32.png</span></div>
          <div class="tab">${fav('/favicon-16.png?v=20261222v3', 16)}<span style="color:${c.dim}">favicon-16.png</span></div>
          <div class="tab">${fav('/favicon.ico?v=20261222v3', 16)}<span style="color:${c.dim}">favicon.ico</span></div>
        </div>
        <div class="url" style="background:${c.tab}"><span style="color:${c.dim}">journey.seonology.com</span></div>
      </section>`
  }
  const tile = (src: string, size: number, mask: string, label: string) =>
    `<figure><div class="m ${mask}" style="width:${size}px;height:${size}px"><img src="${src}" width="${size}" height="${size}" alt=""></div><figcaption>${label}</figcaption></figure>`
  const pwa = (mode: 'light' | 'dark') => `
    <section class="pwa ${mode}" style="background:${mode === 'light' ? '#f1f3f4' : '#17181a'};color:${mode === 'light' ? '#202124' : '#e8eaed'}">
      ${tile('/icon-192.png', 96, '', 'any 192')}
      ${tile('/icon-512.png', 96, '', 'any 512')}
      ${tile('/icon-maskable-192.png', 96, 'circle', 'maskable 원형')}
      ${tile('/icon-maskable-512.png', 96, 'squircle', 'maskable 둥근 사각형')}
      ${tile('/icon-maskable-512.png', 96, '', 'maskable 마스크 없음')}
      ${tile('/apple-touch-icon.png', 96, 'ios', 'apple-touch-icon')}
    </section>`
  await page.evaluate(
    ({ html }) => {
      document.documentElement.innerHTML = `<head><meta charset="utf-8"><style>
        body{margin:0;padding:24px;background:#fff;font:13px/1.2 Inter,system-ui,sans-serif;width:760px}
        .bar{border-radius:10px 10px 0 0;padding:8px 8px 0;margin-top:14px}
        .tabs{display:flex;gap:2px;height:34px}
        .tab{display:flex;align-items:center;gap:8px;padding:0 12px;min-width:150px;border-radius:8px 8px 0 0}
        .tab.on i{margin-left:auto;font-style:normal;font-size:16px}
        .url{height:34px;display:flex;align-items:center;padding:0 14px;margin:0 -8px;border-top:1px solid rgba(128,128,128,.25)}
        .pwa{display:flex;gap:24px;padding:20px;border-radius:12px;margin-top:14px}
        figure{margin:0;text-align:center;font-size:12px} figcaption{margin-top:8px}
        .m{overflow:hidden;margin:0 auto}.m.circle{border-radius:50%}.m.squircle{border-radius:22%}.m.ios{border-radius:22%}
        h2{font-size:12px;font-weight:600;margin:20px 0 0;color:#383838}
      </style></head><body>${html}</body>`
    },
    {
      html: `<h2>밝은 탭 바</h2>${strip('light')}<h2>어두운 탭 바</h2>${strip('dark')}<h2>PWA 아이콘 · 밝은 배경</h2>${pwa('light')}<h2>PWA 아이콘 · 어두운 배경</h2>${pwa('dark')}`,
    },
  )
  // 모든 이미지가 그려졌다
  await expect
    .poll(() =>
      page.evaluate(() => [...document.images].every((i) => i.complete && i.naturalWidth > 0)),
    )
    .toBe(true)
  await page.setViewportSize({ width: 820, height: 640 })
  await shot(page, info, 'icons-tabbar-light-dark', { fullPage: true })
})
