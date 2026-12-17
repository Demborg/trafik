<script lang="ts">
  import * as Plot from '@observablehq/plot'
  import { onMount } from 'svelte'
  import type { BatteryPoint } from '../lib/types'

  interface Props {
    points: BatteryPoint[]
    days: number
    sourceNote?: string | null
    onDaysChange: (days: number) => void
  }

  let { points, days, sourceNote = null, onDaysChange }: Props = $props()

  type MetricMode = 'pct' | 'volt'
  let metric: MetricMode = $state('pct')
  let userPickedMetric = $state(false)
  let chartContainer: HTMLDivElement | undefined = $state()
  let containerWidth = $state(760)

  const latest = $derived(points.length > 0 ? points[points.length - 1] : null)
  const isUsb = $derived(latest !== null && latest.v_bat < 2.5)

  // If all readings in the window are 0% (e.g. USB powered), auto-show Voltage so the chart isn't a flat line at 0.
  $effect(() => {
    if (!userPickedMetric && points.length > 0) {
      const hasPct = points.some((p) => p.p_bat > 0)
      metric = hasPct ? 'pct' : 'volt'
    }
  })

  function formatRelative(iso: string): string {
    const diffSec = Math.max(0, Math.round((Date.now() - new Date(iso).getTime()) / 1000))
    if (diffSec < 60) return 'nyss'
    const mins = Math.floor(diffSec / 60)
    if (mins < 60) return `${mins} min sedan`
    const hrs = Math.floor(mins / 60)
    if (hrs < 24) return `${hrs} h sedan`
    const d = Math.floor(hrs / 24)
    return `${d} d sedan`
  }

  const avgIntervalLabel = $derived.by(() => {
    if (points.length < 2) return null
    const diffs: number[] = []
    for (let i = 1; i < points.length; i++) {
      const dt = (new Date(points[i].timestamp).getTime() - new Date(points[i - 1].timestamp).getTime()) / 60000
      if (dt > 0.2 && dt < 120) diffs.push(dt)
    }
    if (diffs.length === 0) return null
    diffs.sort((a, b) => a - b)
    const med = diffs[Math.floor(diffs.length / 2)]
    return med < 1 ? `${Math.round(med * 60)}s` : `~${Math.round(med)} min`
  })

  onMount(() => {
    if (!chartContainer) return
    const ro = new ResizeObserver((entries) => {
      for (const entry of entries) {
        if (entry.contentRect.width > 0) {
          containerWidth = Math.round(entry.contentRect.width)
        }
      }
    })
    ro.observe(chartContainer)
    return () => ro.disconnect()
  })

  $effect(() => {
    if (!chartContainer) return
    if (points.length === 0) {
      chartContainer.innerHTML = ''
      return
    }

    const data = points.map((p) => ({
      ...p,
      ts: new Date(p.timestamp),
    }))

    // Detect firmware version transitions, deduplicating rapid consecutive flashes so labels never overlap
    const spanMs = data.length > 1 ? data[data.length - 1].ts.getTime() - data[0].ts.getTime() : 0
    const minGapMs = spanMs * 0.14
    const versionChanges: { ts: Date; version: string }[] = []
    for (let i = 1; i < data.length; i++) {
      const prev = data[i - 1].version || ''
      const cur = data[i].version || ''
      if (cur && cur !== prev) {
        if (
          versionChanges.length > 0 &&
          data[i].ts.getTime() - versionChanges[versionChanges.length - 1].ts.getTime() < minGapMs
        ) {
          versionChanges[versionChanges.length - 1] = { ts: data[i].ts, version: cur }
        } else {
          versionChanges.push({ ts: data[i].ts, version: cur })
        }
      }
    }

    const isVolt = metric === 'volt'
    const vMin = Math.min(...data.map((d) => d.v_bat))
    const vMax = Math.max(...data.map((d) => d.v_bat))
    const vPad = Math.max(0.15, (vMax - vMin) * 0.2)
    const yDomain: [number, number] = isVolt
      ? [Math.max(0, Math.floor((vMin - vPad) * 10) / 10), Math.ceil((vMax + vPad) * 10) / 10]
      : [0, 100]

    const marks: Plot.Markish[] = [
      Plot.gridY({ stroke: '#e5e3dc', strokeOpacity: 1 }),
      Plot.ruleY([yDomain[0]], { stroke: '#cfcdc5' }),
    ]

    // Subtle LiPo reference lines when viewing real battery voltage range
    if (isVolt && vMax > 3.0) {
      marks.push(
        Plot.ruleY([3.3], { stroke: '#b8b5ab', strokeDasharray: '3,3' }),
        Plot.text([{ y: 3.3, label: '3.3V tom' }], {
          y: 'y',
          text: 'label',
          frameAnchor: 'right',
          dy: 11,
          dx: -4,
          fill: '#777',
          fontSize: 10,
        }),
      )
    }

    // Firmware version change markers (capped to keep uncluttered)
    if (versionChanges.length > 0 && versionChanges.length <= 5) {
      marks.push(
        Plot.ruleX(versionChanges, { x: 'ts', stroke: '#c7c4ba', strokeDasharray: '2,3' }),
        Plot.text(versionChanges, {
          x: 'ts',
          text: (d) => d.version,
          frameAnchor: 'top',
          dy: 10,
          dx: 4,
          textAnchor: 'start',
          fill: '#666',
          fontSize: 10,
        }),
      )
    }

    const yKey = isVolt ? 'v_bat' : 'p_bat'

    marks.push(
      Plot.areaY(data, {
        x: 'ts',
        y: yKey,
        y1: yDomain[0],
        fill: '#161616',
        fillOpacity: 0.06,
        curve: isVolt ? 'monotone-x' : 'step-after',
      }),
      Plot.lineY(data, {
        x: 'ts',
        y: yKey,
        stroke: '#161616',
        strokeWidth: 2,
        curve: isVolt ? 'monotone-x' : 'step-after',
      }),
      Plot.dot(data, Plot.pointerX({
        x: 'ts',
        y: yKey,
        r: 4,
        fill: '#161616',
        stroke: '#f3f2ec',
        strokeWidth: 2,
      })),
      Plot.tip(
        data,
        Plot.pointerX({
          x: 'ts',
          y: yKey,
          fill: '#ffffff',
          stroke: '#161616',
          strokeWidth: 1.25,
          fontSize: 11,
          title: (d) => {
            const timeStr = d.ts.toLocaleString('sv-SE', {
              month: 'short',
              day: 'numeric',
              hour: '2-digit',
              minute: '2-digit',
            })
            const batStr = d.v_bat < 2.5 ? `USB (${d.v_bat.toFixed(2)} V)` : `${d.p_bat}% · ${d.v_bat.toFixed(2)} V`
            return `${timeStr}\n${batStr}\nfw ${d.version || 'unknown'}`
          },
        }),
      ),
    )

    const chart = Plot.plot({
      style: {
        background: 'transparent',
        fontFamily: '"Helvetica Neue", Helvetica, Arial, system-ui, sans-serif',
        fontSize: '11px',
        color: '#666',
        overflow: 'visible',
      },
      width: Math.max(300, containerWidth),
      height: 175,
      marginTop: 14,
      marginRight: 12,
      marginBottom: 28,
      marginLeft: 42,
      x: {
        label: null,
        ticks: containerWidth < 460 ? 4 : 6,
        tickFormat: (d: Date) =>
          days <= 2
            ? d.toLocaleTimeString('sv-SE', { hour: '2-digit', minute: '2-digit' })
            : d.toLocaleDateString('sv-SE', { month: 'short', day: 'numeric' }),
      },
      y: {
        label: null,
        domain: yDomain,
        ticks: 4,
        tickFormat: (d: number) => (isVolt ? `${d.toFixed(1)} V` : `${d}%`),
      },
      marks,
    })

    chartContainer.innerHTML = ''
    chartContainer.appendChild(chart)
  })
</script>

<section class="telemetry">
  <div class="top-row">
    <div class="heading">
      <h2>Telemetri</h2>
      {#if sourceNote}
        <span class="source-note">{sourceNote}</span>
      {/if}
    </div>

    <div class="controls">
      <div class="segmented" role="group" aria-label="Mätvärde">
        <button
          class:active={metric === 'pct'}
          onclick={() => {
            userPickedMetric = true
            metric = 'pct'
          }}
        >
          %
        </button>
        <button
          class:active={metric === 'volt'}
          onclick={() => {
            userPickedMetric = true
            metric = 'volt'
          }}
        >
          Volt
        </button>
      </div>

      <div class="segmented" role="group" aria-label="Tidsintervall">
        {#each [1, 2, 7, 30, 365] as d}
          <button class:active={days === d} onclick={() => onDaysChange(d)}>
            {d === 1 ? '24h' : d === 2 ? '48h' : d === 365 ? '1 år' : d + 'd'}
          </button>
        {/each}
      </div>
    </div>
  </div>

  {#if latest}
    <div class="stats">
      <div class="stat">
        <span class="stat-label">Ström</span>
        <span class="stat-value">
          {#if isUsb}
            USB <span class="stat-sub">{latest.v_bat.toFixed(2)} V</span>
          {:else}
            {latest.p_bat}% <span class="stat-sub">{latest.v_bat.toFixed(2)} V</span>
          {/if}
        </span>
      </div>

      <div class="stat">
        <span class="stat-label">Firmware</span>
        <span class="stat-value mono">{latest.version || 'unknown'}</span>
      </div>

      <div class="stat">
        <span class="stat-label">Senast sedd</span>
        <span class="stat-value" title={new Date(latest.timestamp).toLocaleString('sv-SE')}>
          {formatRelative(latest.timestamp)}
        </span>
      </div>

      {#if avgIntervalLabel}
        <div class="stat">
          <span class="stat-label">Poll-intervall</span>
          <span class="stat-value">{avgIntervalLabel}</span>
        </div>
      {/if}
    </div>

    <div bind:this={chartContainer} class="plot-container"></div>
  {:else}
    <p class="empty">Ingen batteritelemetri för vald period.</p>
  {/if}
</section>

<style>
  .telemetry {
    margin-top: 1.5rem;
    padding: 1.15rem 1.25rem 1rem;
    background: #f3f2ec;
    border: 1px solid #dfddd4;
    border-radius: 10px;
    font-family: "Helvetica Neue", Helvetica, Arial, system-ui, sans-serif;
    color: #161616;
  }

  .top-row {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 0.75rem;
    flex-wrap: wrap;
    padding-bottom: 0.8rem;
    border-bottom: 1px solid #d9d7ce;
  }

  .heading {
    display: flex;
    align-items: baseline;
    gap: 0.5rem;
  }

  h2 {
    margin: 0;
    font-size: 0.78rem;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.1em;
    color: #555;
  }

  .source-note {
    font-size: 0.72rem;
    color: #888;
  }

  .controls {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    flex-wrap: wrap;
  }

  .segmented {
    display: inline-flex;
    background: #e8e6de;
    padding: 2px;
    border-radius: 6px;
    gap: 1px;
  }

  .segmented button {
    background: transparent;
    border: none;
    border-radius: 4px;
    font-family: inherit;
    font-size: 0.74rem;
    font-weight: 500;
    padding: 0.22rem 0.55rem;
    cursor: pointer;
    color: #555;
    transition: background 0.12s, color 0.12s;
  }

  .segmented button:hover {
    color: #161616;
  }

  .segmented button.active {
    background: #161616;
    color: #f3f2ec;
    font-weight: 600;
  }

  .stats {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(120px, 1fr));
    gap: 0.75rem 1rem;
    padding: 0.85rem 0 0.65rem;
  }

  .stat {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
  }

  .stat-label {
    font-size: 0.68rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.08em;
    color: #777;
  }

  .stat-value {
    font-size: 1.05rem;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
    letter-spacing: -0.01em;
    color: #161616;
  }

  .stat-sub {
    font-size: 0.82rem;
    font-weight: 400;
    color: #666;
    margin-left: 0.15rem;
  }

  .mono {
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    font-size: 0.95rem;
    font-weight: 600;
  }

  .empty {
    font-size: 0.85rem;
    color: #777;
    margin: 0.85rem 0 0.25rem;
  }

  .plot-container {
    width: 100%;
    margin-top: 0.25rem;
  }

  .plot-container :global(svg) {
    display: block;
    width: 100%;
    height: auto;
    overflow: visible;
  }

  .plot-container :global([aria-label='tip'] text) {
    fill: #161616;
    font-weight: 500;
  }
</style>
