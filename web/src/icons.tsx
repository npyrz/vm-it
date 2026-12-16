// Pixel icons, drawn as text on a 16×16 grid. Each letter is a colour:
//   # outline   w white    l light grey   g mid grey   d dark grey
//   a accent    A accent in shade         k screen (near black)
//   y yellow    Y yellow in shade         r red   b blue   n green
// Edit them in any text editor; there's no image file to open.

const art = {
  folder: `
................
................
.#####..........
#yyyyy#.........
#yyyyyy######...
#yyyyyyyyyyyy#..
#wwwwwwwwwwww##.
#wyyyyyyyyyyyy#.
#wyyyyyyyyyyyY#.
#wyyyyyyyyyyyY#.
#wyyyyyyyyyyyY#.
#wyyyyyyyyyyyY#.
#YYYYYYYYYYYYY#.
.#############..
................
................`,
  shell: `
................
.##############.
#llllllllllllll#
#l############g#
#l#kkkkkkkkkk#g#
#l#kakkkkkkkk#g#
#l#kkakkkkkkk#g#
#l#kkkakkkkkk#g#
#l#kkakkkkkkk#g#
#l#kakkaaakkk#g#
#l#kkkkkkkkkk#g#
#l############g#
#lllllllllrlnlg#
#gggggggggggggg#
.##############.
................`,
  vitals: `
................
.##############.
#wwwwwwwwwwwwww#
#wllllwlllllwll#
#wlllrllllllwll#
#wwwwrwwwwwwwww#
#wllrrrlllllwll#
#wllrlrlllllrll#
#rrrrwrrwrrrwrr#
#wllllwlrrllwll#
#wllllwllrllwll#
#wwwwwwwwwwwwww#
#gggggggggggggg#
.##############.
................
................`,
  tasks: `
................
..############..
.#wwwwwwwwwwww#.
.#w##w#######w#.
.#w#nw#wwwww#w#.
.#w##w#######w#.
.#wwwwwwwwwwww#.
.#w##w####wwww#.
.#w#yw#ww#wwww#.
.#w##w####wwww#.
.#wwwwwwwwwwww#.
.#w##w######ww#.
.#w#rw#wwww#wl#.
.#w##w######ll#.
..############..
................`,
  shares: `
................
..........####..
.........#aaaa#.
.........#aaaA#.
........##aaAA#.
......##..####..
..####..........
.#aaaa##........
.#aaaA#.........
.#aaAA##........
..####..##......
.........#####..
.........#aaaa#.
.........#aaaA#.
.........#aaAA#.
..........####..`,
  settings: `
................
......####......
.....#llll#.....
..##.#lllg#.##..
.#ll##llll##lg#.
.#lllllllllllg#.
..#lll####llg#..
###ll#....#lg###
#lll#......#lgg#
#lll#......#lgg#
###ll#....#lg###
..#lll####lgg#..
.#lllllllllggg#.
.#lg##lllg##gg#.
..##.#lggg#.##..
......####......`,
  log: `
................
..###########...
.#A#wwwwwwwww#..
.#a#wddddddww#..
.#a#wwwwwwwww#..
.#a#wdddddddw#..
.#a#wwwwwwwww#..
.#a#wddddwwww#..
.#a#wwwwwwwww#..
.#a#wddddddww#..
.#a#wwwwwwwww#..
.#a#wdddddwww#..
.#a#wwwwwwwwl#..
.#A#llllllllg#..
..###########...
................`,
  bin: `
................
......####......
..####llll####..
.#llllllllllgg#.
..############..
..#llllllllgg#..
..#l#ll#lg#gg#..
..#l#ll#lg#gg#..
..#l#ll#lg#gg#..
..#l#ll#lg#gg#..
..#l#ll#lg#gg#..
..#l#ll#lg#gg#..
..#llllllllgg#..
..#lllllllggg#..
...##########...
................`,
  binFull: `
......###.......
...###www##.....
..#wwwdwwll##...
.#wwlwwwdwlll#..
..############..
..#llllllllgg#..
..#l#ll#lg#gg#..
..#l#ll#lg#gg#..
..#l#ll#lg#gg#..
..#l#ll#lg#gg#..
..#l#ll#lg#gg#..
..#l#ll#lg#gg#..
..#llllllllgg#..
..#lllllllggg#..
...##########...
................`,
  power: `
................
.......##.......
......#rr#......
..###.#rr#.###..
.#rr#.#rr#.#rr#.
.#r#..#rr#..#r#.
#rr#..#rr#..#rr#
#r#...#rr#...#r#
#r#....##....#r#
#r#..........#r#
#rr#........#rr#
.#r##......##r#.
.#rrr######rrr#.
..##rrrrrrrr##..
....########....
................`,
  home: `
.......##.......
......#rr#.###..
.....#rrrr##r#..
....#rrrrrr#r#..
...#rrrrrrrrr#..
..#rrrrrrrrrrr#.
.##############.
..#wwwwwwwwwl#..
..#ww###wwwwl#..
..#w#aaa#####l#.
..#w#aaa#bb#l#..
..#w#aaa#bb#l#..
..#w#aaa####l#..
..#w#aaa#llll#..
..############..
................`,
  drive: `
................
................
................
..############..
.#wwwwwwwwwwwl#.
#wlllllllllllgg#
################
#llllllllllllgg#
#l##########lgg#
#llllllllllllgg#
#llllllllnnllgg#
#gggggggggggggg#
.##############.
................
................
................`,
  shared: `
................
................
.#####..........
#yyyyy#.........
#yyyyyy######...
#yyyyyyyyyyyy#..
#wwwwwwwwwwww##.
#wyyy##yyyyyyy#.
#wyy#aa#yyyyyY#.
#wyy#aa#y##yyY#.
#wyyy##y#aa#yY#.
#wyy#aa##aa#yY#.
#YY#aaaa###aYY#.
.##############.
................
................`,
  laptop: `
................
..############..
..#llllllllll#..
..#l########g#..
..#l#kkkkkk#g#..
..#l#kaakkk#g#..
..#l#kkkkkk#g#..
..#l#kaaaak#g#..
..#l#kkkkkk#g#..
..#l########g#..
..#gggggggggg#..
..############..
.#llwlwlwlwlgg#.
#llwlwlwlwlwlgg#
#gggggg##gggggg#
################`,
  file: `
................
..#########.....
..#wwwwwww##....
..#wwwwwww#w#...
..#wwwwwww####..
..#wwwwwwwwwl#..
..#wwwwwwwwwl#..
..#wwwwwwwwwl#..
..#wwwwwwwwwl#..
..#wwwwwwwwwl#..
..#wwwwwwwwwl#..
..#wwwwwwwwwl#..
..#wwwwwwwwll#..
..#lllllllllg#..
..############..
................`,
  text: `
................
..#########.....
..#wwwwwww##....
..#wddddww#w#...
..#wwwwwww####..
..#wdddddddwl#..
..#wwwwwwwwwl#..
..#wddddddwwl#..
..#wwwwwwwwwl#..
..#wdddddddwl#..
..#wwwwwwwwwl#..
..#wddddwwwwl#..
..#wwwwwwwwll#..
..#lllllllllg#..
..############..
................`,
  code: `
................
..#########.....
..#wwwwwww##....
..#wwwwwww#w#...
..#wwwwwww####..
..#wwwwwwbwwl#..
..#wwbwwwbwwl#..
..#wbwwwbwbwl#..
..#bwwwwbwwbl#..
..#wbwwwbwbwl#..
..#wwbwbwbwwl#..
..#wwwwbwwwwl#..
..#wwwwwwwwll#..
..#lllllllllg#..
..############..
................`,
  image: `
................
.##############.
.#wwwwwwwwwwww#.
.#w##########w#.
.#w#bbbbbbbb#w#.
.#w#bbbbbyyb#w#.
.#w#bbbbbyyb#w#.
.#w#bbnbbbbb#w#.
.#w#bnnnbbnb#w#.
.#w#nnnnnnnn#w#.
.#w#nnnnnnnn#w#.
.#w##########w#.
.#wwwwwwwwwwwl#.
.##############.
................
................`,
  video: `
................
.##############.
.#d#w#d#w#d#w##.
.##############.
.#kkkkkkkkkkkk#.
.#kkkkakkkkkkk#.
.#kkkkaaakkkkk#.
.#kkkkaaaaakkk#.
.#kkkkaaaaakkk#.
.#kkkkaaakkkkk#.
.#kkkkakkkkkkk#.
.#kkkkkkkkkkkk#.
.##############.
.#d#w#d#w#d#w##.
.##############.
................`,
  audio: `
................
.....##########.
.....#aaaaaaaa#.
.....#aaaaaaaa#.
.....##########.
.....#......#A#.
.....#......#A#.
.....#......#A#.
.....#......#A#.
..####...####A#.
.#aaa#..#aaaaA#.
#aaaaA#.#aaaaA#.
#aaaAA#.#aaaAA#.
.#AAA#...#AAA#..
..###.....###...
................`,
  archive: `
................
.##############.
#yyyyyy##yyyyyY#
#yyyyyywdyyyyyY#
################
#yyyyyydwyyyyyY#
#yyyyyywdyyyyyY#
#yyyyyydwyyyyyY#
#yyyyy####yyyyY#
#yyyyy#ll#yyyyY#
#yyyyy#ll#yyyyY#
#yyyyy####yyyyY#
#yyyyyyyyyyyyyY#
#YYYYYYYYYYYYYY#
.##############.
................`,
  about: `
................
....########....
..##aaaaaaaa##..
.#aaaaaaaaaaaa#.
.#aaaa####aaaa#.
#aaaa#waww#aaaA#
#aaaa###aw#aaaA#
#aaaaaaa#w#aaaA#
#aaaaaa#w#aaaaA#
#aaaaaa#w#aaaaA#
#aaaaaaa#aaaaaA#
.#aaaaa###aaaA#.
.#aaaaa#w#aaAA#.
..##aaaa#aaA##..
....########....
................`,
  lock: `
................
.....######.....
....#llllgg#....
...#ll####gg#...
...#l#....#g#...
...#l#....#g#...
..############..
..#yyyyyyyyyY#..
..#yyyy##yyyY#..
..#yyy####yyY#..
..#yyyy##yyyY#..
..#yyyy##yyyY#..
..#yyyyyyyyyY#..
..#YYYYYYYYYY#..
..############..
................`,
} satisfies Record<string, string>

export type IconName = keyof typeof art

const paint: Record<string, string> = {
  '#': 'var(--px-line)', w: '#fbfaff', l: '#d4d0e0', g: '#a39db8', d: '#6f6984', k: '#17141f',
  a: 'var(--accent)', A: 'color-mix(in oklab, var(--accent), #000 22%)',
  y: '#f6cf6a', Y: '#cf9a2e', r: '#dd4b45', b: '#4a72dc', n: '#3f9d63',
}

// One path per colour, so an icon is a handful of shapes rather than 256 squares.
const cache = new Map<string, { fill: string; d: string }[]>()
function shapes(name: IconName) {
  const hit = cache.get(name)
  if (hit) return hit
  const by = new Map<string, string>()
  art[name].trim().split('\n').forEach((row, y) => {
    for (let x = 0; x < row.length;) {
      const c = row[x]!
      let w = 1
      while (row[x + w] === c) w++
      if (c !== '.') by.set(c, `${by.get(c) ?? ''}M${x} ${y}h${w}v1h-${w}z`)
      x += w
    }
  })
  const out = [...by].map(([c, d]) => ({ fill: paint[c] ?? 'none', d }))
  cache.set(name, out)
  return out
}

export function Icon({ name, size = 16 }: { name: IconName; size?: number }) {
  return (
    <svg className="icon" width={size} height={size} viewBox="0 0 16 16" shapeRendering="crispEdges" aria-hidden="true">
      {shapes(name).map(s => <path key={s.fill} fill={s.fill} d={s.d} />)}
    </svg>
  )
}

export const allIcons = Object.keys(art) as IconName[]
export const iconRows = (n: IconName) => art[n].trim().split('\n')
