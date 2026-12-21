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
  device_id?: string
  boot_count?: number
  reset_reason?: string
  rssi?: number
  wifi_conn_ms?: number
  polls?: number
  wakes?: number
  net_fail?: number
  epd_full?: number
  epd_part?: number
  epd_skip?: number
  wifi_ms?: number
  http_ms?: number
  epd_ms?: number
  awake_ms?: number
  sleep_s?: number
  suggested_sleep_s?: number
  req_ms?: number
  sl_cache_hit?: boolean
  weather_cache_hit?: boolean
  actual_interval_s?: number
}

export interface PowerBudget {
  wifi_mah_day: number
  epd_mah_day: number
  cpu_mah_day: number
  sleep_mah_day: number
  total_mah_day: number
  est_days_on_2000mah: number
}

export interface TelemetrySummary {
  polls: number
  rich_polls: number
  has_rich_telemetry: boolean
  window_hours: number
  median_poll_s: number
  avg_suggested_s: number
  poll_adherence: number
  total_wakes: number
  wakes_per_poll: number
  net_fails: number
  resets: number
  brownouts: number
  epd_full: number
  epd_part: number
  epd_skip: number
  avg_epd_ms: number
  total_sleep_s: number
  total_awake_ms: number
  total_wifi_ms: number
  total_http_ms: number
  total_epd_ms: number
  total_other_cpu_ms: number
  duty_cycle_pct: number
  avg_wifi_conn_ms: number
  avg_http_ms: number
  avg_rssi: number
  avg_req_ms: number
  sl_cache_hit_pct: number
  power?: PowerBudget
  measured_pct_day?: number
  measured_mv_day?: number
  measured_days_left?: number
}

export interface VersionSummary {
  version: string
  summary: TelemetrySummary
}

export interface TelemetryResponse {
  devices: string[]
  selected_device: string
  total_points: number
  summary: TelemetrySummary
  by_version: VersionSummary[]
  points: BatteryPoint[]
}

export interface RenderState {
  station: string
  nowUnix: number
  northbound: DepartureView[]
  weather: WeatherInfo | null
  batteryPct: number
  batteryVolt: number
  charging?: boolean
}
