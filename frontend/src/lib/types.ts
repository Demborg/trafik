export interface DepartureView {
  line: string
  destination: string
  departure: number // unix seconds
}

export interface ForecastSlot {
  hour: number
  temp: number
  symbol: number
}

export interface WeatherInfo {
  temp: number
  symbol: number
  label: string
  wind: number
  precip: number
  later?: ForecastSlot[]
}

export interface DeparturesResponse {
  station: string
  northbound: DepartureView[]
  weather?: WeatherInfo | null
  suggested_sleep_seconds: number
  server_time: number
}

export interface BatteryPoint {
  v_bat: number
  p_bat: number
  version: string
  timestamp: string
}

export type LayoutId = 'poster' | 'ultra' | 'split' | 'minimal'
export type ScenarioId = 'live' | 'now' | 'morning' | 'evening' | 'night'
export type ScaleMode = 'fit' | 'actual' | 'distance'

export interface RenderState {
  station: string
  nowUnix: number
  northbound: DepartureView[]
  weather: WeatherInfo | null
  batteryPct: number
  batteryVolt: number
  charging?: boolean
}
