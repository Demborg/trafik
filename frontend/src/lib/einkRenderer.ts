import type { DepartureView, RenderState } from './types'

export const EINK_WIDTH = 800
export const EINK_HEIGHT = 480

const PAPER = '#f3f2ec'
const INK = '#161616'
const FONT_SANS = '"Helvetica Neue", Helvetica, Arial, system-ui, sans-serif'

function upcomingTrains(state: RenderState): { minutes: number; dep: DepartureView }[] {
  const out: { minutes: number; dep: DepartureView }[] = []
  for (const dep of state.northbound) {
    const mins = Math.floor((dep.departure - state.nowUnix) / 60)
    if (mins >= 0) out.push({ minutes: mins, dep })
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

function shortDest(dest: string): string {
  return dest === 'Hässelby strand' ? 'Hässelby' : dest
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
  if (fillW > 0) ctx.fillRect(bx + 3, by + 3, fillW, bodyH - 6)

  ctx.font = `600 18px ${FONT_SANS}`
  ctx.textAlign = 'right'
  ctx.textBaseline = 'middle'
  ctx.fillText(charging ? 'USB' : `${clamped}%`, bx - 8, centerY + 1)
  ctx.textAlign = 'left'
  ctx.textBaseline = 'alphabetic'
}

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

  const drawCloud = (x: number, y: number, scale = 1) => {
    const k = s * scale
    ctx.lineWidth = Math.max(2, 3 * s)
    ctx.beginPath()
    ctx.moveTo(x - 18 * k, y + 8 * k)
    ctx.lineTo(x + 18 * k, y + 8 * k)
    ctx.arc(x + 16 * k, y - 1 * k, 9 * k, Math.PI * 0.5, -Math.PI * 0.45, true)
    ctx.arc(x + 4 * k, y - 9 * k, 12 * k, -Math.PI * 0.15, Math.PI * 1.05, true)
    ctx.arc(x - 13 * k, y - 1 * k, 9 * k, -Math.PI * 0.65, Math.PI * 0.5, true)
    ctx.closePath()
    ctx.fillStyle = PAPER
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
    if (symbol === 6) drawCloud(cx + 6 * s, cy - 6 * s, 0.78)
    drawCloud(cx - 2 * s, cy + 4 * s, 1.0)
  } else if (symbol === 7) {
    ctx.lineWidth = Math.max(2, 3 * s)
    for (const dy of [-10, 0, 10]) {
      const w = dy === 0 ? 22 : 17
      ctx.beginPath()
      ctx.moveTo(cx - w * s, cy + dy * s)
      ctx.lineTo(cx + w * s, cy + dy * s)
      ctx.stroke()
    }
  } else if (symbol === 11 || symbol === 21) {
    drawCloud(cx, cy - 8 * s, 0.92)
    ctx.lineWidth = Math.max(2, 3 * s)
    ctx.beginPath()
    ctx.moveTo(cx + 2 * s, cy + 3 * s)
    ctx.lineTo(cx - 5 * s, cy + 14 * s)
    ctx.lineTo(cx + 2 * s, cy + 14 * s)
    ctx.lineTo(cx - 4 * s, cy + 25 * s)
    ctx.stroke()
  } else if ((symbol >= 8 && symbol <= 10) || (symbol >= 18 && symbol <= 20)) {
    drawCloud(cx, cy - 8 * s, 0.92)
    ctx.lineWidth = Math.max(2, 2.8 * s)
    for (const dx of [-12, 0, 12]) {
      ctx.beginPath()
      ctx.moveTo(cx + dx * s, cy + 7 * s)
      ctx.lineTo(cx + (dx - 4) * s, cy + 19 * s)
      ctx.stroke()
    }
  } else {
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

export function renderEinkDisplay(ctx: CanvasRenderingContext2D, state: RenderState) {
  const trains = upcomingTrains(state)
  const pad = 34

  ctx.save()
  ctx.fillStyle = PAPER
  ctx.fillRect(0, 0, EINK_WIDTH, EINK_HEIGHT)
  ctx.fillStyle = INK
  ctx.strokeStyle = INK
  ctx.textAlign = 'left'
  ctx.textBaseline = 'alphabetic'

  // Top bar
  ctx.font = `700 22px ${FONT_SANS}`
  ctx.fillText(formatClock(state.nowUnix), pad, 44)
  ctx.font = `400 20px ${FONT_SANS}`
  ctx.fillText(`·  ${formatShortDate(state.nowUnix)}  ·  ${state.station}`, pad + 68, 44)
  drawBatteryIcon(ctx, EINK_WIDTH - pad, 38, state.batteryPct, state.charging)

  // Hero countdown (left) + upcoming departures (right)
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

    const rx = EINK_WIDTH - pad
    ctx.textAlign = 'right'
    ctx.font = `700 15px ${FONT_SANS}`
    ctx.fillText('KOMMANDE', rx, 104)

    let sy = 158
    for (const item of trains.slice(1, 4)) {
      ctx.font = `700 44px ${FONT_SANS}`
      ctx.fillText(item.minutes === 0 ? 'Nu' : `${item.minutes} min`, rx, sy)
      ctx.font = `400 18px ${FONT_SANS}`
      ctx.fillText(shortDest(item.dep.destination), rx, sy + 23)
      sy += 74
    }
    ctx.textAlign = 'left'
  } else {
    ctx.font = `700 44px ${FONT_SANS}`
    ctx.fillText('Inga avgångar just nu', pad, 224)
    ctx.font = `400 22px ${FONT_SANS}`
    ctx.fillText('Linje 17 norrut · Bagarmossen', pad, 266)
  }

  // Bottom weather strip
  ctx.lineWidth = 2
  ctx.beginPath()
  ctx.moveTo(pad, 372)
  ctx.lineTo(EINK_WIDTH - pad, 372)
  ctx.stroke()

  if (state.weather) {
    const w = state.weather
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
    ctx.fillText(w.precip > 0 ? `${w.wind} m/s · ${w.precip} mm` : `${w.wind} m/s`, metaX, 444)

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
        const rowLeft = cx - (iconSize + gap + tw) / 2

        drawWeatherIcon(ctx, rowLeft + iconSize / 2, 439, iconSize, slot.symbol)
        ctx.textAlign = 'left'
        ctx.fillText(tStr, rowLeft + iconSize + gap, 447)
      })
      ctx.textAlign = 'left'
    }
  }

  ctx.restore()
}
