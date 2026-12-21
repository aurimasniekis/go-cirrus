import { describe, expect, it } from 'vitest'
import {
  claudeCodeCommand,
  claudeDesktopConfig,
  eventName,
  exampleDelivery,
  groupTools,
  isPattern,
  isSet,
  locationScope,
  matchesFilters,
  matchesPattern,
  mcpEndpoint,
  subjectWith,
  TOKEN_PLACEHOLDER,
  wholeNumber,
} from './helpers'

describe('connection snippets', () => {
  it('builds the endpoint without a doubled slash', () => {
    expect(mcpEndpoint('https://cirrus.example.com')).toBe('https://cirrus.example.com/mcp')
    expect(mcpEndpoint('https://cirrus.example.com/')).toBe('https://cirrus.example.com/mcp')
  })

  it('writes the Claude Code command with a placeholder or a token', () => {
    expect(claudeCodeCommand('https://c.example')).toBe(`claude mcp add --transport http cirrus https://c.example/mcp --header "Authorization: Bearer ${TOKEN_PLACEHOLDER}"`)
    expect(claudeCodeCommand('https://c.example', 'cirrus_mcp_abc')).toContain('Bearer cirrus_mcp_abc"')
  })

  it('keeps the token of the Claude Desktop entry in env, not in the arguments', () => {
    const cfg = JSON.parse(claudeDesktopConfig('https://c.example', 'cirrus_mcp_abc'))
    expect(cfg.mcpServers.cirrus.command).toBe('npx')
    expect(cfg.mcpServers.cirrus.args).toEqual(['-y', 'mcp-remote', 'https://c.example/mcp', '--header', 'Authorization: Bearer ${CIRRUS_TOKEN}'])
    expect(cfg.mcpServers.cirrus.env).toEqual({ CIRRUS_TOKEN: 'cirrus_mcp_abc' })
    expect(JSON.parse(claudeDesktopConfig('https://c.example')).mcpServers.cirrus.env.CIRRUS_TOKEN).toBe(TOKEN_PLACEHOLDER)
  })
})

describe('groupTools', () => {
  it('keeps the documented groups, only with offered tools', () => {
    const g = groupTools(['get_current_weather', 'list_locations'])
    expect(g.map((x) => x.label)).toEqual(['Discovery', 'Weather'])
    expect(g[1]?.tools[0]?.description).toMatch(/Conditions now/)
  })

  it('puts unknown and no longer offered tools under Other', () => {
    const g = groupTools(['get_current_weather', 'brand_new_tool'], ['retired_tool'])
    expect(g.at(-1)).toEqual({ label: 'Other', tools: [{ name: 'brand_new_tool' }, { name: 'retired_tool' }] })
  })
})

describe('event type patterns', () => {
  it('matches as Go path.Match does', () => {
    expect(matchesPattern('alert.*', 'alert.issued')).toBe(true)
    expect(matchesPattern('alert.*', 'rule.triggered')).toBe(false)
    expect(matchesPattern('weather.precipitation_*', 'weather.precipitation_started')).toBe(true)
    expect(matchesPattern('rule.triggered', 'rule.triggered')).toBe(true)
    expect(matchesPattern('rule.trigger', 'rule.triggered')).toBe(false)
    expect(matchesPattern('rule.?esolved', 'rule.resolved')).toBe(true)
    expect(matchesPattern('[ar]*.*', 'rule.resolved')).toBe(true)
    expect(matchesPattern('[^ar]*.*', 'rule.resolved')).toBe(false)
    expect(matchesPattern('[ar', 'a')).toBe(false)
    // The dot is literal.
    expect(matchesPattern('alertxissued', 'alert.issued')).toBe(false)
    expect(matchesPattern('alert.issued', 'alertxissued')).toBe(false)
  })

  it('sends everything but tests when there are no filters', () => {
    expect(matchesFilters([], 'alert.issued')).toBe(true)
    expect(matchesFilters(null, 'webhook.test')).toBe(false)
    expect(matchesFilters(['alert.*', 'rule.triggered'], 'rule.triggered')).toBe(true)
    expect(matchesFilters(['alert.*'], 'rule.triggered')).toBe(false)
  })

  it('tells patterns from names', () => {
    expect(isPattern('alert.*')).toBe(true)
    expect(isPattern('alert.issued')).toBe(false)
  })

  it('shortens types and fills subjects', () => {
    expect(eventName('cirrus.weather.forecast_updated.v1')).toBe('weather.forecast_updated')
    expect(subjectWith('<prefix>.rule.triggered.<location>', 'evt.home')).toBe('evt.home.rule.triggered.<location>')
    expect(subjectWith('<prefix>.rule.triggered.<location>', '')).toBe('evt.cirrus.rule.triggered.<location>')
  })

  it('builds an example delivery with the prefix in its subject', () => {
    const d = exampleDelivery('evt.x', 'cabin')
    expect(d.subject).toBe('evt.x.rule.triggered.cabin')
    expect(d.specversion).toBe('1.0')
    expect(d.data.location.slug).toBe('cabin')
  })
})

describe('small readers', () => {
  it('treats Go zero time as absent', () => {
    expect(isSet('0001-01-01T00:00:00Z')).toBe(false)
    expect(isSet('')).toBe(false)
    expect(isSet('2026-12-21T10:00:00Z')).toBe(true)
  })

  it('summarises the locations of a client', () => {
    expect(locationScope({ all_locations: true, arbitrary_locations: false, locations: [] })).toBe('All locations')
    expect(locationScope({ all_locations: false, arbitrary_locations: false, locations: null })).toBe('No locations')
    expect(locationScope({ all_locations: false, arbitrary_locations: true, locations: [{ location: 'home', location_id: 'l1', name: 'Home' }] })).toBe('Home + any point')
    expect(
      locationScope({
        all_locations: false,
        arbitrary_locations: false,
        locations: [
          { location: 'home', location_id: 'l1', name: 'Home' },
          { location: 'cabin', location_id: 'l2', name: 'Cabin' },
        ],
      }),
    ).toBe('2 locations')
  })

  it('reads optional whole numbers', () => {
    expect(wholeNumber('', 0, 10)).toBeUndefined()
    expect(wholeNumber(' 7 ', 0, 10)).toBe(7)
    expect(wholeNumber('0', 0, 10)).toBe(0)
    expect(wholeNumber('11', 0, 10)).toBeNaN()
    expect(wholeNumber('1.5', 0, 10)).toBeNaN()
    expect(wholeNumber('-1', 0, 10)).toBeNaN()
  })
})
