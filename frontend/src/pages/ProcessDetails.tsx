import { useCallback, useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { Badge, Card, ConfirmDialog, Notice, ProgressBar } from '../components/ui'
import { IconAlert, IconShield } from '../components/icons'
import { api } from '../services/api'
import type { ProcessDetail } from '../types'
import { formatBytes, formatDateTime, formatPercent, formatUptime } from '../utils/format'

type Pending =
  | { kind: 'renice'; nice: number }
  | { kind: 'signal'; signal: string }
  | null

const signals = ['SIGTERM', 'SIGINT', 'SIGHUP', 'SIGSTOP', 'SIGCONT', 'SIGUSR1', 'SIGUSR2', 'SIGKILL']

export default function ProcessDetails() {
  const { pid } = useParams()
  const nav = useNavigate()
  const pidNum = Number(pid)
  const [detail, setDetail] = useState<ProcessDetail | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [notice, setNotice] = useState<{ tone: 'ok' | 'err'; text: string } | null>(null)
  const [nice, setNice] = useState(0)
  const [pending, setPending] = useState<Pending>(null)
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    try {
      const d = await api.processDetail(pidNum)
      setDetail(d)
      setNice(d.priority)
      setError(null)
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }, [pidNum])

  useEffect(() => {
    load()
    const id = window.setInterval(load, 1500)
    return () => window.clearInterval(id)
  }, [load])

  const execute = async () => {
    if (!pending) return
    setBusy(true)
    setNotice(null)
    try {
      if (pending.kind === 'renice') {
        const res = await api.renice(pidNum, pending.nice)
        setNotice({ tone: 'ok', text: `nice changed to ${res.nice} for PID ${pidNum}.` })
      } else {
        await api.signal(pidNum, pending.signal)
        setNotice({ tone: 'ok', text: `${pending.signal} sent to PID ${pidNum}.` })
      }
      setPending(null)
      await load()
    } catch (err) {
      setNotice({ tone: 'err', text: err instanceof Error ? err.message : String(err) })
    } finally {
      setBusy(false)
    }
  }

  if (error && !detail) {
    return (
      <>
        <div className="page-header">
          <div>
            <h1>Process {pid}</h1>
            <p>Process details are unavailable.</p>
          </div>
          <div className="page-actions">
            <button className="btn" onClick={() => nav('/processes')}>
              Back to processes
            </button>
          </div>
        </div>
        <Notice tone="err">{error}</Notice>
      </>
    )
  }

  if (!detail) return <div className="empty"><span className="spinner" /> Loading process…</div>

  const d = detail

  return (
    <>
      <div className="page-header">
        <div>
          <div className="row" style={{ gap: 10 }}>
            <h1>{d.name}</h1>
            <Badge tone="neutral">PID {d.pid}</Badge>
            <Badge tone="info">state {d.state}</Badge>
            <Badge tone={d.cpuPercent > 50 ? 'warning' : 'green'}>{formatPercent(d.cpuPercent)} CPU</Badge>
          </div>
          <p className="mono" style={{ color: '#93a4b8' }}>
            {d.exe || 'executable path unavailable'}
          </p>
        </div>
        <div className="page-actions">
          <Link to="/processes" className="btn ghost">
            ← Processes
          </Link>
        </div>
      </div>

      {notice && (
        <div style={{ marginBottom: 14 }}>
          <Notice tone={notice.tone === 'ok' ? 'ok' : 'err'}>{notice.text}</Notice>
        </div>
      )}

      <div className="grid g3" style={{ marginBottom: 16 }}>
        <Card title="CPU" subtitle="interval-normalised">
          <div className="metric">
            {formatPercent(d.cpuPercent)} <span className="metric-unit">of one core</span>
          </div>
          <div className="metric-label">{formatPercent(d.cpuPercentSystem, 2)} of the whole machine</div>
          <div style={{ marginTop: 12 }}>
            <ProgressBar label="CPU share (one core)" right={formatPercent(d.cpuPercent)} value={d.cpuPercent} />
          </div>
          <div className="kv" style={{ marginTop: 8 }}>
            <span className="k">Threads</span>
            <span className="v">{d.numThreads}</span>
          </div>
          <div className="kv">
            <span className="k">Context switches (vol / invol)</span>
            <span className="v">
              {d.voluntaryCtxtSwitches} / {d.involuntaryCtxtSwitches}
            </span>
          </div>
        </Card>

        <Card title="Memory" subtitle={`${formatPercent(d.memoryPercent, 2)} of RAM`}>
          <div className="metric">
            {formatBytes(d.rss)} <span className="metric-unit">RSS</span>
          </div>
          <div className="metric-label">virtual size {formatBytes(d.vsz)}</div>
          <div style={{ marginTop: 12 }}>
            <ProgressBar label="RSS share of RAM" right={formatPercent(d.memoryPercent, 2)} value={d.memoryPercent} />
          </div>
          <div className="kv" style={{ marginTop: 8 }}>
            <span className="k">RSS limit</span>
            <span className="v">{d.rssLimit ? formatBytes(d.rssLimit) : 'unlimited'}</span>
          </div>
        </Card>

        <Card title="Disk IO" subtitle="cumulative process counters">
          <div className="kv">
            <span className="k">Read</span>
            <span className="v">{formatBytes(d.readBytes)}</span>
          </div>
          <div className="kv">
            <span className="k">Written</span>
            <span className="v">{formatBytes(d.writeBytes)}</span>
          </div>
          {d.readBytesError && <div className="tiny faint" style={{ marginTop: 8 }}>read: {d.readBytesError}</div>}
          {d.writeBytesError && <div className="tiny faint">write: {d.writeBytesError}</div>}
          <div className="kv" style={{ marginTop: 8 }}>
            <span className="k">Priority (nice)</span>
            <span className="v">{d.priority}</span>
          </div>
        </Card>
      </div>

      <div className="grid g2" style={{ marginBottom: 16 }}>
        <Card title="Process metadata">
          <div className="kv">
            <span className="k">PID / PPID</span>
            <span className="v mono">
              {d.pid} / {d.ppid}
            </span>
          </div>
          <div className="kv">
            <span className="k">Owner</span>
            <span className="v">{d.user}</span>
          </div>
          <div className="kv">
            <span className="k">Started</span>
            <span className="v">{formatDateTime(d.startTime)}</span>
          </div>
          <div className="kv">
            <span className="k">Runtime</span>
            <span className="v">{formatUptime(d.uptimeSeconds)}</span>
          </div>
          <div className="kv">
            <span className="k">Working directory</span>
            <span className="v mono" style={{ wordBreak: 'break-all' }}>{d.workingDir || '—'}</span>
          </div>
          <div className="kv">
            <span className="k">Command line</span>
            <span className="v mono" style={{ wordBreak: 'break-all' }}>{d.cmdline || (d.cmdlineAvailable ? '—' : 'unavailable or empty')}</span>
          </div>
        </Card>

        <Card
          title="Control operations"
          subtitle="every action requires explicit confirmation and is audited"
          right={<IconShield style={{ color: '#5f7288' }} />}
        >
          <div className="notice" style={{ marginBottom: 14 }}>
            <IconAlert style={{ flex: '0 0 auto', marginTop: 2 }} />
            <div>
              Critical system processes (PID 1/2, kernel threads, the monitor itself) are protected. Permission errors
              from the kernel are reported verbatim.
            </div>
          </div>

          <div className="field">
            <label>Change priority (renice)</label>
            <div className="row">
              <input
                type="number"
                min={-20}
                max={19}
                value={nice}
                onChange={(e) => setNice(Number(e.target.value))}
                style={{ width: 110 }}
              />
              <button className="btn primary" onClick={() => setPending({ kind: 'renice', nice })}>
                Apply nice {nice}
              </button>
              <span className="hint">range −20 (high) … 19 (low); current {d.priority}</span>
            </div>
          </div>

          <div className="field">
            <label>Send signal</label>
            <div className="row wrap">
              {signals.map((s) => (
                <button
                  key={s}
                  className={`btn sm ${s === 'SIGKILL' || s === 'SIGTERM' ? 'danger' : ''}`}
                  onClick={() => setPending({ kind: 'signal', signal: s })}
                >
                  {s}
                </button>
              ))}
            </div>
          </div>
        </Card>
      </div>

      <ConfirmDialog
        open={pending !== null}
        title={pending?.kind === 'renice' ? 'Confirm priority change' : 'Confirm signal delivery'}
        body={
          pending?.kind === 'renice' ? (
            <>
              Set nice value of <strong>{d.name}</strong> (PID {d.pid}) from {d.priority} to <strong>{pending.nice}</strong>?
            </>
          ) : pending?.kind === 'signal' ? (
            <>
              Send <strong>{pending.signal}</strong> to <strong>{d.name}</strong> (PID {d.pid})? Some signals terminate the
              process immediately.
            </>
          ) : null
        }
        confirmLabel={pending?.kind === 'signal' && (pending.signal === 'SIGKILL' || pending.signal === 'SIGTERM') ? 'Send signal' : 'Confirm'}
        danger={pending?.kind === 'signal' && (pending.signal === 'SIGKILL' || pending.signal === 'SIGTERM')}
        busy={busy}
        onCancel={() => setPending(null)}
        onConfirm={execute}
      />
    </>
  )
}
