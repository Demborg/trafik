import type { DepartureView, LayoutId, RenderState } from './types'

export const EINK_WIDTH = 800
export const EINK_HEIGHT = 480

const PAPER = '#f3f2ec'
const INK = '#161616'

export const LAYOUTS: { id: LayoutId; name: string; summary: string }[] = [
  {
    id: 'poster',
    name: 'Hallway Hero',
    summary: 'Huge next train + weather card + bottom bar with next 3 trains',
  },
  {
    id: 'ultra',
    name: 'Max Distance',
    summary: 'Oversized centered countdown readable from 5+ meters away',
  },
  {
    id: 'split',
    name: 'Transit + Weather',
    summary: '2/3 departure list with hero first row, 1/3 clock & weather forecast',
  },
  {
    id: 'minimal',
    name: 'Swiss Minimal',
    summary: 'Clean typographic layout with generous e-ink whitespace',
  },
]

const FONT_SANS = '"Helvetica Neue", Helvetica, Arial, system-ui, sans-serif'

function upcomingTrains(state: RenderState): { minutes: number; dep: DepartureView }[] {
  const out: { minutes: number; dep: DepartureView }[] = []
  for (const dep of state.northbound) {
    const mins = Math.floor((dep.departure - state.nowUnix) / 60)
    if (mins >= 0) {
      out.push({ minutes: mins, dep })
    }
  }
  return out
}

function formatClock(unixSec: number): string {
  const d = new Date(unixSec * 1000)
  return d.toLocaleTimeString('sv-SE', { hour: '2-digit', minute: '2-digit' })
}

function formatShortDate(unixSec: number): string {
  const d = new Date(unixSec * 1000)
  const days = ['Sön', 'Mån', 'Tis', 'Ons', 'Tor', 'Fre', 'Lör']
  const months = ['jan', 'feb', 'mar', 'apr', 'maj', 'jun', 'jul', 'aug', 'sep', 'okt', 'nov', 'dec']
  return `${days[d.getDay()]} ${d.getDate()} ${months[d.getMonth()]}`
}

function formatMinLabel(minutes: number): string {
  return minutes === 0 ? 'Nu' : `${minutes}`
}

function shortDest(dest: string): string {
  if (dest === 'Hässelby strand') return 'Hässelby'
  return dest
}

function drawRoundedRect(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  r: number,
  fill: boolean,
  stroke = false,
) {
  ctx.beginPath()
  ctx.roundRect(x, y, w, h, r)
  if (fill) ctx.fill()
  if (stroke) ctx.stroke()
}

function drawLineBadge(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  line: string,
  size = 34,
) {
  const w = Math.round(size * 1.35)
  const h = size
  ctx.fillStyle = INK
  drawRoundedRect(ctx, x, y, w, h, 6, true)
  ctx.fillStyle = PAPER
  ctx.font = `700 ${Math.round(size * 0.62)}px ${FONT_SANS}`
  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  ctx.fillText(line, x + w / 2, y + h / 2 + 1)
  ctx.fillStyle = INK
  ctx.textAlign = 'left'
  ctx.textBaseline = 'alphabetic'
}

function drawBatteryIcon(
  ctx: CanvasRenderingContext2D,
  rightX: number,
  centerY: number,
  pct: number,
  charging?: boolean,
) {
  const bodyW = 34
  const bodyH = 16
  const nubW = 3
  const nubH = 8
  const bx = rightX - bodyW - nubW
  const by = centerY - bodyH / 2

  ctx.strokeStyle = INK
  ctx.fillStyle = INK
  ctx.lineWidth = 2
  ctx.strokeRect(bx, by, bodyW, bodyH)
  ctx.fillRect(bx + bodyW, centerY - nubH / 2, nubW, nubH)

  const clamped = Math.max(0, Math.min(100, pct))
  const fillW = Math.round(((bodyW - 6) * clamped) / 100)
  if (fillW > 0) {
    ctx.fillRect(bx + 3, by + 3, fillW, bodyH - 6)
  }

  ctx.font = `600 18px ${FONT_SANS}`
  ctx.textAlign = 'right'
  ctx.textBaseline = 'middle'
  const label = charging ? 'USB' : `${clamped}%`
  ctx.fillText(label, bx - 8, centerY + 1)
  ctx.textAlign = 'left'
  ctx.textBaseline = 'alphabetic'
}

/**
 * Simple 1-bit monochrome geometric weather icons (maps 1:1 to GxEPD2 primitives).
 * SMHI symbol codes:
 * 1-2: clear/nearly clear, 3-4: partly cloudy, 5-6: cloudy/overcast, 7: fog,
 * 8-10/18-20: rain, 11/21: thunder, 12-17/22-27: sleet/snow.
 */
function drawWeatherIcon(
  ctx: CanvasRenderingContext2D,
  cx: number,
  cy: number,
  size: number,
  symbol: number,
) {
  ctx.save()
  ctx.strokeStyle = INK
  ctx.fillStyle = INK
  ctx.lineCap = 'round'
  ctx.lineJoin = 'round'
  const s = size / 64

  const drawSun = (x: number, y: number, r: number) => {
    ctx.lineWidth = Math.max(2, 3 * s)
    ctx.beginPath()
    ctx.arc(x, y, r, 0, Math.PI * 2)
    ctx.stroke()
    for (let i = 0; i < 8; i++) {
      const a = (i * Math.PI) / 4
      ctx.beginPath()
      ctx.moveTo(x + Math.cos(a) * (r + 5 * s), y + Math.sin(a) * (r + 5 * s))
      ctx.lineTo(x + Math.cos(a) * (r + 11 * s), y + Math.sin(a) * (r + 11 * s))
      ctx.stroke()
    }
  }

  const drawCloud = (x: number, y: number, scale = 1, filled = false) => {
    const k = s * scale
    ctx.lineWidth = Math.max(2, 3 * s)
    ctx.beginPath()
    ctx.moveTo(x - 18 * k, y + 8 * k)
    ctx.lineTo(x + 18 * k, y + 8 * k)
    ctx.arc(x + 16 * k, y - 1 * k, 9 * k, Math.PI * 0.5, -Math.PI * 0.45, true)
    ctx.arc(x + 4 * k, y - 9 * k, 12 * k, -Math.PI * 0.15, Math.PI * 1.05, true)
    ctx.arc(x - 13 * k, y - 1 * k, 9 * k, -Math.PI * 0.65, Math.PI * 0.5, true)
    ctx.closePath()
    ctx.fillStyle = filled ? INK : PAPER
    ctx.fill()
    ctx.stroke()
    ctx.fillStyle = INK
  }

  if (symbol <= 2) {
    drawSun(cx, cy, 13 * s)
  } else if (symbol <= 4) {
    drawSun(cx + 10 * s, cy - 10 * s, 9 * s)
    drawCloud(cx - 4 * s, cy + 6 * s, 0.95)
  } else if (symbol <= 6) {
    if (symbol === 6) {
      drawCloud(cx + 6 * s, cy - 6 * s, 0.78)
    }
    drawCloud(cx - 2 * s, cy + 4 * s, 1.0)
  } else if (symbol === 7) {
    // Fog
    ctx.lineWidth = Math.max(2, 3 * s)
    for (const dy of [-10, 0, 10]) {
      const w = dy === 0 ? 22 : 17
      ctx.beginPath()
      ctx.moveTo(cx - w * s, cy + dy * s)
      ctx.lineTo(cx + w * s, cy + dy * s)
      ctx.stroke()
    }
  } else if (symbol === 11 || symbol === 21) {
    // Thunder
    drawCloud(cx, cy - 8 * s, 0.92)
    ctx.lineWidth = Math.max(2, 3 * s)
    ctx.beginPath()
    ctx.moveTo(cx + 2 * s, cy + 3 * s)
    ctx.lineTo(cx - 5 * s, cy + 14 * s)
    ctx.lineTo(cx + 2 * s, cy + 14 * s)
    ctx.lineTo(cx - 4 * s, cy + 25 * s)
    ctx.stroke()
  } else if ((symbol >= 8 && symbol <= 10) || (symbol >= 18 && symbol <= 20)) {
    // Rain
    drawCloud(cx, cy - 8 * s, 0.92)
    ctx.lineWidth = Math.max(2, 2.8 * s)
    for (const dx of [-12, 0, 12]) {
      ctx.beginPath()
      ctx.moveTo(cx + dx * s, cy + 7 * s)
      ctx.lineTo(cx + (dx - 4) * s, cy + 19 * s)
      ctx.stroke()
    }
  } else {
    // Snow / sleet (12-17, 22-27)
    drawCloud(cx, cy - 8 * s, 0.92)
    for (const dx of [-12, 0, 12]) {
      ctx.beginPath()
      ctx.arc(cx + dx * s, cy + 14 * s, Math.max(2, 3 * s), 0, Math.PI * 2)
      ctx.fill()
    }
    if (symbol >= 15) {
      for (const dx of [-6, 6]) {
        ctx.beginPath()
        ctx.arc(cx + dx * s, cy + 23 * s, Math.max(1.5, 2.4 * s), 0, Math.PI * 2)
        ctx.fill()
      }
    }
  }

  ctx.restore()
}

// =============================================================================
// Layout 1: Hallway Hero ("poster")
// =============================================================================
function renderPoster(ctx: CanvasRenderingContext2D, state: RenderState) {
  const trains = upcomingTrains(state)
  const pad = 28

  // Top bar
  ctx.fillStyle = INK
  ctx.font = `700 28px ${FONT_SANS}`
  ctx.fillText(formatClock(state.nowUnix), pad, 42)

  ctx.font = `400 20px ${FONT_SANS}`
  ctx.fillText(formatShortDate(state.nowUnix), pad + 88, 41)

  ctx.font = `600 18px ${FONT_SANS}`
  ctx.textAlign = 'center'
  ctx.fillText(`${state.station.toUpperCase()}  ·  MOT STAN`, EINK_WIDTH / 2 + 10, 40)
  ctx.textAlign = 'left'

  drawBatteryIcon(ctx, EINK_WIDTH - pad, 34, state.batteryPct, state.charging)

  ctx.strokeStyle = INK
  ctx.lineWidth = 2
  ctx.beginPath()
  ctx.moveTo(pad, 60)
  ctx.lineTo(EINK_WIDTH - pad, 60)
  ctx.stroke()

  // Center split: left hero train (x=28..520), right weather (x=540..772)
  const splitX = 532
  const bottomY = 368

  ctx.lineWidth = 2
  ctx.beginPath()
  ctx.moveTo(splitX, 78)
  ctx.lineTo(splitX, bottomY - 14)
  ctx.stroke()

  // Left: Hero next train
  if (trains.length > 0) {
    const first = trains[0]
    const isNow = first.minutes === 0

    ctx.font = `700 16px ${FONT_SANS}`
    ctx.fillText('NÄSTA TUNNELBANA', pad, 98)

    if (isNow) {
      ctx.font = `800 156px ${FONT_SANS}`
      ctx.fillText('Nu', pad - 4, 258)
    } else {
      const numStr = `${first.minutes}`
      ctx.font = `800 176px ${FONT_SANS}`
      const numW = ctx.measureText(numStr).width
      ctx.fillText(numStr, pad - 6, 262)

      ctx.font = `700 44px ${FONT_SANS}`
      ctx.fillText('min', pad + numW + 10, 260)
    }

    drawLineBadge(ctx, pad, 294, first.dep.line, 38)
    ctx.font = `600 32px ${FONT_SANS}`
    ctx.fillText(`Mot ${first.dep.destination}`, pad + 64, 324)
  } else {
    ctx.font = `700 44px ${FONT_SANS}`
    ctx.fillText('Inga tåg', pad, 210)
    ctx.font = `400 24px ${FONT_SANS}`
    ctx.fillText('Nattuppehåll mot stan', pad, 252)
  }

  // Right: Weather panel
  const wx = splitX + 24
  if (state.weather) {
    const w = state.weather
    ctx.font = `700 16px ${FONT_SANS}`
    ctx.fillText('VÄDER', wx, 98)

    drawWeatherIcon(ctx, wx + 36, 152, 62, w.symbol)

    ctx.font = `700 60px ${FONT_SANS}`
    ctx.fillText(`${w.temp}°`, wx + 84, 170)

    ctx.font = `600 22px ${FONT_SANS}`
    const cap = w.label ? w.label.charAt(0).toUpperCase() + w.label.slice(1) : ''
    ctx.fillText(cap, wx, 214)

    ctx.font = `400 18px ${FONT_SANS}`
    const meta = w.precip > 0 ? `${w.wind} m/s · ${w.precip} mm` : `Vind ${w.wind} m/s`
    ctx.fillText(meta, wx, 240)

    if (w.later && w.later.length > 0) {
      ctx.lineWidth = 1
      ctx.beginPath()
      ctx.moveTo(wx, 260)
      ctx.lineTo(EINK_WIDTH - pad, 260)
      ctx.stroke()

      const colW = (EINK_WIDTH - pad - wx) / Math.min(3, w.later.length)
      w.later.slice(0, 3).forEach((slot, i) => {
        const sx = wx + i * colW + colW / 2
        ctx.textAlign = 'center'
        ctx.font = `600 16px ${FONT_SANS}`
        ctx.fillText(`${String(slot.hour).padStart(2, '0')}:00`, sx, 284)
        drawWeatherIcon(ctx, sx, 310, 28, slot.symbol)
        ctx.font = `700 20px ${FONT_SANS}`
        ctx.fillText(`${slot.temp}°`, sx, 344)
      })
      ctx.textAlign = 'left'
    }
  }

  // Bottom bar: upcoming trains
  ctx.fillStyle = INK
  drawRoundedRect(ctx, pad, bottomY, EINK_WIDTH - pad * 2, 86, 10, true)

  ctx.fillStyle = PAPER
  ctx.font = `700 15px ${FONT_SANS}`
  ctx.fillText('DÄREFTER', pad + 18, bottomY + 26)

  const rest = trains.slice(1, 4)
  if (rest.length > 0) {
    const slotW = (EINK_WIDTH - pad * 2 - 36) / 3
    rest.forEach((item, i) => {
      const rx = pad + 18 + i * slotW
      ctx.font = `800 34px ${FONT_SANS}`
      const mText = item.minutes === 0 ? 'Nu' : `${item.minutes} min`
      ctx.fillText(mText, rx, bottomY + 66)

      const mw = ctx.measureText(mText).width
      ctx.font = `400 19px ${FONT_SANS}`
      ctx.fillText(shortDest(item.dep.destination), rx + mw + 10, bottomY + 64)
    })
  } else {
    ctx.font = `400 24px ${FONT_SANS}`
    ctx.fillText('Inga fler avgångar just nu', pad + 18, bottomY + 62)
  }
  ctx.fillStyle = INK
}

// =============================================================================
// Layout 2: Max Distance ("ultra")
// =============================================================================
function renderUltra(ctx: CanvasRenderingContext2D, state: RenderState) {
  const trains = upcomingTrains(state)
  const pad = 28

  // Top bar: clock/date left · compact weather center · battery right
  ctx.fillStyle = INK
  ctx.font = `700 28px ${FONT_SANS}`
  ctx.fillText(formatClock(state.nowUnix), pad, 42)
  ctx.font = `400 20px ${FONT_SANS}`
  ctx.fillText(formatShortDate(state.nowUnix), pad + 88, 41)

  if (state.weather) {
    drawWeatherIcon(ctx, EINK_WIDTH / 2 - 64, 34, 34, state.weather.symbol)
    ctx.font = `700 26px ${FONT_SANS}`
    ctx.fillText(`${state.weather.temp}°`, EINK_WIDTH / 2 - 38, 43)
    ctx.font = `400 21px ${FONT_SANS}`
    ctx.fillText(state.weather.label, EINK_WIDTH / 2 + 12, 42)
  }

  drawBatteryIcon(ctx, EINK_WIDTH - pad, 34, state.batteryPct, state.charging)

  ctx.strokeStyle = INK
  ctx.lineWidth = 2
  ctx.beginPath()
  ctx.moveTo(pad, 62)
  ctx.lineTo(EINK_WIDTH - pad, 62)
  ctx.stroke()

  // Giant centered countdown
  if (trains.length > 0) {
    const first = trains[0]
    const isNow = first.minutes === 0

    ctx.textAlign = 'center'
    if (isNow) {
      ctx.font = `800 210px ${FONT_SANS}`
      ctx.fillText('Nu', EINK_WIDTH / 2, 286)
    } else {
      const numStr = `${first.minutes}`
      ctx.font = `800 220px ${FONT_SANS}`
      const numW = ctx.measureText(numStr).width
      ctx.font = `700 58px ${FONT_SANS}`
      const unitW = ctx.measureText('min').width
      const totalW = numW + 16 + unitW
      const startX = (EINK_WIDTH - totalW) / 2

      ctx.textAlign = 'left'
      ctx.font = `800 220px ${FONT_SANS}`
      ctx.fillText(numStr, startX, 290)
      ctx.font = `700 58px ${FONT_SANS}`
      ctx.fillText('min', startX + numW + 16, 286)
    }

    // Destination subtitle centered
    ctx.textAlign = 'left'
    const subText = `Mot ${first.dep.destination}`
    ctx.font = `600 32px ${FONT_SANS}`
    const subW = ctx.measureText(subText).width
    const badgeW = 50
    const rowX = (EINK_WIDTH - (badgeW + 14 + subW)) / 2
    drawLineBadge(ctx, rowX, 314, first.dep.line, 36)
    ctx.fillText(subText, rowX + badgeW + 14, 344)
  } else {
    ctx.textAlign = 'center'
    ctx.font = `700 56px ${FONT_SANS}`
    ctx.fillText('Inga avgångar', EINK_WIDTH / 2, 240)
    ctx.font = `400 24px ${FONT_SANS}`
    ctx.fillText('Linje 17 norrut · Bagarmossen', EINK_WIDTH / 2, 290)
    ctx.textAlign = 'left'
  }

  // Bottom strip: simple clean horizontal list of subsequent trains
  ctx.lineWidth = 2
  ctx.beginPath()
  ctx.moveTo(pad, 388)
  ctx.lineTo(EINK_WIDTH - pad, 388)
  ctx.stroke()

  ctx.font = `700 18px ${FONT_SANS}`
  ctx.fillText('KOMMANDE', pad, 442)

  const rest = trains.slice(1, 5)
  if (rest.length > 0) {
    ctx.textAlign = 'right'
    ctx.font = `700 38px ${FONT_SANS}`
    const summary = rest.map((r) => (r.minutes === 0 ? 'Nu' : `${r.minutes} min`)).join('   ·   ')
    ctx.fillText(summary, EINK_WIDTH - pad, 446)
    ctx.textAlign = 'left'
  } else {
    ctx.textAlign = 'right'
    ctx.font = `400 24px ${FONT_SANS}`
    ctx.fillText('—', EINK_WIDTH - pad, 444)
    ctx.textAlign = 'left'
  }
}

// =============================================================================
// Layout 3: Transit + Weather Split ("split")
// =============================================================================
function renderSplit(ctx: CanvasRenderingContext2D, state: RenderState) {
  const trains = upcomingTrains(state)
  const pad = 26
  const splitX = 508

  ctx.strokeStyle = INK
  ctx.fillStyle = INK
  ctx.lineWidth = 2
  ctx.beginPath()
  ctx.moveTo(splitX, pad)
  ctx.lineTo(splitX, EINK_HEIGHT - pad)
  ctx.stroke()

  // Left: Transit column
  ctx.font = `700 18px ${FONT_SANS}`
  ctx.fillText(`${state.station.toUpperCase()}  ·  NORRUT`, pad, 44)

  ctx.lineWidth = 2
  ctx.beginPath()
  ctx.moveTo(pad, 58)
  ctx.lineTo(splitX - 24, 58)
  ctx.stroke()

  if (trains.length > 0) {
    const first = trains[0]

    // Hero card for first train
    drawLineBadge(ctx, pad, 82, first.dep.line, 40)
    ctx.font = `700 32px ${FONT_SANS}`
    ctx.fillText(first.dep.destination, pad + 66, 114)

    if (first.minutes === 0) {
      ctx.font = `800 132px ${FONT_SANS}`
      ctx.fillText('Nu', pad - 2, 248)
    } else {
      const n = `${first.minutes}`
      ctx.font = `800 144px ${FONT_SANS}`
      const nw = ctx.measureText(n).width
      ctx.fillText(n, pad - 4, 250)
      ctx.font = `700 38px ${FONT_SANS}`
      ctx.fillText('min', pad + nw + 10, 248)
    }

    // Subsequent rows
    let y = 278
    for (const item of trains.slice(1, 4)) {
      ctx.lineWidth = 1
      ctx.beginPath()
      ctx.moveTo(pad, y)
      ctx.lineTo(splitX - 24, y)
      ctx.stroke()

      drawLineBadge(ctx, pad, y + 16, item.dep.line, 30)
      ctx.font = `500 26px ${FONT_SANS}`
      ctx.fillText(item.dep.destination, pad + 54, y + 40)

      ctx.textAlign = 'right'
      ctx.font = `700 30px ${FONT_SANS}`
      ctx.fillText(
        item.minutes === 0 ? 'Nu' : `${item.minutes} min`,
        splitX - 26,
        y + 41,
      )
      ctx.textAlign = 'left'
      y += 62
    }
  } else {
    ctx.font = `700 40px ${FONT_SANS}`
    ctx.fillText('Inga avgångar', pad, 190)
    ctx.font = `400 22px ${FONT_SANS}`
    ctx.fillText('Norrut från Bagarmossen', pad, 230)
  }

  // Right: Clock + Weather + Battery
  const rx = splitX + 26
  const rw = EINK_WIDTH - pad - rx

  ctx.font = `700 58px ${FONT_SANS}`
  ctx.fillText(formatClock(state.nowUnix), rx, 76)

  ctx.font = `400 22px ${FONT_SANS}`
  ctx.fillText(formatShortDate(state.nowUnix), rx, 108)

  ctx.lineWidth = 2
  ctx.beginPath()
  ctx.moveTo(rx, 130)
  ctx.lineTo(EINK_WIDTH - pad, 130)
  ctx.stroke()

  if (state.weather) {
    const w = state.weather
    drawWeatherIcon(ctx, rx + 36, 186, 62, w.symbol)
    ctx.font = `700 58px ${FONT_SANS}`
    ctx.fillText(`${w.temp}°`, rx + 84, 204)

    ctx.font = `600 24px ${FONT_SANS}`
    const cap = w.label ? w.label.charAt(0).toUpperCase() + w.label.slice(1) : ''
    ctx.fillText(cap, rx, 250)

    ctx.font = `400 18px ${FONT_SANS}`
    const sub = w.precip > 0 ? `${w.wind} m/s · ${w.precip} mm/h` : `Vind ${w.wind} m/s`
    ctx.fillText(sub, rx, 276)

    if (w.later && w.later.length > 0) {
      let fy = 312
      for (const slot of w.later.slice(0, 3)) {
        ctx.font = `600 20px ${FONT_SANS}`
        ctx.fillText(`${String(slot.hour).padStart(2, '0')}:00`, rx, fy)
        drawWeatherIcon(ctx, rx + rw / 2 + 8, fy - 7, 24, slot.symbol)
        ctx.textAlign = 'right'
        ctx.font = `700 22px ${FONT_SANS}`
        ctx.fillText(`${slot.temp}°`, EINK_WIDTH - pad, fy)
        ctx.textAlign = 'left'
        fy += 36
      }
    }
  }

  // Battery pinned bottom right
  drawBatteryIcon(ctx, EINK_WIDTH - pad, EINK_HEIGHT - 36, state.batteryPct, state.charging)
}

// =============================================================================
// Layout 4: Swiss Minimal ("minimal")
// =============================================================================
function renderMinimal(ctx: CanvasRenderingContext2D, state: RenderState) {
  const trains = upcomingTrains(state)
  const pad = 34

  // Ultra-clean top metadata line
  ctx.fillStyle = INK
  ctx.font = `700 22px ${FONT_SANS}`
  ctx.fillText(`${formatClock(state.nowUnix)}`, pad, 44)
  ctx.font = `400 20px ${FONT_SANS}`
  ctx.fillText(`·  ${formatShortDate(state.nowUnix)}  ·  ${state.station}`, pad + 68, 44)
  drawBatteryIcon(ctx, EINK_WIDTH - pad, 38, state.batteryPct, state.charging)

  // Centerpiece: maximum-size hero numeral on left, stacked upcoming times on right
  if (trains.length > 0) {
    const first = trains[0]
    if (first.minutes === 0) {
      ctx.font = `800 228px ${FONT_SANS}`
      ctx.fillText('Nu', pad - 8, 294)
    } else {
      const n = `${first.minutes}`
      const heroSize = n.length === 1 ? 276 : 252
      const unitSize = n.length === 1 ? 54 : 48
      ctx.font = `800 ${heroSize}px ${FONT_SANS}`
      const nw = ctx.measureText(n).width
      ctx.fillText(n, pad - 12, 296)
      ctx.font = `600 ${unitSize}px ${FONT_SANS}`
      ctx.fillText('min', pad + nw + 6, 292)
    }

    ctx.font = `500 28px ${FONT_SANS}`
    ctx.fillText(`T-bana ${first.dep.line} mot ${first.dep.destination}`, pad, 344)

    // Right column: next 3 departures stacked cleanly
    const rx = EINK_WIDTH - pad
    ctx.textAlign = 'right'
    ctx.font = `700 15px ${FONT_SANS}`
    ctx.fillText('KOMMANDE', rx, 104)

    let sy = 158
    for (const item of trains.slice(1, 4)) {
      ctx.font = `700 44px ${FONT_SANS}`
      const t = item.minutes === 0 ? 'Nu' : `${item.minutes} min`
      ctx.fillText(t, rx, sy)
      ctx.font = `400 18px ${FONT_SANS}`
      ctx.fillText(shortDest(item.dep.destination), rx, sy + 23)
      sy += 74
    }
    ctx.textAlign = 'left'
  } else {
    ctx.font = `700 54px ${FONT_SANS}`
    ctx.fillText('Inga avgångar', pad, 230)
    ctx.font = `400 24px ${FONT_SANS}`
    ctx.fillText('Linje 17 norrut', pad, 274)
  }

  // Bottom weather strip (y = 372..480)
  ctx.strokeStyle = INK
  ctx.lineWidth = 2
  ctx.beginPath()
  ctx.moveTo(pad, 372)
  ctx.lineTo(EINK_WIDTH - pad, 372)
  ctx.stroke()

  if (state.weather) {
    const w = state.weather
    // Left: current weather
    drawWeatherIcon(ctx, pad + 28, 424, 52, w.symbol)
    ctx.font = `700 46px ${FONT_SANS}`
    const tempStr = `${w.temp}°`
    ctx.fillText(tempStr, pad + 70, 440)
    const tempW = ctx.measureText(tempStr).width

    const cap = w.label ? w.label.charAt(0).toUpperCase() + w.label.slice(1) : ''
    const metaX = pad + 82 + tempW
    ctx.font = `600 21px ${FONT_SANS}`
    ctx.fillText(cap, metaX, 418)
    ctx.font = `400 18px ${FONT_SANS}`
    const windStr = w.precip > 0 ? `${w.wind} m/s · ${w.precip} mm` : `${w.wind} m/s`
    ctx.fillText(windStr, metaX, 444)

    // Right: 3 clear forecast columns (time + icon + temp)
    if (w.later && w.later.length > 0) {
      const dividerX = 418
      ctx.lineWidth = 1
      ctx.beginPath()
      ctx.moveTo(dividerX, 390)
      ctx.lineTo(dividerX, 458)
      ctx.stroke()

      const slots = w.later.slice(0, 3)
      const startX = dividerX + 16
      const colW = (EINK_WIDTH - pad - startX) / slots.length

      slots.forEach((slot, i) => {
        const cx = startX + i * colW + colW / 2

        ctx.textAlign = 'center'
        ctx.font = `600 17px ${FONT_SANS}`
        ctx.fillText(`${String(slot.hour).padStart(2, '0')}:00`, cx, 408)

        ctx.font = `700 24px ${FONT_SANS}`
        const tStr = `${slot.temp}°`
        const tw = ctx.measureText(tStr).width
        const iconSize = 26
        const gap = 6
        const rowW = iconSize + gap + tw
        const rowLeft = cx - rowW / 2

        drawWeatherIcon(ctx, rowLeft + iconSize / 2, 439, iconSize, slot.symbol)
        ctx.textAlign = 'left'
        ctx.fillText(tStr, rowLeft + iconSize + gap, 447)
      })
      ctx.textAlign = 'left'
    }
  }
}

/**
 * Converts anti-aliased canvas rendering into strict 1-bit monochrome
 * matching the real Waveshare 4.26" black-and-white e-ink panel.
 */
function applyOneBitThreshold(ctx: CanvasRenderingContext2D) {
  const img = ctx.getImageData(0, 0, EINK_WIDTH, EINK_HEIGHT)
  const d = img.data
  // PAPER: #f3f2ec (243, 242, 236), INK: #161616 (22, 22, 22)
  for (let i = 0; i < d.length; i += 4) {
    const lum = d[i] * 0.299 + d[i + 1] * 0.587 + d[i + 2] * 0.114
    if (lum < 150) {
      d[i] = 22
      d[i + 1] = 22
      d[i + 2] = 22
    } else {
      d[i] = 243
      d[i + 1] = 242
      d[i + 2] = 236
    }
    d[i + 3] = 255
  }
  ctx.putImageData(img, 0, 0)
}

export function renderEinkDisplay(
  ctx: CanvasRenderingContext2D,
  layout: LayoutId,
  state: RenderState,
  strictOneBit: boolean,
) {
  ctx.save()
  ctx.fillStyle = PAPER
  ctx.fillRect(0, 0, EINK_WIDTH, EINK_HEIGHT)
  ctx.fillStyle = INK
  ctx.strokeStyle = INK
  ctx.textAlign = 'left'
  ctx.textBaseline = 'alphabetic'

  switch (layout) {
    case 'poster':
      renderPoster(ctx, state)
      break
    case 'ultra':
      renderUltra(ctx, state)
      break
    case 'split':
      renderSplit(ctx, state)
      break
    case 'minimal':
      renderMinimal(ctx, state)
      break
  }

  ctx.restore()

  if (strictOneBit) {
    applyOneBitThreshold(ctx)
  }
}
