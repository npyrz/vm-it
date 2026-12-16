// The wallpaper is a small landscape drawn with about a dozen colours and an
// old printing trick, ordered dithering. It isn't decoration only:
//   - the hills come from the machine's name, so every machine has its own view
//   - the sky follows the machine's own clock, not yours
//   - lit windows in the village show how hard the machine is working

import { seed } from './lib'

type RGB = [number, number, number]
const hex = (h: string): RGB => [1, 3, 5].map(i => parseInt(h.slice(i, i + 2), 16)) as RGB

interface Scene { sky: string[]; hills: string[]; water: string; orb: string; window: string }
const scenes: Record<'night' | 'dawn' | 'day' | 'dusk', Scene> = {
  night: { sky: ['#15122a', '#221d45', '#352f66', '#54508c'], hills: ['#2c2753', '#1f1b3d', '#131026'], water: '#1b1836', orb: '#f3eed8', window: '#ffd46b' },
  dawn: { sky: ['#3c4a86', '#7d74ac', '#d894a4', '#f8c79a'], hills: ['#80719f', '#54507f', '#2d2d4f'], water: '#6d6c9c', orb: '#fff0c2', window: '#ffd98a' },
  day: { sky: ['#3f87c9', '#6aa9db', '#9fcbe6', '#d9e9ea'], hills: ['#7fa6bd', '#4f8a86', '#2d5f56'], water: '#4b8fc0', orb: '#fff6d8', window: '#ffe9a8' },
  dusk: { sky: ['#2b2558', '#6c3f80', '#c75f72', '#f2a264'], hills: ['#6d4878', '#43305f', '#211a3a'], water: '#4a3a70', orb: '#ffd9a0', window: '#ffcf66' },
}

export function phase(hour: number): keyof typeof scenes {
  if (hour < 5.5 || hour >= 20.5) return 'night'
  if (hour < 8) return 'dawn'
  if (hour < 17.5) return 'day'
  return 'dusk'
}

const bayer = [
  0, 32, 8, 40, 2, 34, 10, 42, 48, 16, 56, 24, 50, 18, 58, 26, 12, 44, 4, 36, 14, 46, 6, 38, 60, 28, 52, 20, 62, 30, 54, 22,
  3, 35, 11, 43, 1, 33, 9, 41, 51, 19, 59, 27, 49, 17, 57, 25, 15, 47, 7, 39, 13, 45, 5, 37, 63, 31, 55, 23, 61, 29, 53, 21,
].map(v => (v + 0.5) / 64)

function random(s: number) {
  return () => {
    s = (s + 0x6d2b79f5) | 0
    let t = Math.imul(s ^ (s >>> 15), 1 | s)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

export const SCALE = 3 // screen pixels per wallpaper pixel

/** Draws the view for a machine. hour is 0–24 on its clock; load is 0–1. */
export function draw(canvas: HTMLCanvasElement, name: string, hour: number, load: number) {
  const W = (canvas.width = Math.max(1, Math.ceil(canvas.clientWidth / SCALE)))
  const H = (canvas.height = Math.max(1, Math.ceil(canvas.clientHeight / SCALE)))
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  const scene = scenes[phase(hour)]
  const sky = scene.sky.map(hex), hills = scene.hills.map(hex), water = hex(scene.water), orb = hex(scene.orb), lit = hex(scene.window)
  const rnd = random(seed(name))
  const img = ctx.createImageData(W, H)
  const px = new Uint32Array(img.data.buffer)
  const pack = ([r, g, b]: RGB) => (255 << 24) | (b << 16) | (g << 8) | r
  const skyP = sky.map(pack)
  const shore = Math.round(H * 0.8)
  const th = (x: number, y: number) => bayer[(y & 7) * 8 + (x & 7)]!

  // Sky, with a sun or moon whose glow pulls nearby dots one shade lighter.
  const day = hour >= 5.5 && hour < 20.5
  const along = day ? (hour - 5.5) / 15 : ((hour + 3.5) % 24) / 9
  const ox = W * (0.12 + 0.76 * along), oy = H * (0.52 - 0.36 * Math.sin(Math.PI * along)), or = Math.max(6, H * 0.045)
  for (let y = 0; y < shore; y++) {
    const t = (y / shore) * (sky.length - 1)
    for (let x = 0; x < W; x++) {
      const d = Math.hypot(x - ox, y - oy)
      const v = Math.min(sky.length - 1, t + 0.9 * Math.exp(-d / (or * 2.2)))
      const i = Math.floor(v)
      px[y * W + x] = d < or ? pack(orb) : skyP[Math.min(sky.length - 1, i + (v - i > th(x, y) ? 1 : 0))]!
    }
  }
  if (!day) {
    for (let i = 0; i < (W * H) / 900; i++) {
      const x = Math.floor(rnd() * W), y = Math.floor(rnd() * rnd() * shore * 0.8)
      if (Math.hypot(x - ox, y - oy) > or * 1.6) px[y * W + x] = pack(rnd() > 0.7 ? orb : sky[3]!)
    }
  }

  // Three rows of hills, each made of the same few waves at different sizes.
  let near: number[] = []
  hills.forEach((c, layer) => {
    const a = [rnd(), rnd(), rnd(), rnd()].map(v => v * Math.PI * 2)
    const base = shore - H * [0.2, 0.1, 0.025][layer]!, tall = H * [0.13, 0.075, 0.035][layer]!
    const f = [0.9, 1.5, 2.2][layer]! * (1.6 / Math.max(1, W / 500))
    const fill = pack(c), under = pack(hills[Math.min(2, layer + 1)]!)
    near = []
    for (let x = 0; x < W; x++) {
      const u = (x / 100) * f
      const top = Math.round(base - tall * (Math.sin(u + a[0]!) * 0.55 + Math.sin(u * 2.3 + a[1]!) * 0.3 + Math.abs(Math.sin(u * 5.1 + a[2]!)) * 0.15 * (2 - layer)))
      near.push(top)
      for (let y = Math.max(0, top); y < shore; y++) {
        const deep = (y - top) / Math.max(1, shore - top)
        px[y * W + x] = layer < 2 && deep * 0.75 > th(x, y) ? under : fill
      }
    }
  })

  // A village on the near hills. Windows light up with the machine's load.
  const houses = Math.max(3, Math.round(W / 34))
  let x = Math.floor(W * (0.08 + rnd() * 0.1))
  const wall = pack(hills[2]!.map(v => Math.max(0, v - 10)) as RGB), glow = pack(lit)
  for (let i = 0; i < houses && x < W - 14; i++) {
    const w = 5 + Math.floor(rnd() * 5), h = 4 + Math.floor(rnd() * (rnd() > 0.8 ? 14 : 6))
    const foot = Math.max(...near.slice(x, x + w)), top = foot - h
    for (let k = 0; k < w; k++) {
      const roof = h < 9 ? Math.min(k, w - 1 - k) : 0
      for (let y = top - roof; y <= foot; y++) if (y >= 0) px[y * W + x + k] = wall
    }
    for (let wy = top + 2; wy < foot - 1; wy += 3) {
      for (let wx = x + 1; wx < x + w - 1; wx += 2) if (rnd() < 0.12 + load * 0.85) px[wy * W + wx] = glow
    }
    x += w + 1 + Math.floor(rnd() * rnd() * 46)
  }

  // Water: the view above, flipped, broken into ripples and mixed with blue.
  const waterP = pack(water)
  for (let y = shore; y < H; y++) {
    const depth = (y - shore) / Math.max(1, H - shore)
    const from = Math.max(0, shore - 1 - Math.floor((y - shore) * 1.7))
    const shift = Math.round(Math.sin(y * 1.9 + rnd() * 2) * (1 + depth * 3))
    for (let wx = 0; wx < W; wx++) {
      const sx = Math.min(W - 1, Math.max(0, wx + shift))
      px[y * W + wx] = 0.35 + depth * 0.5 > th(wx, y) ? waterP : px[from * W + sx]!
    }
  }
  ctx.putImageData(img, 0, 0)
}
