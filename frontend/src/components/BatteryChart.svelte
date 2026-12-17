<script lang="ts">
  import * as Plot from '@observablehq/plot'
  import type { BatteryPoint } from '../lib/types'

  interface Props {
    points: BatteryPoint[]
    days: number
    sourceNote?: string | null
    onDaysChange: (days: number) => void
  }

  let { points, days, sourceNote = null, onDaysChange }: Props = $props()

  let chartContainer: HTMLDivElement | undefined = $state()

  $effect(() => {
    if (!chartContainer) return
    if (points.length === 0) {
      chartContainer.innerHTML = ''
      return
    }

    const data = points.map((p) => ({
      ...p,
      timestamp: new Date(p.timestamp),
    }))

    const vMin = Math.min(...data.map((d) => d.v_bat))
    const vMax = Math.max(...data.map((d) => d.v_bat))
    const vRange = vMax - vMin || 1

    const chart = Plot.plot({
      style: {
        background: 'transparent',
        fontFamily: 'monospace',
        fontSize: '10px',
        color: '#444',
      },
      width: 780,
      height: 190,
      marginRight: 44,
      x: {
        label: null,
        grid: true,
        tickFormat: (d: Date) =>
          days <= 2
            ? d.toLocaleTimeString('sv-SE', { hour: '2-digit', minute: '2-digit' })
            : d.toLocaleDateString('sv-SE', { month: 'short', day: 'numeric' }),
      },
      y: {
        label: 'batteri (%)',
        domain: [0, 100],
        grid: true,
      },
      marks: [
        Plot.ruleY([0]),
        Plot.lineY(data, {
          x: 'timestamp',
          y: 'p_bat',
          stroke: 'version',
          strokeWidth: 2,
          curve: 'step-after',
        }),
        Plot.axisY({
          anchor: 'right',
          label: 'volt (V)',
          ticks: 5,
          domain: [vMin, vMax],
          tickFormat: (d: number) => d.toFixed(1),
        }),
        Plot.lineY(data, {
          x: 'timestamp',
          y: (d) => ((d.v_bat - vMin) / vRange) * 100,
          stroke: 'version',
          strokeWidth: 1,
          strokeDasharray: '2,2',
          opacity: 0.55,
        }),
        Plot.tip(
          data,
          Plot.pointer({
            x: 'timestamp',
            y: 'p_bat',
            title: (d) =>
              `${d.timestamp.toLocaleString('sv-SE')}\n${d.p_bat}% (${d.v_bat.toFixed(2)}V)\n${d.version || 'unknown'}`,
          }),
        ),
      ],
      color: {
        scheme: 'Tableau10',
      },
    })

    chartContainer.innerHTML = ''
    chartContainer.appendChild(chart)
  })

  const latest = $derived(points.length > 0 ? points[points.length - 1] : null)
</script>

<section class="battery">
  <div class="header-with-controls">
    <div class="title-group">
      <h2>Telemetri · Batteri</h2>
      {#if sourceNote}
        <span class="note">{sourceNote}</span>
      {/if}
    </div>
    <div class="controls">
      {#each [1, 2, 7, 30, 365] as d}
        <button class:active={days === d} onclick={() => onDaysChange(d)}>
          {d === 1 ? '24h' : d === 2 ? '48h' : d === 365 ? '1 år' : d + 'd'}
        </button>
      {/each}
    </div>
  </div>

  {#if latest}
    <div class="battery-status">
      <span><strong>{latest.p_bat}%</strong> · {latest.v_bat.toFixed(2)}V</span>
      <span class="meta">
        fw {latest.version || 'unknown'} · {new Date(latest.timestamp).toLocaleString('sv-SE')}
      </span>
    </div>
    <div bind:this={chartContainer} class="plot-container"></div>
  {:else}
    <p class="empty">Ingen batteritelemetri för vald period.</p>
  {/if}
</section>

<style>
  .battery {
    margin-top: 1.5rem;
    padding: 0.9rem 1rem;
    background: #f6f6f4;
    border: 1px solid #e4e3de;
    border-radius: 8px;
  }

  .header-with-controls {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 0.5rem;
    flex-wrap: wrap;
    border-bottom: 1px solid #e4e3de;
    padding-bottom: 0.5rem;
    margin-bottom: 0.6rem;
  }

  .title-group {
    display: flex;
    align-items: baseline;
    gap: 0.6rem;
  }

  h2 {
    font-size: 0.8rem;
    text-transform: uppercase;
    letter-spacing: 0.08em;
    color: #555;
    margin: 0;
  }

  .note {
    font-size: 0.72rem;
    color: #888;
  }

  .controls {
    display: flex;
    gap: 0.35rem;
  }

  .controls button {
    background: #fff;
    border: 1px solid #d7d6d0;
    border-radius: 4px;
    font-family: inherit;
    font-size: 0.72rem;
    padding: 2px 7px;
    cursor: pointer;
    color: #555;
  }

  .controls button.active {
    background: #1a1a1a;
    color: #fff;
    border-color: #1a1a1a;
  }

  .battery-status {
    display: flex;
    justify-content: space-between;
    align-items: baseline;
    flex-wrap: wrap;
    gap: 0.5rem;
    font-size: 0.85rem;
    margin-bottom: 0.35rem;
  }

  .meta {
    color: #777;
    font-size: 0.75rem;
  }

  .empty {
    font-size: 0.8rem;
    color: #888;
    margin: 0.5rem 0 0;
  }

  .plot-container {
    width: 100%;
    margin-top: 0.25rem;
  }

  .plot-container :global(svg) {
    width: 100%;
    max-width: 100%;
    height: auto;
    overflow: visible;
  }
</style>
