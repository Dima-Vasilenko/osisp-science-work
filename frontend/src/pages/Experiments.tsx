import { useCallback, useEffect, useState } from 'react'
import { Badge, Card, Notice } from '../components/ui'
import { IconRefresh } from '../components/icons'
import { api } from '../services/api'
import type { Experiment } from '../types'
import { formatDateTime } from '../utils/format'

const workloads = [
  { key: 'cpu', label: 'CPU burn', param: 'workers', def: 1, hint: 'busy-loop workers' },
  { key: 'memory', label: 'Memory growth', param: 'mb', def: 256, hint: 'MiB to allocate' },
  { key: 'io', label: 'Disk IO', param: 'mb', def: 64, hint: 'MiB per iteration' },
  { key: 'fork', label: 'Fork storm', param: 'rate', def: 20, hint: 'processes per second' },
]

export default function Experiments() {
  const [items, setItems] = useState<Experiment[]>([])
  const [selected, setSelected] = useState<Experiment | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [notice, setNotice] = useState<{ tone: 'ok' | 'err'; text: string } | null>(null)

  const [name, setName] = useState('cpu-load-test')
  const [scenario, setScenario] = useState('high-cpu')
  const [workload, setWorkload] = useState('cpu')
  const [duration, setDuration] = useState(20)
  const [param, setParam] = useState(1)
  const [running, setRunning] = useState(false)

  const load = useCallback(async () => {
    try {
      const res = await api.experiments(50)
      setItems(res.experiments)
      setError(null)
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }, [])

  useEffect(() => {
    load()
    const id = window.setInterval(load, 3000)
    return () => window.clearInterval(id)
  }, [load])

  useEffect(() => {
    const def = workloads.find((w) => w.key === workload)
    if (def) setParam(def.def)
  }, [workload])

  const view = async (id: number) => {
    try {
      setSelected(await api.experiment(id))
    } catch (err) {
      setNotice({ tone: 'err', text: err instanceof Error ? err.message : String(err) })
    }
  }

  const start = async () => {
    setRunning(true)
    setNotice(null)
    try {
      const def = workloads.find((w) => w.key === workload)
      const params: Record<string, unknown> = def ? { [def.param]: param } : {}
      const res = await api.runExperiment(name, scenario, workload, duration, params)
      setNotice({ tone: 'ok', text: `Experiment ${res.id} started (${workload}, ${duration}s). Samples are recorded every second.` })
      await load()
      await view(res.id)
    } catch (err) {
      setNotice({ tone: 'err', text: err instanceof Error ? err.message : String(err) })
    } finally {
      setRunning(false)
    }
  }

  const def = workloads.find((w) => w.key === workload)

  return (
    <>
      <div className="page-header">
        <div>
          <h1>Experiments</h1>
          <p>
            Run reproducible, allow-listed test workloads and record real samples. The backend never executes arbitrary
            commands: only the workload names below map to fixed scripts.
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
      {notice && (
        <div style={{ marginBottom: 14 }}>
          <Notice tone={notice.tone}>{notice.text}</Notice>
        </div>
      )}

      <div className="grid g2" style={{ marginBottom: 16, gridTemplateColumns: '1fr 1.3fr' }}>
        <Card title="Run experiment" subtitle="workload + automatic /proc sampling">
          <div className="grid g2">
            <div className="field">
              <label>Name</label>
              <input value={name} onChange={(e) => setName(e.target.value)} />
            </div>
            <div className="field">
              <label>Scenario</label>
              <input value={scenario} onChange={(e) => setScenario(e.target.value)} />
            </div>
            <div className="field">
              <label>Workload</label>
              <select value={workload} onChange={(e) => setWorkload(e.target.value)}>
                {workloads.map((w) => (
                  <option key={w.key} value={w.key}>{w.label}</option>
                ))}
              </select>
            </div>
            <div className="field">
              <label>Duration (s)</label>
              <input type="number" min={2} max={3600} value={duration} onChange={(e) => setDuration(Number(e.target.value))} />
            </div>
            {def && (
              <div className="field">
                <label>{def.hint}</label>
                <input type="number" min={1} value={param} onChange={(e) => setParam(Number(e.target.value))} />
              </div>
            )}
          </div>
          <button className="btn primary" onClick={start} disabled={running || !name}>
            {running ? <span className="spinner" /> : null} Start experiment
          </button>
          <div className="hint" style={{ marginTop: 10 }}>
            Only one experiment may run at a time. Samples persist to SQLite every second; results appear when finished.
          </div>
        </Card>

        <Card title="Selected experiment" subtitle={selected ? `#${selected.id} ${selected.name}` : 'none selected'}>
          {!selected ? (
            <div className="empty">Select an experiment from the list to see its recorded samples and summary.</div>
          ) : (
            <>
              <div className="row wrap" style={{ gap: 8, marginBottom: 12 }}>
                <Badge tone={selected.finished ? 'green' : 'warning'}>{selected.finished ? 'finished' : 'running/queued'}</Badge>
                <Badge tone="neutral">workload {String(selected.parameters?.workload ?? '—')}</Badge>
                <Badge tone="neutral">{selected.samples} samples</Badge>
                <a className="btn sm ghost right" href={api.experimentCsvUrl(selected.id)} download>
                  Export CSV
                </a>
              </div>
              <div className="kv">
                <span className="k">Scenario</span>
                <span className="v">{selected.scenario || '—'}</span>
              </div>
              <div className="kv">
                <span className="k">Started</span>
                <span className="v">{formatDateTime(selected.timestamp)}</span>
              </div>
              <div className="kv">
                <span className="k">Duration</span>
                <span className="v">{selected.durationSec}s</span>
              </div>
              <div className="kv">
                <span className="k">Parameters</span>
                <span className="v mono tiny">{JSON.stringify(selected.parameters)}</span>
              </div>
              {selected.notes && (
                <div className="tiny faint" style={{ marginTop: 8, wordBreak: 'break-all' }}>{selected.notes}</div>
              )}
              <div style={{ marginTop: 12 }}>
                <div className="tiny faint" style={{ marginBottom: 6 }}>summary results</div>
                <div className="table-wrap">
                  <table className="data">
                    <thead>
                      <tr>
                        <th>Method</th>
                        <th>Metric</th>
                        <th className="num">Value</th>
                        <th>Unit</th>
                      </tr>
                    </thead>
                    <tbody>
                      {(selected.results ?? []).map((r, i) => (
                        <tr key={i}>
                          <td className="mono">{r.method}</td>
                          <td>{r.metric}</td>
                          <td className="num">{r.value}</td>
                          <td className="faint">{r.unit}</td>
                        </tr>
                      ))}
                      {(selected.results ?? []).length === 0 && (
                        <tr>
                          <td colSpan={4}>
                            <div className="empty">No summary yet (experiment may still be running).</div>
                          </td>
                        </tr>
                      )}
                    </tbody>
                  </table>
                </div>
              </div>
            </>
          )}
        </Card>
      </div>

      <Card title="Experiment history" subtitle="persisted runs and recorded sample counts">
        <div className="table-wrap">
          <table className="data">
            <thead>
              <tr>
                <th>ID</th>
                <th>Name</th>
                <th>Scenario</th>
                <th>Workload</th>
                <th className="num">Duration</th>
                <th className="num">Samples</th>
                <th>Status</th>
                <th>Started</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {items.map((e) => (
                <tr key={e.id} className="clickable" onClick={() => view(e.id)}>
                  <td className="mono pid">{e.id}</td>
                  <td>{e.name}</td>
                  <td className="faint">{e.scenario}</td>
                  <td className="mono faint">{String(e.parameters?.workload ?? '—')}</td>
                  <td className="num">{e.durationSec}s</td>
                  <td className="num">{e.samples}</td>
                  <td>
                    <Badge tone={e.finished ? 'green' : 'warning'}>{e.finished ? 'finished' : 'running'}</Badge>
                  </td>
                  <td className="faint tiny">{formatDateTime(e.timestamp)}</td>
                  <td>
                    <a className="btn sm ghost" href={api.experimentCsvUrl(e.id)} download onClick={(ev) => ev.stopPropagation()}>
                      CSV
                    </a>
                  </td>
                </tr>
              ))}
              {items.length === 0 && (
                <tr>
                  <td colSpan={9}>
                    <div className="empty">No experiments yet. Start one above, or use the scripts in experiments/scripts/.</div>
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </Card>

      <Card title="Comparative research" subtitle="overhead of monitoring methods" className="flat">
        <div className="notice">
          <div>
            For the reproducible overhead comparison (baseline vs /proc polling vs strace vs perf vs eBPF) run:
            <div className="mono small" style={{ marginTop: 6 }}>
              python3 experiments/scripts/run_comparison.py
            </div>
            <div className="tiny faint" style={{ marginTop: 6 }}>
              The script records only measurements it actually performs and marks methods it cannot run (for example
              eBPF without root, or perf under <span className="mono">perf_event_paranoid=4</span>) as unavailable with
              the exact reason. See <span className="mono">experiments/results/</span> and{' '}
              <span className="mono">docs/research-methodology.md</span>.
            </div>
          </div>
        </div>
      </Card>
    </>
  )
}
