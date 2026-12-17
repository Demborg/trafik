<script lang="ts">
  import { onMount } from 'svelte'
  import BatteryChart from './components/BatteryChart.svelte'
  import EinkDisplay from './components/EinkDisplay.svelte'
  import type { BatteryPoint, DeparturesResponse, RenderState } from './lib/types'

  const BACKEND_URL = import.meta.env.VITE_BACKEND_URL || 'http://localhost:8080'

  let liveData: DeparturesResponse | null = $state(null)
  let batteryPoints: BatteryPoint[] = $state([])
  let batterySourceNote: string | null = $state(null)
  let batteryDays = $state(1)
  let error: string | null = $state(null)
  let loading = $state(true)
  let nextRefreshIn: number | null = $state(null)
  let now = $state(Math.floor(Date.now() / 1000))

  let refreshTimer: ReturnType<typeof setInterval> | null = null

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

  async function fetchBattery() {
    try {
      const res = await fetch(`${BACKEND_URL}/battery?days=${batteryDays}`)
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      batteryPoints = await res.json()
      batterySourceNote = null
    } catch {
      if (import.meta.env.DEV) {
        try {
          const res = await fetch(`/_prod_battery?days=${batteryDays}`)
          if (res.ok) {
            batteryPoints = await res.json()
            batterySourceNote = 'via Cloud Run'
            return
          }
        } catch {
          // ignore
        }
      }
      batteryPoints = []
      batterySourceNote = null
    }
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
        fetchBattery()
      }
    }, 1000)
  }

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
    fetchBattery()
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
    points={batteryPoints}
    days={batteryDays}
    sourceNote={batterySourceNote}
    onDaysChange={(d) => {
      batteryDays = d
      fetchBattery()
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
