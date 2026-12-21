import * as React from 'react'
import uPlot from 'uplot'
import 'uplot/dist/uPlot.min.css'
import { cn } from '@/lib/utils'
import { resolveColor, SWATCH, useThemeName, type ChartColor } from './colors'

/**
 * TimeChart draws time series with uPlot: lines, bars and bands, with gaps
 * where a value is unknown (null is never drawn as 0, and lines are not
 * joined across it). One y axis per chart: incompatible quantities get
 * charts of their own. Pointer and arrow keys move a cursor whose values show
 * in a tooltip; charts with the same `syncKey` share the cursor.
 */

export interface ChartSeries {
  label: string
  /** One value per time; null where unknown. */
  values: (number | null | undefined)[]
  color: ChartColor
  /** line (default), bars, step, or band: an edge of a band, not drawn and not listed. */
  kind?: 'line' | 'bars' | 'step' | 'band'
  dashed?: boolean
  /** Line width in px (default 2). */
  width?: number
  /** Fill below a line. */
  fill?: ChartColor
  /** Hidden by a legend toggle. */
  hidden?: boolean
  /** Written in the tooltip; default: the number with the chart's unit. */
  format?: (v: number | null | undefined) => string
  /** A note beside the label in the tooltip, such as "from Open-Meteo". */
  note?: string
}

export interface ChartBand {
  /** Indices (in `series`) of the upper and the lower edge. */
  upper: number
  lower: number
  color?: ChartColor
}

export interface TimeChartProps {
  /** Accessible name; say what the chart shows and over which period. */
  label: string
  /** Times in ms. */
  times: number[]
  series: ChartSeries[]
  bands?: ChartBand[]
  height?: number
  /** Unit of the y axis, written on its labels. */
  unit?: string
  /** Lowest value of the y axis, such as 0 for precipitation. */
  yMin?: number
  /** Highest value, such as 100 for a probability. */
  yMax?: number
  /** Smallest span of the y axis, so a flat 0.1 mm does not fill the chart. */
  yMinSpan?: number
  /** Writes a time for the tooltip. */
  formatTime: (ms: number) => string
  /** Writes a tick of the time axis. */
  formatTick: (ms: number, spanMs: number) => string
  /** Charts with the same key move their cursors together. */
  syncKey?: string
  /** Draws a line at now. */
  showNow?: boolean
  /** Format of numbers in the tooltip and on the axis. */
  formatValue?: (v: number | null | undefined) => string
  /** Reports the index under the cursor (null when it leaves). */
  onCursor?: (index: number | null) => void
  className?: string
}

const AXIS_FONT = '11px "Inter Variable", Inter, system-ui, sans-serif'

function defaultFormat(unit?: string) {
  return (v: number | null | undefined) => (v === null || v === undefined || !Number.isFinite(v) ? '—' : `${Number(v.toFixed(Math.abs(v) < 10 ? 1 : 0))}${unit ? ` ${unit}` : ''}`)
}

/** isolated lists the points with no known neighbour, which a line cannot show. */
const isolated: uPlot.Series.Points.Filter = (u, seriesIdx) => {
  const ys = u.data[seriesIdx]!
  const out: number[] = []
  for (let i = 0; i < ys.length; i++) {
    if (ys[i] === null || ys[i] === undefined) continue
    if ((i === 0 || ys[i - 1] == null) && (i === ys.length - 1 || ys[i + 1] == null)) out.push(i)
  }
  return out
}

/** nowLine draws a dashed vertical line at the current time. */
function nowPlugin(): uPlot.Plugin {
  return {
    hooks: {
      draw: (u) => {
        const now = Date.now()
        const [min, max] = [u.scales.x!.min!, u.scales.x!.max!]
        if (now < min || now > max) return
        const x = Math.round(u.valToPos(now, 'x', true))
        const ctx = u.ctx
        ctx.save()
        ctx.strokeStyle = resolveColor('chart-axis')
        ctx.setLineDash([3, 3])
        ctx.lineWidth = 1 * uPlot.pxRatio
        ctx.beginPath()
        ctx.moveTo(x, u.bbox.top)
        ctx.lineTo(x, u.bbox.top + u.bbox.height)
        ctx.stroke()
        ctx.restore()
      },
    },
  }
}

export function TimeChart(p: TimeChartProps) {
  const { label, times, series, bands, height = 180, unit, yMin, yMax, yMinSpan, formatTime, formatTick, syncKey, showNow, onCursor, className } = p
  const wrap = React.useRef<HTMLDivElement>(null)
  const plotEl = React.useRef<HTMLDivElement>(null)
  const plot = React.useRef<uPlot | null>(null)
  const theme = useThemeName()
  const [cursor, setCursor] = React.useState<{ idx: number; left: number; top: number } | null>(null)
  const fmt = p.formatValue ?? defaultFormat(unit)

  // Latest values for the callbacks uPlot keeps.
  const latest = React.useRef({ onCursor, formatTick, fmt })
  React.useEffect(() => {
    latest.current = { onCursor, formatTick, fmt }
  })

  const data = React.useMemo<uPlot.AlignedData>(() => [times, ...series.map((s) => s.values.map((v) => (v === undefined || v === null || !Number.isFinite(v) ? null : v)))], [times, series])

  // What makes a new chart: the structure of the series, the scale and the theme. Data alone is set in place.
  const shape = JSON.stringify([series.map((s) => [s.label, s.color, s.kind, s.dashed, s.width, s.fill]), bands, height, unit, yMin, yMax, yMinSpan, syncKey, showNow, theme])

  React.useEffect(() => {
    const el = plotEl.current
    if (!el) return
    const axis = resolveColor('chart-axis')
    const grid = resolveColor('chart-grid')
    const opts: uPlot.Options = {
      width: Math.max(el.clientWidth, 100),
      height,
      ms: 1,
      legend: { show: false },
      padding: [8, 8, 0, 0],
      cursor: {
        drag: { x: false, y: false, setScale: false },
        points: { size: 7, width: 2 },
        focus: { prox: 30 },
        sync: syncKey ? { key: syncKey, setSeries: false } : undefined,
        y: false,
      },
      scales: {
        x: { time: true },
        y: {
          range: (_u, min, max) => {
            let lo = yMin ?? (min ?? 0)
            let hi = yMax ?? (max ?? 1)
            if (min === null || max === null || !Number.isFinite(min) || !Number.isFinite(max)) {
              lo = yMin ?? 0
              hi = yMax ?? (yMinSpan ?? 1)
            }
            if (yMinSpan && hi - lo < yMinSpan) {
              if (yMin !== undefined) hi = lo + yMinSpan
              else {
                const mid = (hi + lo) / 2
                lo = mid - yMinSpan / 2
                hi = mid + yMinSpan / 2
              }
            }
            if (hi === lo) hi = lo + 1
            const pad = yMax !== undefined ? 0 : (hi - lo) * 0.08
            return [yMin !== undefined ? lo : lo - pad, yMax !== undefined ? hi : hi + pad]
          },
        },
      },
      axes: [
        {
          stroke: axis,
          font: AXIS_FONT,
          grid: { show: false },
          ticks: { stroke: grid, size: 4 },
          space: 56,
          values: (u, splits) => {
            const span = (u.scales.x!.max ?? 0) - (u.scales.x!.min ?? 0)
            return splits.map((v) => latest.current.formatTick(v, span))
          },
        },
        {
          stroke: axis,
          font: AXIS_FONT,
          grid: { stroke: grid, width: 1 },
          ticks: { show: false },
          size: 44,
          gap: 6,
          space: 28,
          values: (_u, splits) => splits.map((v) => latest.current.fmt(v).replace(/\s.*$/, '')),
        },
      ],
      series: [
        {},
        ...series.map((s): uPlot.Series => {
          const color = resolveColor(s.color)
          if (s.kind === 'band') return { label: s.label, stroke: 'transparent', width: 0, points: { show: false }, show: !s.hidden }
          if (s.kind === 'bars')
            return {
              label: s.label,
              stroke: color,
              fill: s.fill ? resolveColor(s.fill) : color,
              width: 0,
              paths: uPlot.paths.bars!({ size: [0.7, 40], gap: 2, radius: 0.15 }),
              points: { show: false },
              show: !s.hidden,
            }
          return {
            label: s.label,
            stroke: color,
            width: s.width ?? 2,
            dash: s.dashed ? [5, 4] : undefined,
            fill: s.fill ? resolveColor(s.fill) : undefined,
            paths: s.kind === 'step' ? uPlot.paths.stepped!({ align: -1 }) : undefined,
            // A value between two unknown ones has no line to sit on: it is drawn as a dot.
            points: { show: true, size: 5, filter: isolated },
            spanGaps: false,
            show: !s.hidden,
          }
        }),
      ],
      bands: bands?.map((b) => ({ series: [b.upper + 1, b.lower + 1] as [number, number], fill: resolveColor(b.color ?? 'chart-band') })),
      plugins: showNow ? [nowPlugin()] : [],
      hooks: {
        setCursor: [
          (u) => {
            const idx = u.cursor.idx
            if (idx === null || idx === undefined || u.cursor.left === undefined || u.cursor.left < 0) {
              setCursor(null)
              latest.current.onCursor?.(null)
              return
            }
            setCursor({ idx, left: u.cursor.left, top: u.cursor.top ?? 0 })
            latest.current.onCursor?.(idx)
          },
        ],
      },
    }
    const u = new uPlot(opts, data, el)
    plot.current = u
    const ro = new ResizeObserver(() => {
      const w = el.clientWidth
      if (w > 0 && w !== u.width) u.setSize({ width: w, height })
    })
    ro.observe(el)
    return () => {
      ro.disconnect()
      u.destroy()
      plot.current = null
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- `shape` stands for the options; data is set below
  }, [shape])

  React.useEffect(() => {
    plot.current?.setData(data)
  }, [data])

  React.useEffect(() => {
    const u = plot.current
    if (!u) return
    series.forEach((s, i) => {
      if (u.series[i + 1] && u.series[i + 1]!.show === !!s.hidden) u.setSeries(i + 1, { show: !s.hidden })
    })
  }, [series])

  /** Arrow keys move the cursor one time step; Home and End jump to the ends. */
  const onKeyDown = (e: React.KeyboardEvent) => {
    const u = plot.current
    if (!u || times.length === 0) return
    const cur = cursor?.idx ?? -1
    let next: number
    switch (e.key) {
      case 'ArrowRight':
        next = Math.min(times.length - 1, cur + 1)
        break
      case 'ArrowLeft':
        next = cur < 0 ? times.length - 1 : Math.max(0, cur - 1)
        break
      case 'Home':
        next = 0
        break
      case 'End':
        next = times.length - 1
        break
      case 'Escape':
        u.setCursor({ left: -10, top: -10 })
        return
      default:
        return
    }
    e.preventDefault()
    u.setCursor({ left: u.valToPos(times[next]!, 'x'), top: u.bbox.height / uPlot.pxRatio / 2 })
  }

  const valueText = (idx: number) =>
    [formatTime(times[idx]!), ...series.flatMap((s, i) => (s.kind === 'band' || s.hidden ? [] : [`${s.label} ${(s.format ?? fmt)(data[i + 1]![idx])}`]))].join(', ')

  const visibleSeries = series.map((s, i) => ({ s, i })).filter(({ s }) => s.kind !== 'band' && !s.hidden)
  const tipLeft = cursor ? cursor.left : 0
  const plotWidth = plotEl.current?.clientWidth ?? 0
  const flip = tipLeft > plotWidth * 0.6

  return (
    <div
      ref={wrap}
      // The cursor moves through time like a slider; its value is what the tooltip shows.
      role="slider"
      aria-label={label}
      aria-orientation="horizontal"
      aria-valuemin={0}
      aria-valuemax={Math.max(0, times.length - 1)}
      aria-valuenow={cursor?.idx ?? 0}
      aria-valuetext={cursor && times[cursor.idx] !== undefined ? valueText(cursor.idx) : 'Use the left and right arrow keys to read values'}
      tabIndex={0}
      onKeyDown={onKeyDown}
      onBlur={() => plot.current?.setCursor({ left: -10, top: -10 })}
      className={cn('relative rounded-md outline-none focus-visible:ring-[3px] focus-visible:ring-accent/25', className)}
    >
      <div ref={plotEl} aria-hidden="true" className="cirrus-chart w-full" style={{ height }} />
      {cursor && times[cursor.idx] !== undefined && (
        <div
          aria-hidden="true"
          className="pointer-events-none absolute top-1 z-10 min-w-36 rounded-md bg-elevated px-2.5 py-2 text-meta shadow-float"
          style={flip ? { right: Math.max(0, plotWidth - tipLeft + 12) } : { left: tipLeft + 56 }}
        >
          <p className="mb-1 font-medium text-primary">{formatTime(times[cursor.idx]!)}</p>
          <ul className="flex flex-col gap-0.5">
            {visibleSeries.map(({ s, i }) => {
              const v = data[i + 1]![cursor.idx]
              return (
                <li key={i} className="flex items-center gap-2 font-normal text-secondary">
                  <span aria-hidden="true" className={cn('size-2 shrink-0 rounded-full', SWATCH[s.color] ?? 'bg-muted')} />
                  <span className="min-w-0 flex-1 truncate">
                    {s.label}
                    {s.note && <span className="text-muted"> · {s.note}</span>}
                  </span>
                  <span className="ml-3 font-mono text-primary tabular">{(s.format ?? fmt)(v)}</span>
                </li>
              )
            })}
          </ul>
        </div>
      )}
    </div>
  )
}

export interface LegendItem {
  label: string
  color: ChartColor
  /** A second line, such as "from Open-Meteo" or "no data". */
  note?: string
  dashed?: boolean
  hidden?: boolean
}

/** ChartLegend names the series; with onToggle each one is a button that shows or hides its series. */
export function ChartLegend({ items, onToggle, className }: { items: LegendItem[]; onToggle?: (index: number) => void; className?: string }) {
  return (
    <ul className={cn('flex flex-wrap items-center gap-x-3 gap-y-1 text-meta font-normal text-secondary', className)} aria-label="Legend">
      {items.map((it, i) => {
        const body = (
          <>
            <span aria-hidden="true" className={cn('h-0.5 w-3 shrink-0 rounded-full', SWATCH[it.color] ?? 'bg-muted', it.dashed && 'opacity-70')} />
            <span className={cn(it.hidden && 'line-through opacity-60')}>{it.label}</span>
            {it.note && <span className="text-muted">{it.note}</span>}
          </>
        )
        return (
          <li key={`${it.label}-${i}`}>
            {onToggle ? (
              <button type="button" aria-pressed={!it.hidden} onClick={() => onToggle(i)} className="inline-flex h-6 items-center gap-1.5 rounded-xs px-1 hover:bg-surface-hover hover:text-primary">
                {body}
              </button>
            ) : (
              <span className="inline-flex h-6 items-center gap-1.5 px-1">{body}</span>
            )}
          </li>
        )
      })}
    </ul>
  )
}
