import { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Badge, Card, Notice } from '../components/ui'
import { IconRefresh, IconSearch } from '../components/icons'
import { api } from '../services/api'
import type { ProcessInfo } from '../types'
import { formatBytes, formatPercent, formatTime, formatUptime } from '../utils/format'

const sortOptions = [
  { key: 'cpu', label: 'CPU usage' },
  { key: 'mem', label: 'Memory (RSS)' },
  { key: 'pid', label: 'PID' },
  { key: 'name', label: 'Name' },
  { key: 'time', label: 'Runtime' },
  { key: 'user', label: 'User' },
]

export default function Processes() {
  const nav = useNavigate()
  const [sort, setSort] = useState('cpu')
  const [order, setOrder] = useState('desc')
  const [searchInput, setSearchInput] = useState('')
  const [search, setSearch] = useState('')
  const [procs, setProcs] = useState<ProcessInfo[]>([])
  const [error, setError] = useState<string | null>(null)
  const [updated, setUpdated] = useState<number | null>(null)
  const [loading, setLoading] = useState(true)
  const [autoRefresh, setAutoRefresh] = useState(true)
  const timer = useRef<number | null>(null)

  useEffect(() => {
    const t = window.setTimeout(() => setSearch(searchInput.trim()), 250)
    return () => window.clearTimeout(t)
  }, [searchInput])

  const load = useMemo(
    () => async () => {
      try {
        const res = await api.processes({ sort, order, search, limit: 500 })
        setProcs(res.processes)
        setUpdated(Date.now())
        setError(null)
      } catch (err) {
        setError(err instanceof Error ? err.message : String(err))
      } finally {
        setLoading(false)
      }
    },
    [sort, order, search],
  )

  useEffect(() => {
    load()
    if (!autoRefresh) return
    const id = window.setInterval(load, 2000)
    return () => window.clearInterval(id)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [load, autoRefresh])

  useEffect(() => () => {
    if (timer.current) window.clearInterval(timer.current)
  }, [])

  return (
    <>
      <div className="page-header">
        <div>
          <h1>Processes</h1>
          <p>
            Per-process data read from <span className="mono">/proc/&lt;pid&gt;/</span>. CPU is the delta of process
            jiffies between samples, normalised to one logical CPU (100% = one fully busy core).
          </p>
        </div>
        <div className="page-actions">
          <Badge tone="neutral">{procs.length} shown</Badge>
          <label className="row small faint" style={{ gap: 6 }}>
            <input type="checkbox" checked={autoRefresh} onChange={(e) => setAutoRefresh(e.target.checked)} />
            auto refresh 2s
          </label>
          <button className="btn sm" onClick={load} disabled={loading}>
            <IconRefresh /> Refresh
          </button>
        </div>
      </div>

      {error && (
        <div style={{ marginBottom: 14 }}>
          <Notice tone="err">Failed to load processes: {error}</Notice>
        </div>
      )}

      <Card>
        <div className="toolbar">
          <div className="row" style={{ position: 'relative', flex: 1, maxWidth: 380 }}>
            <IconSearch style={{ position: 'absolute', left: 10, color: '#5f7288', pointerEvents: 'none' }} />
            <input
              className="search"
              style={{ paddingLeft: 32, width: '100%' }}
              placeholder="Search by name, PID or user…"
              value={searchInput}
              onChange={(e) => setSearchInput(e.target.value)}
            />
          </div>
          <select value={sort} onChange={(e) => setSort(e.target.value)}>
            {sortOptions.map((o) => (
              <option key={o.key} value={o.key}>
                Sort: {o.label}
              </option>
            ))}
          </select>
          <select value={order} onChange={(e) => setOrder(e.target.value)}>
            <option value="desc">Descending</option>
            <option value="asc">Ascending</option>
          </select>
          <span className="small faint right">{updated ? `updated ${formatTime(updated)}` : ''}</span>
        </div>

        <div className="table-wrap" style={{ maxHeight: 'calc(100vh - 320px)', overflowY: 'auto' }}>
          <table className="data">
            <thead>
              <tr>
                <th>PID</th>
                <th>PPID</th>
                <th>Name</th>
                <th>User</th>
                <th>State</th>
                <th className="num">CPU %</th>
                <th className="num">CPU (sys)</th>
                <th className="num">MEM %</th>
                <th className="num">RSS</th>
                <th className="num">Thr</th>
                <th className="num">NI</th>
                <th className="num">Runtime</th>
              </tr>
            </thead>
            <tbody>
              {procs.map((p) => (
                <tr key={p.pid} className="clickable" onClick={() => nav(`/processes/${p.pid}`)}>
                  <td className="pid mono">{p.pid}</td>
                  <td className="pid mono">{p.ppid}</td>
                  <td>
                    <span>{p.name}</span>
                    {p.cmdlineAvailable && p.cmdline ? (
                      <div className="tiny faint mono" title={p.cmdline}>
                        {p.cmdline.length > 48 ? `${p.cmdline.slice(0, 48)}…` : p.cmdline}
                      </div>
                    ) : null}
                  </td>
                  <td className="faint">{p.user}</td>
                  <td>
                    <span className="mono tiny">{p.state}</span>
                  </td>
                  <td className="num">{formatPercent(p.cpuPercent)}</td>
                  <td className="num faint">{formatPercent(p.cpuPercentSystem)}</td>
                  <td className="num">{formatPercent(p.memoryPercent)}</td>
                  <td className="num">{formatBytes(p.rss)}</td>
                  <td className="num faint">{p.numThreads}</td>
                  <td className="num faint">{p.priority}</td>
                  <td className="num faint">{formatUptime(p.uptimeSeconds)}</td>
                </tr>
              ))}
              {procs.length === 0 && !loading && (
                <tr>
                  <td colSpan={12}>
                    <div className="empty">No processes match the current filter.</div>
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </Card>
    </>
  )
}
