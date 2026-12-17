import { useCallback, useEffect, useState } from 'react'
import { Badge, Card, ConfirmDialog, Notice } from '../components/ui'
import { IconRefresh, IconResources } from '../components/icons'
import { api } from '../services/api'
import type { ActionRecord, CgroupStats, CgroupStatus } from '../types'
import { formatBytes, formatDateTime, formatPercent } from '../utils/format'

type Pending = { kind: 'limits' | 'addpid' | 'delete' } | null

export default function Resources() {
  const [status, setStatus] = useState<CgroupStatus | null>(null)
  const [stats, setStats] = useState<CgroupStats | null>(null)
  const [actions, setActions] = useState<ActionRecord[]>([])
  const [suffix, setSuffix] = useState('demo')
  const [active, setActive] = useState<string | null>(null)
  const [cpuPercent, setCpuPercent] = useState(50)
  const [memoryMB, setMemoryMB] = useState(256)
  const [pid, setPid] = useState('')
  const [notice, setNotice] = useState<{ tone: 'ok' | 'err' | 'warn'; text: string } | null>(null)
  const [pending, setPending] = useState<Pending>(null)
  const [busy, setBusy] = useState(false)

  const loadStatus = useCallback(async () => {
    try {
      setStatus(await api.cgroupStatus())
    } catch (err) {
      setNotice({ tone: 'err', text: err instanceof Error ? err.message : String(err) })
    }
  }, [])

  const loadActions = useCallback(async () => {
    try {
      const res = await api.actions(40)
      setActions(res.actions)
    } catch {
      /* non-fatal */
    }
  }, [])

  const loadStats = useCallback(async () => {
    if (!active) return
    try {
      setStats(await api.cgroupStats(active))
    } catch {
      setStats(null)
    }
  }, [active])

  useEffect(() => {
    loadStatus()
    loadActions()
    const id = window.setInterval(() => {
      loadStatus()
      loadActions()
    }, 4000)
    return () => window.clearInterval(id)
  }, [loadStatus, loadActions])

  useEffect(() => {
    if (!active) return
    loadStats()
    const id = window.setInterval(loadStats, 2000)
    return () => window.clearInterval(id)
  }, [active, loadStats])

  const createGroup = async () => {
    setBusy(true)
    setNotice(null)
    try {
      const res = await api.createCgroup(suffix)
      setActive(suffix)
      setNotice({ tone: 'ok', text: `Created cgroup ${res.name}.` })
      await loadStatus()
    } catch (err) {
      setNotice({ tone: 'err', text: err instanceof Error ? err.message : String(err) })
    } finally {
      setBusy(false)
    }
  }

  const execute = async () => {
    if (!pending || !active) return
    setBusy(true)
    setNotice(null)
    try {
      if (pending.kind === 'limits') {
        const memBytes = memoryMB > 0 ? memoryMB * 1024 * 1024 : 0
        const res = await api.setCgroupLimits(active, cpuPercent, memBytes)
        setStats(res.stats)
        setNotice({
          tone: 'ok',
          text: `Applied limits to ${active}: cpu ${cpuPercent}% of one CPU, memory ${memoryMB > 0 ? `${memoryMB} MiB` : 'unlimited'}.`,
        })
      } else if (pending.kind === 'addpid') {
        const n = Number(pid)
        if (!Number.isInteger(n) || n <= 0) throw new Error('Enter a valid PID')
        const res = await api.addCgroupPid(active, n)
        setStats(res.stats)
        setNotice({ tone: 'ok', text: `Moved PID ${n} into ${active}.` })
      } else {
        await api.deleteCgroup(active)
        setNotice({ tone: 'ok', text: `Removed cgroup ${active}.` })
        setActive(null)
        setStats(null)
      }
      await loadStatus()
      await loadActions()
      setPending(null)
    } catch (err) {
      setNotice({ tone: 'err', text: err instanceof Error ? err.message : String(err) })
    } finally {
      setBusy(false)
    }
  }

  const canManage = status?.canManage === true

  return (
    <>
      <div className="page-header">
        <div>
          <h1>Resource Control</h1>
          <p>
            Manage only a dedicated test group under <span className="mono">cgroups v2</span>. Limits are written and then
            read back to verify they were applied; actual usage is read from the group's own files.
          </p>
        </div>
        <div className="page-actions">
          <button className="btn sm" onClick={() => { loadStatus(); loadActions() }}>
            <IconRefresh /> Refresh
          </button>
        </div>
      </div>

      {notice && (
        <div style={{ marginBottom: 14 }}>
          <Notice tone={notice.tone}>{notice.text}</Notice>
        </div>
      )}

      {status && !canManage && (
        <div style={{ marginBottom: 16 }}>
          <Notice tone="warn">
            <div>
              <strong>cgroups management is read-only in this environment.</strong>
              <div style={{ marginTop: 4 }}>{status.reason || 'Insufficient privileges to modify the cgroup hierarchy.'}</div>
              <div className="tiny faint" style={{ marginTop: 6 }}>
                The hierarchy and controllers below are real and detected from the running kernel. To enable control,
                run the backend with sufficient privileges or delegate a writable cgroup subtree.
              </div>
            </div>
          </Notice>
        </div>
      )}

      <div className="grid g3" style={{ marginBottom: 16 }}>
        <Card title="cgroups v2 status" subtitle={status?.mountpoint}>
          <div className="kv">
            <span className="k">Unified hierarchy</span>
            <span className="v">{status?.enabled ? <Badge tone="green">available</Badge> : <Badge tone="critical">missing</Badge>}</span>
          </div>
          <div className="kv">
            <span className="k">Manageable</span>
            <span className="v">{canManage ? <Badge tone="green">yes</Badge> : <Badge tone="warning">no</Badge>}</span>
          </div>
          <div className="kv">
            <span className="k">Test group prefix</span>
            <span className="v mono">{status?.testGroupPrefix}</span>
          </div>
          <div className="kv">
            <span className="k">Current cgroup</span>
            <span className="v mono tiny" style={{ wordBreak: 'break-all' }}>{status?.currentCgroup || '—'}</span>
          </div>
          <div style={{ marginTop: 10 }}>
            <div className="tiny faint" style={{ marginBottom: 6 }}>controllers</div>
            <div className="row wrap" style={{ gap: 6 }}>
              {(status?.controllers ?? []).map((c) => (
                <span className="chip" key={c}>{c}</span>
              ))}
            </div>
          </div>
        </Card>

        <Card title="Create test group" subtitle="a dedicated group; never a system group">
          <div className="field">
            <label>Group name suffix</label>
            <input value={suffix} onChange={(e) => setSuffix(e.target.value)} placeholder="demo" />
            <span className="hint">
              final name: <span className="mono">{status?.testGroupPrefix}{suffix}</span>
            </span>
          </div>
          <button className="btn primary" onClick={createGroup} disabled={!canManage || busy || !suffix}>
            Create cgroup
          </button>
          {active && (
            <div className="tiny faint" style={{ marginTop: 10 }}>
              managing: <span className="mono">{status?.testGroupPrefix}{active}</span>
            </div>
          )}
        </Card>

        <Card title="Applied usage" subtitle={active ? `${status?.testGroupPrefix}${active}` : 'select a group'}>
          {!active || !stats ? (
            <div className="empty">Create or select a test group to see live usage.</div>
          ) : (
            <>
              <div className="row wrap" style={{ gap: 6, marginBottom: 10 }}>
                <Badge tone={stats.applied ? 'green' : 'warning'}>{stats.applied ? 'limits applied' : 'limits not verified'}</Badge>
                {stats.verifiedNote && <span className="tiny faint">{stats.verifiedNote}</span>}
              </div>
              <div className="kv">
                <span className="k">cpu.max</span>
                <span className="v mono">{stats.cpuMax}</span>
              </div>
              <div className="kv">
                <span className="k">memory.max</span>
                <span className="v mono">{stats.memoryMax === 'max' ? 'unlimited' : formatBytes(Number(stats.memoryMax))}</span>
              </div>
              <div className="kv">
                <span className="k">memory.current</span>
                <span className="v">{formatBytes(stats.memoryCurrent)}</span>
              </div>
              <div className="kv">
                <span className="k">CPU usage</span>
                <span className="v">{formatPercent(stats.cpuUsagePercent)} of one core</span>
              </div>
              <div className="kv">
                <span className="k">PIDs</span>
                <span className="v mono">{stats.pids.length ? stats.pids.join(', ') : 'none'}</span>
              </div>
            </>
          )}
        </Card>
      </div>

      <div className="grid g2" style={{ marginBottom: 16 }}>
        <Card title="Limits" subtitle="write cpu.max and memory.max, then verify by reading back">
          <div className="row wrap" style={{ alignItems: 'flex-end', gap: 14 }}>
            <div className="field" style={{ marginBottom: 0 }}>
              <label>CPU limit (% of one core)</label>
              <input type="number" min={1} max={10000} value={cpuPercent} onChange={(e) => setCpuPercent(Number(e.target.value))} />
            </div>
            <div className="field" style={{ marginBottom: 0 }}>
              <label>Memory limit (MiB, 0 = unlimited)</label>
              <input type="number" min={0} value={memoryMB} onChange={(e) => setMemoryMB(Number(e.target.value))} />
            </div>
            <button className="btn primary" disabled={!active || !canManage || busy} onClick={() => setPending({ kind: 'limits' })}>
              Apply limits
            </button>
          </div>
          <div className="hint" style={{ marginTop: 10 }}>
            Example: CPU 50% writes <span className="mono">cpu.max = 50000 100000</span>. Memory 0 writes{' '}
            <span className="mono">memory.max = max</span>.
          </div>
        </Card>

        <Card title="Add process to group" subtitle="cgroup.procs">
          <div className="row wrap" style={{ alignItems: 'flex-end', gap: 14 }}>
            <div className="field" style={{ marginBottom: 0, flex: 1 }}>
              <label>PID</label>
              <input value={pid} onChange={(e) => setPid(e.target.value)} placeholder="e.g. 12345" />
            </div>
            <button className="btn primary" disabled={!active || !canManage || busy || !pid} onClick={() => setPending({ kind: 'addpid' })}>
              Move into group
            </button>
          </div>
          <div className="hint" style={{ marginTop: 10 }}>
            Move a test workload (e.g. <span className="mono">experiments/workloads/cpu_burn.py</span>) into the group,
            then observe that its actual CPU share is constrained.
          </div>
          <div style={{ marginTop: 14 }}>
            <button className="btn danger" disabled={!active || busy} onClick={() => setPending({ kind: 'delete' })}>
              Delete test group
            </button>
          </div>
        </Card>
      </div>

      <Card title="Control operation audit log" subtitle="every management action is recorded" right={<IconResources style={{ color: '#5f7288' }} />}>
        <div className="table-wrap" style={{ maxHeight: 320, overflowY: 'auto' }}>
          <table className="data">
            <thead>
              <tr>
                <th>Time</th>
                <th>Action</th>
                <th>Target</th>
                <th>Params</th>
                <th>Result</th>
              </tr>
            </thead>
            <tbody>
              {actions.map((a) => (
                <tr key={a.id}>
                  <td className="faint tiny">{formatDateTime(a.timestamp)}</td>
                  <td className="mono">{a.action}</td>
                  <td className="mono">{a.target}</td>
                  <td className="mono tiny faint" style={{ maxWidth: 240, wordBreak: 'break-all' }}>{a.params}</td>
                  <td>
                    <Badge tone={a.success ? 'green' : 'critical'}>{a.success ? 'ok' : 'error'}</Badge>
                    {a.error && <div className="tiny faint" style={{ marginTop: 3 }}>{a.error}</div>}
                  </td>
                </tr>
              ))}
              {actions.length === 0 && (
                <tr>
                  <td colSpan={5}>
                    <div className="empty">No control operations yet.</div>
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </Card>

      <ConfirmDialog
        open={pending !== null}
        title={
          pending?.kind === 'delete'
            ? 'Delete test cgroup'
            : pending?.kind === 'limits'
              ? 'Apply resource limits'
              : 'Move process into cgroup'
        }
        danger={pending?.kind === 'delete'}
        confirmLabel={pending?.kind === 'delete' ? 'Delete group' : 'Apply'}
        busy={busy}
        body={
          pending?.kind === 'delete' ? (
            <>Remove <strong>{active}</strong>? Managed PIDs are moved back to the root cgroup first. The group is removed only when empty.</>
          ) : pending?.kind === 'limits' ? (
            <>
              Apply to <strong>{active}</strong>: CPU <strong>{cpuPercent}%</strong> of one core, memory{' '}
              <strong>{memoryMB > 0 ? `${memoryMB} MiB` : 'unlimited'}</strong>.
            </>
          ) : (
            <>
              Move PID <strong>{pid}</strong> into <strong>{active}</strong>. Only move processes you own and intend to
              test.
            </>
          )
        }
        onCancel={() => setPending(null)}
        onConfirm={execute}
      />
    </>
  )
}
