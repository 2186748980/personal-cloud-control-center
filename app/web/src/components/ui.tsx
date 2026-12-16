import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react'
import {
  ApiError,
  apiGet,
  statusLabel,
  statusTone,
} from '../lib/api'

export function Badge({ status, label, tone: toneProp, children }: any) {
  const toneMap: Record<string, string> = {
    success: 'ok', ok: 'ok', danger: 'bad', bad: 'bad',
    warning: 'warn', warn: 'warn', neutral: 'muted', muted: 'muted', info: 'info',
  }
  const tone = toneProp ? (toneMap[toneProp] ?? statusTone(toneProp)) : statusTone(status)

  return (
    <span className={`badge tone-${tone}`}>
      <span className="dot" aria-hidden="true" />
      <span>{children ?? label ?? statusLabel(status)}</span>
    </span>
  )
}

export function Card({ title, extra, children, className }: any) {
  const classes = ['card', className].filter(Boolean).join(' ')

  return (
    <section className={classes}>
      {(title || extra) && (
        <header className="card-head">
          {title ? <h2>{title}</h2> : <span />}
          {extra ? <div className="card-extra">{extra}</div> : null}
        </header>
      )}
      <div className="card-body">{children}</div>
    </section>
  )
}

export function Bar({ label, valueText, percent, tone }: any) {
  const hasData =
    percent !== undefined &&
    percent !== null &&
    percent !== '' &&
    Number.isFinite(Number(percent))

  if (!hasData) {
    return (
      <div className="bar">
        <div className="bar-meta">
          <span className="bar-label">{label}</span>
          <span className="bar-value">{valueText || '无数据'}</span>
        </div>
        <div className="bar-track bar-track-empty" aria-hidden="true" />
        <div className="bar-empty-text">无数据</div>
      </div>
    )
  }

  const numeric = Number(percent)
  const bounded = Math.max(0, Math.min(100, numeric))

  const resolvedTone =
    tone ||
    (numeric >= 95 ? 'bad' : numeric >= 80 ? 'warn' : 'ok')

  return (
    <div className={`bar tone-${resolvedTone}`}>
      <div className="bar-meta">
        <span className="bar-label">{label}</span>
        <span className="bar-value">{valueText ?? `${numeric}%`}</span>
      </div>
      <div
        className="bar-track"
        role="progressbar"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={bounded}
        aria-label={label}
      >
        <div
          className="bar-fill"
          style={{ width: `${bounded}%` }}
        />
      </div>
    </div>
  )
}

function normalizeSparkPoints(points: any): number[] {
  if (!Array.isArray(points)) return []

  return points
    .map((point: any) => {
      if (typeof point === 'number') return point

      if (point && typeof point === 'object') {
        if (point.v !== undefined) return Number(point.v)
        if (point.value !== undefined) return Number(point.value)
      }

      return Number.NaN
    })
    .filter((value: number) => Number.isFinite(value))
}

export function Sparkline({ points, height }: any) {
  const values = normalizeSparkPoints(points)

  if (values.length === 0) {
    return <div className="spark-empty">无趋势数据</div>
  }

  const min = Math.min(...values)
  const max = Math.max(...values)
  const range = max - min || 1
  const count = values.length

  const coords = values.map((value, index) => {
    const x = count === 1 ? 50 : (index / (count - 1)) * 100
    const y = 29 - ((value - min) / range) * 25
    return { x, y }
  })

  const linePath = coords
    .map((point, index) =>
      `${index === 0 ? 'M' : 'L'} ${point.x.toFixed(2)} ${point.y.toFixed(2)}`,
    )
    .join(' ')

  const first = coords[0]
  const last = coords[coords.length - 1]
  const areaPath = `${linePath} L ${last.x.toFixed(2)} 32 L ${first.x.toFixed(2)} 32 Z`

  return (
    <svg
      className="spark"
      viewBox="0 0 100 32"
      preserveAspectRatio="none"
      height={height}
      role="img"
      aria-label="趋势图"
    >
      <path className="spark-area" d={areaPath} />
      <path className="spark-line" d={linePath} fill="none" />
    </svg>
  )
}

export function StateBox({ kind, title, detail, onRetry }: any) {
  const fallbackTitles: Record<string, string> = {
    loading: '正在加载…',
    error: '加载失败',
    empty: '暂无数据',
    stale: '当前显示的是过期数据',
  }

  return (
    <div className={`state-box state-${kind || 'empty'}`} role={kind === 'error' ? 'alert' : undefined}>
      <div className="state-box-content">
        <strong>{title || fallbackTitles[kind] || '状态未知'}</strong>
        {detail ? <p>{detail}</p> : null}
      </div>

      {kind === 'error' && typeof onRetry === 'function' ? (
        <button className="btn btn-secondary" type="button" onClick={onRetry}>
          重试
        </button>
      ) : null}
    </div>
  )
}

export function DataTable({
  columns,
  rows,
  rowKey,
  emptyText = '暂无数据',
}: any) {
  const safeColumns = Array.isArray(columns) ? columns : []
  const safeRows = Array.isArray(rows) ? rows : []

  function getRowKey(row: any, index: number): React.Key {
    if (typeof rowKey === 'function') {
      return rowKey(row, index)
    }

    if (typeof rowKey === 'string' && row?.[rowKey] !== undefined) {
      return row[rowKey]
    }

    if (row?.id !== undefined) return row.id
    if (row?.key !== undefined) return row.key

    return index
  }

  return (
    <div className="table-wrap">
      <table className="data-table">
        <thead>
          <tr>
            {safeColumns.map((column: any, index: number) => (
              <th key={column.key ?? index} scope="col">
                {column.title}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {safeRows.length === 0 ? (
            <tr>
              <td className="table-empty" colSpan={Math.max(1, safeColumns.length)}>
                {emptyText}
              </td>
            </tr>
          ) : (
            safeRows.map((row: any, rowIndex: number) => (
              <tr key={getRowKey(row, rowIndex)}>
                {safeColumns.map((column: any, columnIndex: number) => (
                  <td key={column.key ?? columnIndex}>
                    {typeof column.render === 'function'
                      ? column.render(row?.[column.key], row, rowIndex)
                      : row?.[column.key] ?? '—'}
                  </td>
                ))}
              </tr>
            ))
          )}
        </tbody>
      </table>
    </div>
  )
}

export function useFetch<T = any>(path: string | null, deps: any[] = []) {
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState<any>(null)
  const [loading, setLoading] = useState<boolean>(Boolean(path))
  const [stale, setStale] = useState<boolean>(false)
  const [reloadToken, setReloadToken] = useState(0)
  const requestIdRef = useRef(0)

  const depsKey = useMemo(() => {
    try {
      return JSON.stringify(deps)
    } catch {
      return String(deps.length)
    }
  }, [deps])

  const reload = useCallback(() => {
    setReloadToken((value) => value + 1)
  }, [])

  useEffect(() => {
    const requestId = ++requestIdRef.current
    let cancelled = false

    if (path === null) {
      setLoading(false)
      setError(null)
      setStale(false)
      return () => {
        cancelled = true
      }
    }

    setLoading(true)
    setError(null)

    void apiGet(path)
      .then((result) => {
        if (cancelled || requestId !== requestIdRef.current) return

        setData(result as T)
        setError(null)
        setStale(false)
      })
      .catch((err: any) => {
        if (cancelled || requestId !== requestIdRef.current) return

        setError(err)
        setStale((current) => current || data !== null)

        if (err instanceof ApiError && err.code === 'AUTH_REQUIRED') {
          window.dispatchEvent(new Event('cc:unauthorized'))
        }
      })
      .finally(() => {
        if (cancelled || requestId !== requestIdRef.current) return
        setLoading(false)
      })

    return () => {
      cancelled = true
    }
  }, [path, reloadToken, depsKey])

  return {
    data,
    error,
    loading,
    reload,
    stale,
  }
}

export function PageHead({ title, sub, actions }: any) {
  return (
    <header className="page-head">
      <div className="page-head-copy">
        <h1>{title}</h1>
        {sub ? <p>{sub}</p> : null}
      </div>
      {actions ? <div className="page-head-actions">{actions}</div> : null}
    </header>
  )
}

export function KV({ items }: any) {
  const safeItems = Array.isArray(items) ? items : []

  return (
    <dl className="kv">
      {safeItems.map((item: any, index: number) => {
        const label = Array.isArray(item) ? item[0] : item?.label
        const value = Array.isArray(item) ? item[1] : item?.value

        return (
          <div className="kv-item" key={`${String(label)}-${index}`}>
            <dt>{label}</dt>
            <dd>{value ?? '—'}</dd>
          </div>
        )
      })}
    </dl>
  )
}
