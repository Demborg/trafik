<script lang="ts">
  import * as Plot from '@observablehq/plot'
  import { onMount } from 'svelte'
  import type { TelemetryResponse } from '../lib/types'

  interface Props {
    telemetry: TelemetryResponse | null
    days: number
    selectedDevice: string
    sourceNote?: string | null
    onDaysChange: (days: number) => void
    onDeviceChange: (device: string) => void
  }

  let {
    telemetry,
    days,
    selectedDevice,
    sourceNote = null,
    onDaysChange,
    onDeviceChange,
  }: Props = $props()

  type MetricMode = 'pct' | 'volt' | 'active' | 'interval'
  let metric: MetricMode = $state('pct')
  let userPickedMetric = $state(false)
  let chartContainer: HTMLDivElement | undefined = $state()
  let containerWidth = $state(760)

  const points = $derived(telemetry?.points ?? [])
  const summary = $derived(telemetry?.summary ?? null)
  const devices = $derived(telemetry?.devices ?? [])
  const byVersion = $derived(telemetry?.by_version ?? [])
  const latest = $derived(points.length > 0 ? points[points.length - 1] : null)
  const isUsb = $derived(latest !== null && latest.v_bat < 2.5)
  const hasRich = $derived(summary?.has_rich_telemetry ?? false)
  const hasIntervals = $derived(points.some((p) => (p.actual_interval_s ?? 0) > 0))

  // Auto-select Voltage when all readings are 0% (USB powered); fall back if active tab lacks rich data.
  $effect(() => {
    if (!userPickedMetric && points.length > 0) {
      const hasPct = points.some((p) => p.p_bat > 0)
      metric = hasPct ? 'pct' : 'volt'
    }
    if (metric === 'active' && !hasRich) {
      metric = isUsb ? 'volt' : 'pct'
    }
    if (metric === 'interval' && !hasIntervals) {
      metric = isUsb ? 'volt' : 'pct'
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

  function formatDurationSec(sec: number): string {
    if (!sec || sec <= 0) return '—'
    if (sec < 90) return `${Math.round(sec)}s`
    const mins = sec / 60
    return mins < 10 ? `${mins.toFixed(1)} min` : `${Math.round(mins)} min`
  }

  function formatMs(ms: number): string {
    if (!ms || ms <= 0) return '—'
    if (ms >= 1000) return `${(ms / 1000).toFixed(2)}s`
    return `${Math.round(ms)} ms`
  }

  const powerSegments = $derived.by(() => {
    const p = summary?.power
    if (!p || p.total_mah_day <= 0) return []
    const total = p.total_mah_day
    return [
      {
        key: 'wifi',
        label: 'WiFi',
        mah: p.wifi_mah_day,
        pct: Math.round((p.wifi_mah_day / total) * 100),
        color: '#161616',
      },
      {
        key: 'epd',
        label: 'E-ink',
        mah: p.epd_mah_day,
        pct: Math.round((p.epd_mah_day / total) * 100),
        color: '#5c5a54',
      },
      {
        key: 'cpu',
        label: 'CPU',
        mah: p.cpu_mah_day,
        pct: Math.round((p.cpu_mah_day / total) * 100),
        color: '#9a978e',
      },
      {
        key: 'sleep',
        label: 'Vila',
        mah: p.sleep_mah_day,
        pct: Math.round((p.sleep_mah_day / total) * 100),
        color: '#d2cfc5',
      },
    ]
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

    const versionMarks: Plot.Markish[] =
      versionChanges.length > 0 && versionChanges.length <= 5
        ? [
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
          ]
        : []

    const xAxis = {
      label: null,
      ticks: containerWidth < 460 ? 4 : 6,
      tickFormat: (d: Date) =>
        days <= 2
          ? d.toLocaleTimeString('sv-SE', { hour: '2-digit', minute: '2-digit' })
          : d.toLocaleDateString('sv-SE', { month: 'short', day: 'numeric' }),
    }

    const basePlotStyle = {
      background: 'transparent',
      fontFamily: '"Helvetica Neue", Helvetica, Arial, system-ui, sans-serif',
      fontSize: '11px',
      color: '#666',
      overflow: 'visible',
    }

    let chart: SVGSVGElement | HTMLElement

    if (metric === 'active') {
      const richData = data
        .filter((d) => (d.awake_ms ?? 0) > 0)
        .map((d) => {
          const pollDiv = Math.max(1, d.polls ?? 1)
          return {
            ...d,
            pollDiv,
            awakeSec: (d.awake_ms ?? 0) / 1000 / pollDiv,
            wifiSec: (d.wifi_ms ?? 0) / 1000 / pollDiv,
            epdSec: (d.epd_ms ?? 0) / 1000 / pollDiv,
          }
        })

      const yMax = Math.max(2, ...richData.map((d) => d.awakeSec)) * 1.15
      chart = Plot.plot({
        style: basePlotStyle,
        width: Math.max(300, containerWidth),
        height: 180,
        marginTop: 14,
        marginRight: 12,
        marginBottom: 28,
        marginLeft: 44,
        x: xAxis,
        y: {
          label: null,
          domain: [0, yMax],
          ticks: 4,
          tickFormat: (d: number) => `${d.toFixed(1)}s`,
        },
        marks: [
          Plot.gridY({ stroke: '#e5e3dc', strokeOpacity: 1 }),
          Plot.ruleY([0], { stroke: '#cfcdc5' }),
          ...versionMarks,
          Plot.areaY(richData, {
            x: 'ts',
            y: 'awakeSec',
            fill: '#161616',
            fillOpacity: 0.05,
            curve: 'monotone-x',
          }),
          Plot.lineY(richData, {
            x: 'ts',
            y: 'awakeSec',
            stroke: '#b5b2a8',
            strokeWidth: 1.5,
            strokeDasharray: '3,3',
          }),
          Plot.lineY(richData, {
            x: 'ts',
            y: 'epdSec',
            stroke: '#6c6a63',
            strokeWidth: 1.75,
          }),
          Plot.lineY(richData, {
            x: 'ts',
            y: 'wifiSec',
            stroke: '#161616',
            strokeWidth: 2,
          }),
          Plot.dot(
            richData,
            Plot.pointerX({
              x: 'ts',
              y: 'wifiSec',
              r: 4,
              fill: '#161616',
              stroke: '#f3f2ec',
              strokeWidth: 2,
            }),
          ),
          Plot.tip(
            richData,
            Plot.pointerX({
              x: 'ts',
              y: 'wifiSec',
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
                const fails = d.net_fail ? ` · ${d.net_fail} fel` : ''
                const batchPart = d.pollDiv > 1 ? `${d.pollDiv} polls · ` : ''
                const perPoll = d.pollDiv > 1 ? '/poll' : ''
                return [
                  `${timeStr} (${batchPart}${d.wakes ?? 0} wakes${fails})`,
                  `WiFi${perPoll}: ${formatMs((d.wifi_ms ?? 0) / d.pollDiv)} (conn ${formatMs(d.wifi_conn_ms ?? 0)})`,
                  `E-ink${perPoll}: ${formatMs((d.epd_ms ?? 0) / d.pollDiv)} (${d.epd_full ?? 0}F/${d.epd_part ?? 0}P/${d.epd_skip ?? 0}S)`,
                  `Vaken${perPoll}: ${formatMs((d.awake_ms ?? 0) / d.pollDiv)} · totalt ${d.sleep_s ?? 0}s vila`,
                ].join('\n')
              },
            }),
          ),
        ],
      })
    } else if (metric === 'interval') {
      const intData = data
        .filter((d) => (d.actual_interval_s ?? 0) > 0)
        .map((d) => ({
          ...d,
          actualMin: (d.actual_interval_s ?? 0) / 60,
          suggestedMin: (d.suggested_sleep_s ?? 0) > 0 ? (d.suggested_sleep_s ?? 0) / 60 : null,
        }))

      const yMax = Math.max(
        5,
        ...intData.map((d) => Math.max(d.actualMin, d.suggestedMin ?? 0)),
      ) * 1.15

      chart = Plot.plot({
        style: basePlotStyle,
        width: Math.max(300, containerWidth),
        height: 180,
        marginTop: 14,
        marginRight: 12,
        marginBottom: 28,
        marginLeft: 44,
        x: xAxis,
        y: {
          label: null,
          domain: [0, yMax],
          ticks: 4,
          tickFormat: (d: number) => `${Math.round(d)}m`,
        },
        marks: [
          Plot.gridY({ stroke: '#e5e3dc', strokeOpacity: 1 }),
          Plot.ruleY([0], { stroke: '#cfcdc5' }),
          ...versionMarks,
          Plot.lineY(
            intData.filter((d) => d.suggestedMin !== null),
            {
              x: 'ts',
              y: 'suggestedMin',
              stroke: '#8a877e',
              strokeWidth: 1.5,
              strokeDasharray: '4,3',
              curve: 'step-after',
            },
          ),
          Plot.lineY(intData, {
            x: 'ts',
            y: 'actualMin',
            stroke: '#161616',
            strokeWidth: 2,
          }),
          Plot.dot(
            intData,
            Plot.pointerX({
              x: 'ts',
              y: 'actualMin',
              r: 4,
              fill: '#161616',
              stroke: '#f3f2ec',
              strokeWidth: 2,
            }),
          ),
          Plot.tip(
            intData,
            Plot.pointerX({
              x: 'ts',
              y: 'actualMin',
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
                const lines = [
                  timeStr,
                  `Faktiskt: ${formatDurationSec(d.actual_interval_s ?? 0)}`,
                ]
                if (d.suggested_sleep_s) {
                  lines.push(`Föreslaget: ${formatDurationSec(d.suggested_sleep_s)}`)
                }
                if (d.wakes) {
                  lines.push(`Wakes: ${d.wakes}${d.net_fail ? ` · ${d.net_fail} nätfel` : ''}`)
                }
                return lines.join('\n')
              },
            }),
          ),
        ],
      })
    } else {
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

      marks.push(...versionMarks)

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
        Plot.dot(
          data,
          Plot.pointerX({
            x: 'ts',
            y: yKey,
            r: 4,
            fill: '#161616',
            stroke: '#f3f2ec',
            strokeWidth: 2,
          }),
        ),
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
              const batStr =
                d.v_bat < 2.5
                  ? `USB (${d.v_bat.toFixed(2)} V)`
                  : `${d.p_bat}% · ${d.v_bat.toFixed(2)} V`
              const lines = [timeStr, batStr]
              if (d.wakes || d.wifi_conn_ms) {
                const rssiPart = d.rssi ? ` · ${d.rssi} dBm` : ''
                lines.push(
                  `${d.wakes ?? 0} wakes · WiFi ${formatMs(d.wifi_conn_ms ?? 0)}${rssiPart}`,
                )
              }
              if (d.reset_reason && d.reset_reason !== 'deepsleep') {
                lines.push(`Reset: ${d.reset_reason} (boot #${d.boot_count ?? 0})`)
              }
              const devPart = d.device_id ? ` · ${d.device_id}` : ''
              lines.push(`fw ${d.version || 'unknown'}${devPart}`)
              return lines.join('\n')
            },
          }),
        ),
      )

      chart = Plot.plot({
        style: basePlotStyle,
        width: Math.max(300, containerWidth),
        height: 180,
        marginTop: 14,
        marginRight: 12,
        marginBottom: 28,
        marginLeft: 44,
        x: xAxis,
        y: {
          label: null,
          domain: yDomain,
          ticks: 4,
          tickFormat: (d: number) => (isVolt ? `${d.toFixed(1)} V` : `${d}%`),
        },
        marks,
      })
    }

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
      {#if telemetry && telemetry.total_points > 0}
        <span class="source-note">{telemetry.total_points} polls</span>
      {/if}
    </div>

    <div class="controls">
      {#if devices.length > 1}
        <div class="segmented" role="group" aria-label="Enhet">
          <button class:active={selectedDevice === ''} onclick={() => onDeviceChange('')}>
            Alla
          </button>
          {#each devices as dev}
            <button
              class:active={selectedDevice === dev}
              class="mono-btn"
              onclick={() => onDeviceChange(dev)}
            >
              {dev}
            </button>
          {/each}
        </div>
      {/if}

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
        {#if hasRich}
          <button
            class:active={metric === 'active'}
            onclick={() => {
              userPickedMetric = true
              metric = 'active'
            }}
          >
            Aktiv tid
          </button>
        {/if}
        {#if hasIntervals}
          <button
            class:active={metric === 'interval'}
            onclick={() => {
              userPickedMetric = true
              metric = 'interval'
            }}
          >
            Intervall
          </button>
        {/if}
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

  {#if latest && summary}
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
        {#if summary.measured_mv_day && summary.measured_mv_day > 0}
          <span class="stat-meta">
            −{summary.measured_pct_day?.toFixed(1)}%/d · −{summary.measured_mv_day.toFixed(0)} mV/d
            {#if summary.measured_days_left}
              · ~{Math.round(summary.measured_days_left)} d kvar
            {/if}
          </span>
        {/if}
      </div>

      <div class="stat">
        <span class="stat-label">Poll-intervall</span>
        <span class="stat-value">{formatDurationSec(summary.median_poll_s)}</span>
        {#if summary.avg_suggested_s > 0}
          <span class="stat-meta">
            mål {formatDurationSec(summary.avg_suggested_s)}
            {#if summary.poll_adherence > 0}
              ({Math.round(summary.poll_adherence * 100)}%)
            {/if}
          </span>
        {/if}
      </div>

      {#if hasRich}
        <div class="stat">
          <span class="stat-label">Skärm / Nät</span>
          <span class="stat-value">{summary.wakes_per_poll.toFixed(1)}×</span>
          <span class="stat-meta">{summary.total_wakes} wakes · {summary.rich_polls} polls</span>
        </div>

        <div class="stat">
          <span class="stat-label">Aktiv tid</span>
          <span class="stat-value">{summary.duty_cycle_pct.toFixed(2)}%</span>
          {#if summary.power}
            <span class="stat-meta">
              ~{summary.power.total_mah_day.toFixed(1)} mAh/d (~{Math.round(
                summary.power.est_days_on_2000mah,
              )} d)
            </span>
          {/if}
        </div>
      {/if}

      <div class="stat">
        <span class="stat-label">Firmware</span>
        <span class="stat-value mono">{latest.version || 'unknown'}</span>
        <span class="stat-meta" title={new Date(latest.timestamp).toLocaleString('sv-SE')}>
          sedd {formatRelative(latest.timestamp)}
        </span>
      </div>
    </div>

    {#if metric === 'active'}
      <div class="chart-legend">
        <span><i class="swatch" style="background:#161616"></i>WiFi</span>
        <span><i class="swatch" style="background:#6c6a63"></i>E-ink</span>
        <span><i class="swatch dashed"></i>Totalt vaken</span>
      </div>
    {:else if metric === 'interval'}
      <div class="chart-legend">
        <span><i class="swatch" style="background:#161616"></i>Faktiskt intervall</span>
        <span><i class="swatch dashed"></i>Föreslaget (backend)</span>
      </div>
    {/if}

    <div bind:this={chartContainer} class="plot-container"></div>

    {#if hasRich && summary.power}
      <div class="breakdown">
        <div class="power-bar-section">
          <div class="section-header">
            <span class="section-title">Estimerad energifördelning</span>
            <span class="section-hint">
              Modell: WiFi 110 mA · E-ink 35 mA · CPU 25 mA · Vila 0.1 mA (2000 mAh LiPo)
            </span>
          </div>

          <div class="stacked-bar" aria-label="Energifördelning per delsystem">
            {#each powerSegments as seg}
              {#if seg.pct > 0}
                <div
                  class="bar-seg"
                  style="width: {Math.max(2, seg.pct)}%; background: {seg.color};"
                  title="{seg.label}: {seg.mah.toFixed(2)} mAh/d ({seg.pct}%)"
                ></div>
              {/if}
            {/each}
          </div>

          <div class="power-legend">
            {#each powerSegments as seg}
              <div class="power-item">
                <i class="dot" style="background: {seg.color};"></i>
                <span class="power-name">{seg.label}</span>
                <span class="power-val">{seg.pct}%</span>
                <span class="power-sub">{seg.mah.toFixed(1)} mAh/d</span>
              </div>
            {/each}
          </div>
        </div>

        <div class="scheme-grid">
          <div class="scheme-card">
            <span class="stat-label">WiFi & Nätverk</span>
            <span class="scheme-main">
              {formatMs(summary.avg_wifi_conn_ms)} <span class="stat-sub">ansl.</span>
            </span>
            <span class="stat-meta">
              HTTP {formatMs(summary.avg_http_ms)} · {summary.avg_rssi
                ? `${Math.round(summary.avg_rssi)} dBm`
                : '—'} · {summary.net_fails} fel
            </span>
          </div>

          <div class="scheme-card">
            <span class="stat-label">E-ink uppdateringar</span>
            <span class="scheme-main">
              {summary.epd_part} del <span class="stat-sub">/ {summary.epd_full} full</span>
            </span>
            <span class="stat-meta">
              {summary.epd_skip} överhoppade · snitt {formatMs(summary.avg_epd_ms)}
            </span>
          </div>

          <div class="scheme-card">
            <span class="stat-label">Stabilitet</span>
            <span class="scheme-main">
              {summary.resets} <span class="stat-sub">omstarter</span>
            </span>
            <span class="stat-meta">
              {summary.brownouts} brownout · {summary.net_fails} nätverksfel
            </span>
          </div>

          <div class="scheme-card">
            <span class="stat-label">Backend & Cache</span>
            <span class="scheme-main">
              {summary.sl_cache_hit_pct.toFixed(0)}% <span class="stat-sub">SL-cache</span>
            </span>
            <span class="stat-meta">svarstid {formatMs(summary.avg_req_ms)}</span>
          </div>
        </div>
      </div>
    {:else}
      <p class="rich-hint">
        Detaljerad effekttelemetri (WiFi/E-ink/wakes/resets) visas så snart enheten kör den
        uppdaterade firmwaren.
      </p>
    {/if}

    {#if byVersion.length > 1 || (byVersion.length === 1 && hasRich)}
      <div class="version-section">
        <div class="section-header">
          <span class="section-title">Jämförelse per firmware</span>
        </div>
        <div class="table-wrap">
          <table>
            <thead>
              <tr>
                <th>FW</th>
                <th>Polls</th>
                <th>Intervall</th>
                <th>Skärm/Nät</th>
                <th>WiFi</th>
                <th>Aktiv</th>
                <th>Est. mAh/d</th>
                <th>Uppmätt</th>
                <th>Fel/Omst</th>
              </tr>
            </thead>
            <tbody>
              {#each byVersion as row}
                <tr>
                  <td class="mono">{row.version}</td>
                  <td>{row.summary.polls}</td>
                  <td>{formatDurationSec(row.summary.median_poll_s)}</td>
                  <td>
                    {row.summary.has_rich_telemetry
                      ? `${row.summary.wakes_per_poll.toFixed(1)}×`
                      : '—'}
                  </td>
                  <td>
                    {row.summary.avg_wifi_conn_ms > 0
                      ? formatMs(row.summary.avg_wifi_conn_ms)
                      : '—'}
                  </td>
                  <td>
                    {row.summary.has_rich_telemetry
                      ? `${row.summary.duty_cycle_pct.toFixed(2)}%`
                      : '—'}
                  </td>
                  <td>
                    {row.summary.power ? `${row.summary.power.total_mah_day.toFixed(1)}` : '—'}
                  </td>
                  <td>
                    {row.summary.measured_mv_day
                      ? `−${row.summary.measured_mv_day.toFixed(0)} mV/d`
                      : '—'}
                  </td>
                  <td>
                    {row.summary.has_rich_telemetry
                      ? `${row.summary.net_fails}/${row.summary.resets}`
                      : '—'}
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      </div>
    {/if}
  {:else}
    <p class="empty">Ingen batteritelemetri för vald period.</p>
  {/if}
</section>

<style>
  .telemetry {
    margin-top: 1.5rem;
    padding: 1.15rem 1.25rem 1.1rem;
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
    font-variant-numeric: tabular-nums;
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

  .segmented button.mono-btn {
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    font-size: 0.7rem;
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
    grid-template-columns: repeat(auto-fit, minmax(135px, 1fr));
    gap: 0.75rem 1rem;
    padding: 0.85rem 0 0.65rem;
  }

  .stat {
    display: flex;
    flex-direction: column;
    gap: 0.12rem;
  }

  .stat-label {
    font-size: 0.67rem;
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
    font-size: 0.8rem;
    font-weight: 400;
    color: #666;
    margin-left: 0.12rem;
  }

  .stat-meta {
    font-size: 0.71rem;
    color: #777;
    font-variant-numeric: tabular-nums;
  }

  .mono {
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    font-size: 0.9rem;
    font-weight: 600;
  }

  .chart-legend {
    display: flex;
    gap: 1rem;
    font-size: 0.71rem;
    color: #666;
    margin: 0.1rem 0 0.15rem;
  }

  .chart-legend span {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }

  .swatch {
    display: inline-block;
    width: 14px;
    height: 2px;
    vertical-align: middle;
  }

  .swatch.dashed {
    border-top: 2px dashed #8a877e;
    height: 0;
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

  .breakdown {
    margin-top: 0.9rem;
    padding-top: 0.85rem;
    border-top: 1px solid #d9d7ce;
    display: flex;
    flex-direction: column;
    gap: 0.85rem;
  }

  .section-header {
    display: flex;
    justify-content: space-between;
    align-items: baseline;
    flex-wrap: wrap;
    gap: 0.4rem;
    margin-bottom: 0.4rem;
  }

  .section-title {
    font-size: 0.7rem;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.08em;
    color: #555;
  }

  .section-hint {
    font-size: 0.68rem;
    color: #888;
  }

  .stacked-bar {
    display: flex;
    height: 10px;
    border-radius: 5px;
    overflow: hidden;
    background: #e5e3dc;
    gap: 1px;
  }

  .bar-seg {
    height: 100%;
    transition: width 0.2s ease;
  }

  .power-legend {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem 1.25rem;
    margin-top: 0.45rem;
    font-size: 0.75rem;
    font-variant-numeric: tabular-nums;
  }

  .power-item {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }

  .dot {
    width: 8px;
    height: 8px;
    border-radius: 2px;
    display: inline-block;
  }

  .power-name {
    color: #555;
  }

  .power-val {
    font-weight: 700;
    color: #161616;
  }

  .power-sub {
    color: #777;
    font-size: 0.71rem;
  }

  .scheme-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
    gap: 0.65rem;
  }

  .scheme-card {
    background: #ebe9e1;
    border: 1px solid #dfddd4;
    border-radius: 6px;
    padding: 0.55rem 0.7rem;
    display: flex;
    flex-direction: column;
    gap: 0.14rem;
  }

  .scheme-main {
    font-size: 0.95rem;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
    color: #161616;
  }

  .rich-hint {
    margin: 0.75rem 0 0;
    padding-top: 0.65rem;
    border-top: 1px solid #e2e0d7;
    font-size: 0.75rem;
    color: #777;
  }

  .version-section {
    margin-top: 0.9rem;
    padding-top: 0.8rem;
    border-top: 1px solid #d9d7ce;
  }

  .table-wrap {
    overflow-x: auto;
  }

  table {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.76rem;
    font-variant-numeric: tabular-nums;
  }

  th {
    text-align: left;
    font-size: 0.65rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: #777;
    padding: 0.3rem 0.45rem 0.35rem 0;
    border-bottom: 1px solid #d9d7ce;
    white-space: nowrap;
  }

  td {
    padding: 0.35rem 0.45rem 0.35rem 0;
    border-bottom: 1px solid #e5e3dc;
    color: #161616;
    white-space: nowrap;
  }

  tbody tr:last-child td {
    border-bottom: none;
  }
</style>
