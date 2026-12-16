import { describe, expect, it, vi } from 'vitest'

vi.stubGlobal('location', { pathname: '/', href: 'http://x/' })
const { accentOf, accents, agentSetup, agentURL, ago, baseName, crumbs, freeName, join, kindOf, looksBinary, memory, size, span } = await import('./lib')

describe('paths follow the machine, not the browser', () => {
  it('joins and splits Windows paths', () => {
    expect(join('C:\\', 'a')).toBe('C:\\a')
    expect(join('C:\\Users\\me', 'a b.txt')).toBe('C:\\Users\\me\\a b.txt')
    expect(baseName('C:\\Users\\me\\')).toBe('me')
    expect(crumbs('C:\\Users\\me').map(c => c.path)).toEqual(['C:\\', 'C:\\Users', 'C:\\Users\\me'])
  })
  it('joins and splits Unix paths, backslashes included', () => {
    expect(join('/', 'etc')).toBe('/etc')
    expect(baseName('/srv/x')).toBe('x')
    expect(crumbs('/').map(c => c.path)).toEqual(['/'])
    expect(crumbs('/srv/a').map(c => c.path)).toEqual(['/', '/srv', '/srv/a'])
  })
})

describe('words and numbers', () => {
  it('writes sizes', () => {
    expect([0, 999, 1000, 1_450_000, 999_700, 12e12].map(size)).toEqual(['0 B', '999 B', '1.0 KB', '1.4 MB', '1.0 MB', '12 TB'])
    expect(memory(16 * 2 ** 30)).toBe('16 GB')
    expect(memory(512 * 2 ** 20)).toBe('512 MB')
  })
  it('writes times', () => {
    const now = Date.parse('2026-01-02T12:00:00Z')
    expect(ago('2026-01-02T11:59:50Z', now)).toBe('just now')
    expect(ago('2026-01-02T11:59:00Z', now)).toBe('1 minute ago')
    expect(ago('2025-12-30T12:00:00Z', now)).toBe('3 days ago')
    expect(span(0)).toBe('0 minutes')
    expect(span(90_000_000)).toBe('1 day 1 hour')
  })
})

describe('files', () => {
  it('finds a free name', () => {
    const taken = new Set(['a.txt', 'a (2).txt', 'folder', '.env'])
    expect(freeName('A.txt', taken)).toBe('A (3).txt')
    expect(freeName('folder', taken)).toBe('folder (2)')
    expect(freeName('.env', taken)).toBe('.env (2)')
    expect(freeName('new', taken)).toBe('new')
  })
  it('knows what things are', () => {
    expect(kindOf('x.PNG')).toBe('image')
    expect(kindOf('x.png', true)).toBe('folder')
    expect(kindOf('page.svg')).toBe('code') // never shown as a picture: it can carry scripts
    expect(kindOf('LICENSE')).toBe('text')
    expect(kindOf('thing')).toBe('file')
    expect(looksBinary(new Uint8Array([65, 0, 66]))).toBe(true)
    expect(looksBinary(new TextEncoder().encode('héllo'))).toBe(false)
  })
})

describe('setting up an agent', () => {
  it('sends it to the Tailscale address', () => {
    const all = ['127.0.0.1:8420', '[::1]:8420', '192.168.1.5:8443', '[fd7a:115c:a1e0::1]:8420', '100.64.0.7:2222', '100.64.0.7:8420']
    expect(agentURL(all, 8420)).toBe('http://100.64.0.7:8420/mcp')
    expect(agentURL(all.slice(0, 4), 8420)).toBe('http://[fd7a:115c:a1e0::1]:8420/mcp')
    expect(agentURL(all.slice(0, 3), 8420)).toBe('http://127.0.0.1:8420/mcp')
  })
  it('gives text that can be pasted as it is', () => {
    const how = agentSetup('Sam\'s "attic" box', 'http://100.64.0.7:8420/mcp', 'vmit-agent-x')
    expect(how.claude).toBe('claude mcp add --transport http sam-s-attic-box http://100.64.0.7:8420/mcp --header "Authorization: Bearer vmit-agent-x"')
    expect(how.codex).toContain('[mcp_servers.sam-s-attic-box]\nurl = "http://100.64.0.7:8420/mcp"')
    expect(JSON.parse(how.json).mcpServers['sam-s-attic-box'].headers.Authorization).toBe('Bearer vmit-agent-x')
    expect(agentSetup('屋根裏', 'http://127.0.0.1:1/mcp', 'k').claude).toContain(' vmit http')
  })
})

it('gives a machine the same colour every time', () => {
  expect(accentOf('attic')).toBe(accentOf('ATTIC'))
  expect(accents).toContain(accentOf('anything'))
})
