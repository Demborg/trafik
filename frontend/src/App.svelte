<script lang="ts">
  import { onMount } from 'svelte'
  import BatteryChart from './components/BatteryChart.svelte'
  import EinkSimulator from './components/EinkSimulator.svelte'
  import { buildMockState } from './lib/scenarios'
  import type {
    BatteryPoint,
    DeparturesResponse,
    LayoutId,
    RenderState,
    ScaleMode,
    ScenarioId,
  } from './lib/types'

  const BACKEND_URL = import.meta.env.VITE_BACKEND_URL || 'http://localhost:8080'

  let liveData: DeparturesResponse | null = $state(null)
  let batteryPoints: BatteryPoint[] = $state([])
  let batterySourceNote: string | null = $state(null)
  let batteryDays = $state(1)
  let error: string | null = $state(null)
  let loading = $state(true)
  let nextRefreshIn: number | null = $state(null)
  let now = $state(Math.floor(Date.now() / 1000))

  // Simulator controls
  let layout: LayoutId = $state('minimal')
  let scenario: ScenarioId = $state('live')
  let strictOneBit = $state(true)
  let scaleMode: ScaleMode = $state('fit')
  let timeOffsetMin = $state(0)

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
      // In local dev without Firestore credentials, fall back to proxied production telemetry.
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
    const simulatedNow = now + timeOffsetMin * 60
    if (scenario !== 'live') {
      return buildMockState(scenario, simulatedNow)
    }

    const vBat = latestBattery?.v_bat ?? 3.92
    const pBat = latestBattery?.p_bat ?? 78
    const looksLikeUsb = latestBattery !== null && vBat < 2.5

    return {
      station: liveData?.station ?? 'Bagarmossen',
      nowUnix: simulatedNow,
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
  <header>
    <div>
      <h1>Trafik · E-Ink Simulator</h1>
      <p class="subtitle">Bagarmossen norrut · live-preview av 4.26" display + telemetri</p>
    </div>
    <div class="header-meta">
      {#if loading}
        <span>Hämtar…</span>
      {:else if error}
        <span class="error">Backend-fel: {error}</span>
      {:else if nextRefreshIn !== null}
        <span>Uppdaterar om {nextRefreshIn}s</span>
      {/if}
      <button class="refresh-btn" onclick={() => { fetchDepartures(); fetchBattery() }}>
        Uppdatera nu
      </button>
    </div>
  </header>

  <EinkSimulator
    {renderState}
    {layout}
    {scenario}
    {strictOneBit}
    {scaleMode}
    onLayoutChange={(id) => (layout = id)}
    onScenarioChange={(id) => {
      scenario = id
      timeOffsetMin = 0
    }}
    onStrictOneBitChange={(v) => (strictOneBit = v)}
    onScaleModeChange={(m) => (scaleMode = m)}
  />

  <section class="tweak-bar">
    <label>
      <span>Spola tid: <strong>{timeOffsetMin >= 0 ? `+${timeOffsetMin}` : timeOffsetMin} min</strong></span>
      <input type="range" min="-5" max="20" step="1" bind:value={timeOffsetMin} />
    </label>
    {#if timeOffsetMin !== 0}
      <button class="reset-btn" onclick={() => (timeOffsetMin = 0)}>Återställ</button>
    {/if}
  </section>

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
    background: #fcfbf9;
    color: #181818;
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  }

  main {
    max-width: 920px;
    margin: 1.5rem auto 3rem;
    padding: 0 1.25rem;
  }

  header {
    display: flex;
    justify-content: space-between;
    align-items: flex-end;
    gap: 1rem;
    flex-wrap: wrap;
    margin-bottom: 1rem;
  }

  h1 {
    margin: 0;
    font-size: 1.25rem;
    letter-spacing: -0.02em;
  }

  .subtitle {
    margin: 0.2rem 0 0;
    font-size: 0.8rem;
    color: #666;
  }

  .header-meta {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    font-size: 0.78rem;
    color: #666;
  }

  .error {
    color: #b91c1c;
  }

  .refresh-btn,
  .reset-btn {
    background: #fff;
    border: 1px solid #d7d6d0;
    border-radius: 5px;
    font-family: inherit;
    font-size: 0.75rem;
    padding: 0.3rem 0.65rem;
    cursor: pointer;
    color: #333;
  }

  .refresh-btn:hover,
  .reset-btn:hover {
    border-color: #888;
  }

  .tweak-bar {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    margin-top: 0.75rem;
    padding: 0.6rem 0.9rem;
    background: #f6f6f4;
    border: 1px solid #e4e3de;
    border-radius: 8px;
    font-size: 0.8rem;
  }

  .tweak-bar label {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    flex: 1;
  }

  .tweak-bar input[type='range'] {
    flex: 1;
    max-width: 260px;
  }
</style>
