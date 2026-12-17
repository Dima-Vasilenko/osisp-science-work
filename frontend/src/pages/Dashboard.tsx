import { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { TimeSeriesChart } from '../components/charts'
import { Badge, Card, Gauge, Notice, ProgressBar } from '../components/ui'
import { useLive } from '../hooks/useLive'
import { api } from '../services/api'
import type { SystemInfo } from '../types'
import { formatBytes, formatPercent, formatRate, formatUptime } from '../utils/format'

export default function Dashboard() {
  const live = useLive()
  const nav = useNavigate()
  const [info, setInfo] = useState<SystemInfo | null>(null)

  useEffect(() => {
    api.systemInfo().then(setInfo).catch(() => undefined)
  }, [])

  const snap = live.snapshot
  const chartData = useMemo(() => live.history.map((p) => ({ ...p })), [live.history])

  if (!snap) {
    return (
      <>
        <div className="page-header">
          <div>
            <h1>Dashboard</h1>
            <p>Waiting for the first measurement from the backend…</p>
          </div>
        </div>
        {live.error ? <Notice tone="err">Backend unavailable: {live.error}</Notice> : <Notice>Connecting to backend…</Notice>}
      </>
    )
  }

  const cpu = snap.cpu
  const mem = snap.memory
  const net = snap.network
  const mounts = snap.disk.mounts ?? []
  const netIfaces = net.interfaces ?? []
  const topProcesses = live.topProcesses ?? []
  const activeFindings = live.findings ?? []
  const totalDisk = mounts.reduce((a, m) => a + m.total, 0)
  const usedDisk = mounts.reduce((a, m) => a + m.used, 0)

  return (
    <>
      <div className="page-header">
        <div>
          <h1>Dashboard</h1>
          <p>
            Real-time CPU, memory, disk and network telemetry collected from <span className="mono">/proc</span> and{' '}
            <span className="mono">/sys</span>. Values are computed from counter deltas between samples.
          </p>
        </div>
        <div className="page-actions">
          <Badge tone={live.connected ? 'green' : 'critical'}>{live.connected ? 'live stream' : 'disconnected'}</Badge>
          <span className="small faint">interval {cpu.intervalSeconds.toFixed(2)}s</span>
        </div>
      </div>

      <div className="grid g-cpu" style={{ marginBottom: 16 }}>
        <Card title="CPU" subtitle={`${cpu.logicalCores} logical processors`}>
          <div className="split">
            <Gauge value={cpu.usagePercent} label="total" />
            <div style={{ flex: 1, minWidth: 0 }}>
              <div className="kv">
                <span className="k">User</span>
                <span className="v">{formatPercent(cpu.breakdown.user)}</span>
              </div>
              <div className="kv">
                <span className="k">System</span>
                <span className="v">{formatPercent(cpu.breakdown.system)}</span>
              </div>
              <div className="kv">
                <span className="k">I/O wait</span>
                <span className="v">{formatPercent(cpu.breakdown.iowait)}</span>
              </div>
              <div className="kv">
                <span className="k">Idle</span>
                <span className="v">{formatPercent(cpu.breakdown.idle)}</span>
              </div>
              <div className="row wrap" style={{ marginTop: 10, gap: 6 }}>
                <span className="chip">load 1m: {cpu.loadAvg[0].toFixed(2)}</span>
                <span className="chip">5m: {cpu.loadAvg[1].toFixed(2)}</span>
                <span className="chip">15m: {cpu.loadAvg[2].toFixed(2)}</span>
              </div>
            </div>
          </div>
          {cpu.perCore.length > 0 && (
            <div className="cores-grid">
              {cpu.perCore.map((c) => (
                <div className="core" key={c.id}>
                  <div className="cn">core {c.id}</div>
                  <div className="cv">{c.usagePercent.toFixed(0)}%</div>
                </div>
              ))}
            </div>
          )}
        </Card>

        <Card title="Memory" subtitle={`${formatBytes(mem.total)} total`}>
          <div className="split">
            <Gauge value={mem.usagePercent} label="used" />
            <div style={{ flex: 1, minWidth: 0 }}>
              <div className="kv">
                <span className="k">Used</span>
                <span className="v">{formatBytes(mem.used)}</span>
              </div>
              <div className="kv">
                <span className="k">Available</span>
                <span className="v">{formatBytes(mem.available)}</span>
              </div>
              <div className="kv">
                <span className="k">Cached</span>
                <span className="v">{formatBytes(mem.cached)}</span>
              </div>
              <div className="kv">
                <span className="k">Buffers</span>
                <span className="v">{formatBytes(mem.buffers)}</span>
              </div>
            </div>
          </div>
          <div style={{ marginTop: 10 }}>
            <ProgressBar
              label="Swap"
              right={`${formatBytes(mem.swapUsed)} / ${formatBytes(mem.swapTotal)}`}
              value={mem.swapPercent}
            />
          </div>
        </Card>

        <Card title="System" subtitle={info?.hostname ?? 'host'}>
          <div className="kv">
            <span className="k">Operating system</span>
            <span className="v">{info?.os ?? '—'}</span>
          </div>
          <div className="kv">
            <span className="k">Kernel</span>
            <span className="v mono">{info?.kernel ?? '—'}</span>
          </div>
          <div className="kv">
            <span className="k">Uptime</span>
            <span className="v">{formatUptime(cpu.uptimeSeconds)}</span>
          </div>
          <div className="kv">
            <span className="k">Processes</span>
            <span className="v">{live.processCount}</span>
          </div>
          <div className="kv">
            <span className="k">Filesystem usage</span>
            <span className="v">
              {formatBytes(usedDisk)} / {formatBytes(totalDisk)}
            </span>
          </div>
          <div className="kv">
            <span className="k">Net RX / TX (total)</span>
            <span className="v">
              {formatBytes(netIfaces.reduce((a, i) => a + i.totalRxBytes, 0))} /{' '}
              {formatBytes(netIfaces.reduce((a, i) => a + i.totalTxBytes, 0))}
            </span>
          </div>
        </Card>
      </div>

      <div className="grid g2" style={{ marginBottom: 16 }}>
        <Card title="CPU & Memory history" subtitle="percentage over time">
          <TimeSeriesChart
            data={chartData}
            yFormatter={(v) => `${v.toFixed(0)}%`}
            yDomain={[0, 100]}
            series={[
              { key: 'cpu', name: 'CPU', color: '#3b82f6' },
              { key: 'mem', name: 'Memory', color: '#a855f7' },
            ]}
          />
        </Card>
        <Card title="Disk throughput" subtitle="read / write across block devices">
          <TimeSeriesChart
            data={chartData}
            yFormatter={(v) => formatRate(v)}
            series={[
              { key: 'diskRead', name: 'Read', color: '#22d3ee' },
              { key: 'diskWrite', name: 'Write', color: '#f97316' },
            ]}
          />
        </Card>
      </div>

      <div className="grid g2" style={{ marginBottom: 16 }}>
        <Card title="Network throughput" subtitle="rx / tx excluding loopback">
          <TimeSeriesChart
            data={chartData}
            yFormatter={(v) => formatRate(v)}
            series={[
              { key: 'netRx', name: 'RX', color: '#22c55e' },
              { key: 'netTx', name: 'TX', color: '#eab308' },
            ]}
          />
        </Card>
        <Card title="Filesystem usage" subtitle={`${mounts.length} mounts`}>
          <div className="scroll-y">
            {mounts.map((m) => (
              <div key={m.mountpoint} style={{ marginBottom: 4 }}>
                <ProgressBar
                  label={
                    <span>
                      <span className="mono">{m.mountpoint}</span> <span className="faint tiny">({m.fstype})</span>
                    </span>
                  }
                  right={`${formatBytes(m.used)} / ${formatBytes(m.total)} · ${formatPercent(m.usagePercent)}`}
                  value={m.usagePercent}
                />
              </div>
            ))}
            {mounts.length === 0 && <div className="empty">No real filesystems found.</div>}
          </div>
        </Card>
      </div>

      <div className="grid g2">
        <Card
          title="Top processes"
          subtitle="sorted by CPU (single-core normalised)"
          right={
            <button className="btn sm ghost" onClick={() => nav('/processes')}>
              View all
            </button>
          }
        >
          <div className="table-wrap">
            <table className="data">
              <thead>
                <tr>
                  <th>PID</th>
                  <th>Name</th>
                  <th>User</th>
                  <th className="num">CPU</th>
                  <th className="num">MEM</th>
                  <th className="num">RSS</th>
                </tr>
              </thead>
              <tbody>
                {topProcesses.map((p) => (
                  <tr key={p.pid} className="clickable" onClick={() => nav(`/processes/${p.pid}`)}>
                    <td className="pid mono">{p.pid}</td>
                    <td>{p.name}</td>
                    <td className="faint">{p.user}</td>
                    <td className="num">{p.cpuPercent.toFixed(1)}%</td>
                    <td className="num">{p.memoryPercent.toFixed(1)}%</td>
                    <td className="num">{formatBytes(p.rss)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Card>

        <Card
          title="Active findings"
          subtitle="rule-based analytics for the current interval"
          right={
            <button className="btn sm ghost" onClick={() => nav('/analytics')}>
              Analytics
            </button>
          }
        >
          {activeFindings.length === 0 ? (
            <div className="empty">
              No findings in this interval. Rules require sustained conditions and apply a cooldown.
            </div>
          ) : (
            <div className="scroll-y">
              {activeFindings.map((f, idx) => (
                <div className="finding-item" key={`${f.ruleId}-${f.pid}-${idx}`}>
                  <div className="top">
                    <Badge tone={f.severity}>{f.severity}</Badge>
                    <span className="mono tiny faint">{f.ruleId}</span>
                    {f.pid ? <span className="tiny faint">pid {f.pid}</span> : null}
                  </div>
                  <div className="msg">{f.message}</div>
                  <div className="rec">→ {f.recommendation}</div>
                </div>
              ))}
            </div>
          )}
        </Card>
      </div>
    </>
  )
}
