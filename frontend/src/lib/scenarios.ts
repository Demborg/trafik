import type { RenderState, ScenarioId } from './types'

export const SCENARIOS: { id: ScenarioId; label: string; description: string }[] = [
  { id: 'live', label: 'Live', description: 'Riktig data från Bagarmossen + SMHI' },
  { id: 'morning', label: '4 min · Snö', description: 'Typisk morgon, snöbyar' },
  { id: 'now', label: 'Nu · Regn', description: 'Tåg avgår nu + regn' },
  { id: 'evening', label: '14 min · Klart', description: 'Sen kväll, glest mellan tåg' },
  { id: 'night', label: 'Natt (tomt)', description: 'Inga avgångar' },
]

export function buildMockState(id: Exclude<ScenarioId, 'live'>, nowUnix: number): RenderState {
  switch (id) {
    case 'now':
      return {
        station: 'Bagarmossen',
        nowUnix,
        northbound: [
          { line: '17', destination: 'Åkeshov', departure: nowUnix + 25 },
          { line: '17', destination: 'Hässelby strand', departure: nowUnix + 6 * 60 + 20 },
          { line: '17', destination: 'Åkeshov', departure: nowUnix + 12 * 60 + 10 },
          { line: '17', destination: 'Hässelby strand', departure: nowUnix + 18 * 60 + 5 },
        ],
        weather: {
          temp: 4,
          symbol: 18,
          label: 'regn',
          wind: 6,
          precip: 1.4,
          later: [
            { hour: 13, temp: 5, symbol: 8 },
            { hour: 16, temp: 4, symbol: 5 },
            { hour: 19, temp: 2, symbol: 3 },
          ],
        },
        batteryPct: 64,
        batteryVolt: 3.88,
      }

    case 'morning':
      return {
        station: 'Bagarmossen',
        nowUnix,
        northbound: [
          { line: '17', destination: 'Åkeshov', departure: nowUnix + 4 * 60 + 40 },
          { line: '17', destination: 'Hässelby strand', departure: nowUnix + 11 * 60 + 15 },
          { line: '17', destination: 'Åkeshov', departure: nowUnix + 17 * 60 + 10 },
          { line: '17', destination: 'Hässelby strand', departure: nowUnix + 24 * 60 + 0 },
        ],
        weather: {
          temp: -1,
          symbol: 15,
          label: 'snöbyar',
          wind: 4,
          precip: 0.6,
          later: [
            { hour: 12, temp: 0, symbol: 15 },
            { hour: 15, temp: -2, symbol: 6 },
            { hour: 18, temp: -4, symbol: 3 },
          ],
        },
        batteryPct: 82,
        batteryVolt: 4.02,
      }

    case 'evening':
      return {
        station: 'Bagarmossen',
        nowUnix,
        northbound: [
          { line: '17', destination: 'Hässelby strand', departure: nowUnix + 14 * 60 + 30 },
          { line: '17', destination: 'Åkeshov', departure: nowUnix + 29 * 60 + 10 },
          { line: '17', destination: 'Hässelby strand', departure: nowUnix + 44 * 60 + 0 },
        ],
        weather: {
          temp: -5,
          symbol: 1,
          label: 'klart',
          wind: 2,
          precip: 0,
          later: [
            { hour: 23, temp: -6, symbol: 1 },
            { hour: 2, temp: -7, symbol: 2 },
            { hour: 5, temp: -6, symbol: 3 },
          ],
        },
        batteryPct: 19,
        batteryVolt: 3.66,
      }

    case 'night':
      return {
        station: 'Bagarmossen',
        nowUnix,
        northbound: [],
        weather: {
          temp: 1,
          symbol: 7,
          label: 'dimma',
          wind: 1,
          precip: 0,
          later: [
            { hour: 5, temp: 1, symbol: 6 },
            { hour: 8, temp: 2, symbol: 5 },
            { hour: 11, temp: 4, symbol: 3 },
          ],
        },
        batteryPct: 45,
        batteryVolt: 3.79,
      }
  }
}
