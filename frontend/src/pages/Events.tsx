import { useCallback, useEffect, useMemo, useState } from 'react'
import { Badge, Card, Notice } from '../components/ui'
import { IconEvents, IconRefresh } from '../components/icons'
import { useLive } from '../hooks/useLive'
import { api } from '../services/api'
import type { EBPFStatus, EventType, SystemEvent } from '../types'
import { formatDateTime, formatNumber } from '../utils/format'

const typeTone: Record<EventType, string> = {
  exec: 'info',
  fork: 'green',
  exit: 'warning',
}

export default function Events() {
  const live = useLive()
  const [history, setHistory] = useState<SystemEvent[]>([])
  const [status, setStatus] = useState<EBPFStatus | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [typeFilter, setTypeFilter] = useState<'all' | EventType>('all')
  const [search, setSearch] = useState('')

  const load = useCallback(async () => {
    try {
      const res = await api.events(300)
      setHistory(res.events)
      setStatus(res.status)
      setError(null)
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }, [])

  useEffect(() => {
    load()
    const id = window.setInterval(load, 5000)
    return () => window.clearInterval(id)
  }, [load])

  const events = useMemo(() => {
    const seen = new Set<string>()
    const key = (e: SystemEvent) => `${e.timestamp}-${e.type}-${e.pid}-${e.comm}`
    const merged: SystemEvent[] = []
    for (const e of live.events) {
      if (!seen.has(key(e))) {
        seen.add(key(e))
        merged.push(e)
        if (merged.length >= 500) break
      }
    }
    for (const e of history) {
      if (merged.length >= 500) break
      if (!seen.has(key(e))) {
        seen.add(key(e))
        merged.push(e)
      }
    }
    return merged
  }, [live.events, history])

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase()
    return events.filter((e) => {
      if (typeFilter !== 'all' && e.type !== typeFilter) return false
      if (q && !e.comm.toLowerCase().includes(q) && String(e.pid) !== q) return false
      return true
    })
  }, [events, typeFilter, search])

  const st = live.ebpf ?? status

  return (
    <>
      <div className="page-header">
        <div>
          <h1>System Events</h1>
          <p>
            Process lifecycle events captured by the eBPF program (raw tracepoints{' '}
            <span className="mono">sched_process_exec/fork/exit</span>) and delivered through a ring buffer.
          </p>
        </div>
        <div className="page-actions">
          <button className="btn sm" onClick={load}>
            <IconRefresh /> Refresh
          </button>
        </div>
      </div>

      {error && (
        <div style={{ marginBottom: 14 }}>
          <Notice tone="err">{error}</Notice>
        </div>
      )}

      <div className="grid g3" style={{ marginBottom: 16 }}>
        <Card title="eBPF collector" subtitle={st?.kernelVersion ? `kernel ${st.kernelVersion}` : undefined}>
          <div className="kv">
            <span className="k">State</span>
            <span className="v">
              {st?.enabled ? <Badge tone="green">streaming</Badge> : st?.available ? <Badge tone="warning">available</Badge> : <Badge tone="critical">unavailable</Badge>}
            </span>
          </div>
          <div className="kv">
            <span className="k">Kernel BTF</span>
            <span className="v">{st?.btfAvailable ? <Badge tone="green">present</Badge> : <Badge tone="critical">missing</Badge>}</span>
          </div>
          <div className="kv">
            <span className="k">Events captured</span>
            <span className="v">{formatNumber(st?.eventsTotal ?? 0)}</span>
          </div>
          <div className="kv">
            <span className="k">Lost (ring buffer full)</span>
            <span className="v">{formatNumber(st?.lostEvents ?? 0)}</span>
          </div>
        </Card>

        <Card title="Attached tracepoints" subtitle="real kernel tracepoints">
          <div className="stack">
            {(st?.tracepoints ?? []).map((t) => (
              <div className="row" key={t}>
                <span className={`dot ${st?.enabled ? 'ok' : 'warn'}`} />
                <span className="mono small">{t}</span>
              </div>
            ))}
          </div>
          <div className="tiny faint" style={{ marginTop: 12 }}>
            These are lifecycle events, not a replacement for /proc performance counters.
          </div>
        </Card>

        <Card title="Events by type" subtitle="of the loaded window">
          <div className="kv">
            <span className="k">exec</span>
            <span className="v">{events.filter((e) => e.type === 'exec').length}</span>
          </div>
          <div className="kv">
            <span className="k">fork</span>
            <span className="v">{events.filter((e) => e.type === 'fork').length}</span>
          </div>
          <div className="kv">
            <span className="k">exit</span>
            <span className="v">{events.filter((e) => e.type === 'exit').length}</span>
          </div>
          <div className="kv">
            <span className="k">visible rows</span>
            <span className="v">{filtered.length}</span>
          </div>
        </Card>
      </div>

      {st && !st.enabled && (
        <div style={{ marginBottom: 16 }}>
          <Notice tone="warn">
            <div>
              <strong>eBPF telemetry is not active.</strong>
              <div style={{ marginTop: 4 }}>{st.reason || 'The collector is not running.'}</div>
              <div className="tiny faint" style={{ marginTop: 8 }}>
                To enable it: build the object with <span className="mono">make ebpf</span>, then run the backend as root
                or with <span className="mono">CAP_BPF</span> + <span className="mono">CAP_PERFMON</span>. See{' '}
                <span className="mono">docs/requirements.md</span>. This environment has{' '}
                <span className="mono">unprivileged_bpf_disabled=2</span> and no effective capabilities, so loading is
                intentionally refused rather than simulated.
              </div>
            </div>
          </Notice>
        </div>
      )}

      <Card title="Event stream" right={<IconEvents style={{ color: '#5f7288' }} />}>
        <div className="toolbar">
          <select value={typeFilter} onChange={(e) => setTypeFilter(e.target.value as 'all' | EventType)}>
            <option value="all">All types</option>
            <option value="exec">exec</option>
            <option value="fork">fork</option>
            <option value="exit">exit</option>
          </select>
          <input placeholder="Filter by comm or PID…" value={search} onChange={(e) => setSearch(e.target.value)} style={{ maxWidth: 280 }} />
          <span className="right small faint">{live.connected ? 'live + persisted' : 'persisted'}</span>
        </div>
        <div className="table-wrap" style={{ maxHeight: 'calc(100vh - 560px)', minHeight: 220, overflowY: 'auto' }}>
          <table className="data">
            <thead>
              <tr>
                <th>Time</th>
                <th>Type</th>
                <th>PID</th>
                <th>PPID</th>
                <th>TGID</th>
                <th>Comm</th>
                <th>Exit</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((e, i) => (
                <tr key={`${e.timestamp}-${e.pid}-${i}`}>
                  <td className="faint tiny">{formatDateTime(e.timestamp)}</td>
                  <td>
                    <Badge tone={typeTone[e.type]}>{e.type}</Badge>
                  </td>
                  <td className="mono">{e.pid}</td>
                  <td className="mono faint">{e.ppid}</td>
                  <td className="mono faint">{e.tgid}</td>
                  <td className="mono">{e.comm}</td>
                  <td className="mono faint">{e.type === 'exit' ? e.exitCode : ''}</td>
                </tr>
              ))}
              {filtered.length === 0 && (
                <tr>
                  <td colSpan={7}>
                    <div className="empty">
                      {st?.enabled ? 'No events match the filter yet.' : 'No events. eBPF collector is not active.'}
                    </div>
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
