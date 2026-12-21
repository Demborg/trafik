<script lang="ts">
  import { onMount } from 'svelte'
  import BatteryChart from './components/BatteryChart.svelte'
  import EinkDisplay from './components/EinkDisplay.svelte'
  import type {
    BatteryPoint,
    DeparturesResponse,
    RenderState,
    TelemetryResponse,
  } from './lib/types'

  const BACKEND_URL = import.meta.env.VITE_BACKEND_URL || 'http://localhost:8080'

  let liveData: DeparturesResponse | null = $state(null)
  let telemetry: TelemetryResponse | null = $state(null)
  let batterySourceNote: string | null = $state(null)
  let batteryDays = $state(1)
  let selectedDevice = $state('')
  let error: string | null = $state(null)
  let loading = $state(true)
  let nextRefreshIn: number | null = $state(null)
  let now = $state(Math.floor(Date.now() / 1000))

  let refreshTimer: ReturnType<typeof setInterval> | null = null

  function wrapLegacyPoints(points: BatteryPoint[]): TelemetryResponse {
    const diffs: number[] = []
    for (let i = 1; i < points.length; i++) {
      const dt =
        (new Date(points[i].timestamp).getTime() - new Date(points[i - 1].timestamp).getTime()) /
        1000
      if (dt >= 10 && dt <= 7200) diffs.push(dt)
    }
    diffs.sort((a, b) => a - b)
    const medianPollS = diffs.length > 0 ? Math.round(diffs[Math.floor(diffs.length / 2)]) : 0

    return {
      devices: [],
      selected_device: '',
      total_points: points.length,
      summary: {
        polls: points.length,
        rich_polls: 0,
        has_rich_telemetry: false,
        window_hours:
          points.length >= 2
            ? Math.round(
                ((new Date(points[points.length - 1].timestamp).getTime() -
                  new Date(points[0].timestamp).getTime()) /
                  3600000) *
                  100,
              ) / 100
            : 0,
        median_poll_s: medianPollS,
        avg_suggested_s: 0,
        poll_adherence: 0,
        total_wakes: 0,
        wakes_per_poll: 0,
        net_fails: 0,
        resets: 0,
        brownouts: 0,
        epd_full: 0,
        epd_part: 0,
        epd_skip: 0,
        avg_epd_ms: 0,
        total_sleep_s: 0,
        total_awake_ms: 0,
        total_wifi_ms: 0,
        total_http_ms: 0,
        total_epd_ms: 0,
        total_other_cpu_ms: 0,
        duty_cycle_pct: 0,
        avg_wifi_conn_ms: 0,
        avg_http_ms: 0,
        avg_rssi: 0,
        avg_req_ms: 0,
        sl_cache_hit_pct: 0,
      },
      by_version: [],
      points,
    }
  }

  async function fetchDepartures() {
    loading = true
    try {
      const res = await fetch(`${BACKEND_URL}/departures`)
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      liveData = await res.json()
      error = null
      if (liveData?.suggested_sleep_seconds) {
        scheduleRefresh(liveData.suggested_sleep_seconds)
      }
    } catch (e) {
      error = String(e)
    } finally {
      loading = false
    }
  }

  async function tryFetchTelemetryUrl(url: string): Promise<TelemetryResponse | null> {
    try {
      const res = await fetch(url)
      if (!res.ok) return null
      const data = await res.json()
      if (Array.isArray(data)) {
        return wrapLegacyPoints(data)
      }
      return data as TelemetryResponse
    } catch {
      return null
    }
  }

  async function fetchTelemetry() {
    const params = new URLSearchParams({ days: String(batteryDays) })
    if (selectedDevice) params.set('device', selectedDevice)
    const qs = params.toString()

    const primary = await tryFetchTelemetryUrl(`${BACKEND_URL}/telemetry?${qs}`)
    if (primary) {
      telemetry = primary
      batterySourceNote = null
      return
    }

    const legacyPrimary = await tryFetchTelemetryUrl(`${BACKEND_URL}/battery?${qs}`)
    if (legacyPrimary) {
      telemetry = legacyPrimary
      batterySourceNote = null
      return
    }

    if (import.meta.env.DEV) {
      const prod =
        (await tryFetchTelemetryUrl(`/_prod_telemetry?${qs}`)) ??
        (await tryFetchTelemetryUrl(`/_prod_battery?${qs}`))
      if (prod) {
        telemetry = prod
        batterySourceNote = 'via Cloud Run'
        return
      }
    }

    telemetry = null
    batterySourceNote = null
  }

  function scheduleRefresh(seconds: number) {
    if (refreshTimer) clearInterval(refreshTimer)
    nextRefreshIn = seconds
    refreshTimer = setInterval(() => {
      nextRefreshIn = (nextRefreshIn ?? 0) - 1
      if (nextRefreshIn <= 0) {
        if (refreshTimer) clearInterval(refreshTimer)
        refreshTimer = null
        nextRefreshIn = null
        fetchDepartures()
        fetchTelemetry()
      }
    }, 1000)
  }

  const batteryPoints = $derived(telemetry?.points ?? [])
  const latestBattery = $derived(
    batteryPoints.length > 0 ? batteryPoints[batteryPoints.length - 1] : null,
  )

  const renderState: RenderState = $derived.by(() => {
    const vBat = latestBattery?.v_bat ?? 3.92
    const pBat = latestBattery?.p_bat ?? 78
    const looksLikeUsb = latestBattery !== null && vBat < 2.5

    return {
      station: liveData?.station ?? 'Bagarmossen',
      nowUnix: now,
      northbound: liveData?.northbound ?? [],
      weather: liveData?.weather ?? null,
      batteryPct: looksLikeUsb ? 100 : pBat,
      batteryVolt: vBat,
      charging: looksLikeUsb,
    }
  })

  onMount(() => {
    const clockInterval = setInterval(() => {
      now = Math.floor(Date.now() / 1000)
    }, 1000)
    fetchDepartures()
    fetchTelemetry()
    return () => {
      clearInterval(clockInterval)
      if (refreshTimer) clearInterval(refreshTimer)
    }
  })
</script>

<main>
  {#if error}
    <p class="error">{error}</p>
  {/if}

  <EinkDisplay {renderState} />

  <div class="status-line">
    {#if loading}
      <span>Laddar…</span>
    {:else if nextRefreshIn !== null}
      <span>Uppdaterar om {nextRefreshIn}s</span>
    {/if}
  </div>

  <BatteryChart
    {telemetry}
    days={batteryDays}
    {selectedDevice}
    sourceNote={batterySourceNote}
    onDaysChange={(d) => {
      batteryDays = d
      fetchTelemetry()
    }}
    onDeviceChange={(dev) => {
      selectedDevice = dev
      fetchTelemetry()
    }}
  />
</main>

<style>
  :global(body) {
    margin: 0;
    background: #faf9f5;
    color: #161616;
    font-family: "Helvetica Neue", Helvetica, Arial, system-ui, sans-serif;
  }

  main {
    max-width: 824px;
    margin: 2rem auto 3rem;
    padding: 0 1.25rem;
  }

  .error {
    color: #b91c1c;
    font-size: 0.85rem;
    margin: 0 0 0.75rem;
  }

  .status-line {
    display: flex;
    justify-content: flex-end;
    font-size: 0.76rem;
    color: #888;
    font-variant-numeric: tabular-nums;
    min-height: 1.2rem;
    margin-top: 0.55rem;
  }
</style>
