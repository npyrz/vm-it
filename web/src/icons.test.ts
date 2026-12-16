import { expect, it } from 'vitest'
import { allIcons, iconRows } from './icons'

it.each(allIcons)('%s is 16 by 16 and uses known colours', name => {
  const rows = iconRows(name)
  expect(rows).toHaveLength(16)
  for (const r of rows) expect(r).toMatch(/^[.#wlgdkaAyYrbn]{16}$/)
})
