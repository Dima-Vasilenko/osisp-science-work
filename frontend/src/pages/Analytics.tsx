import { useCallback, useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Badge, Card, Notice } from '../components/ui'
import { useLive } from '../hooks/useLive'
import { api } from '../services/api'
import type { AnalyticsConfig, Finding } from '../types'
import { formatDateTime } from '../utils/format'

export default function Analytics() {
  const live = useLive()
  const nav = useNavigate()
  const [history, setHistory] = useState<Finding[]>([])
  const [config, setConfig] = useState<AnalyticsConfig | null>(null)
  const [rules, setRules] = useState<{ rule: string; logic: string }[]>([])
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async () => {
    try {
      const [analytics, hist] = await Promise.all([api.analytics(), api.analyticsHistory(150)])
      setConfig(analytics.config)
      setRules(analytics.description)
      setHistory(hist.findings ?? [])
      setError(null)
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }, [])

  useEffect(() => {
    load()
    const id = window.setInterval(load, 4000)
    return () => window.clearInterval(id)
  }, [load])

  const activeFindings = live.findings ?? []

  const counts = useMemo(() => {
    const c = { critical: 0, warning: 0, info: 0 }
    for (const f of history) {
      if (f.severity === 'critical') c.critical++
      else if (f.severity === 'warning') c.warning++
      else c.info++
    }
    return c
  }, [history])

  return (
    <>
      <div className="page-header">
        <div>
          <h1>Analytics</h1>
          <p>
            Explainable rule engine. Each rule requires a condition to hold over consecutive samples and applies a
            cooldown. Findings are hypotheses grounded in measured values, not proof of a fault.
          </p>
        </div>
        <div className="page-actions">
          <Badge tone="critical">{counts.critical} critical</Badge>
          <Badge tone="warning">{counts.warning} warning</Badge>
          <Badge tone="info">{counts.info} info</Badge>
        </div>
      </div>

      {error && (
        <div style={{ marginBottom: 14 }}>
          <Notice tone="err">{error}</Notice>
        </div>
      )}

      <div className="grid g2" style={{ marginBottom: 16, gridTemplateColumns: '1.4fr 1fr' }}>
        <Card title="Findings history" subtitle="most recent first, persisted in SQLite">
          <div className="scroll-y" style={{ maxHeight: 520 }}>
            {history.length === 0 ? (
              <div className="empty">
                No findings recorded yet. Start a CPU or memory workload (see <span className="mono">experiments/</span>)
                to trigger rules.
              </div>
            ) : (
              history.map((f) => (
                <div className="finding-item" key={f.id}>
                  <div className="top">
                    <Badge tone={f.severity}>{f.severity}</Badge>
                    <span className="mono tiny faint">{f.ruleId}</span>
                    <span className="tiny faint right">{formatDateTime(f.timestamp)}</span>
                  </div>
                  <div className="msg">{f.message}</div>
                  <div className="rec">
                    → {f.recommendation}
                    {f.pid ? (
                      <span className="link" style={{ marginLeft: 8 }} onClick={() => nav(`/processes/${f.pid}`)}>
                        open PID {f.pid}
                      </span>
                    ) : null}
                  </div>
                  <div className="expl">
                    {f.explanation} · measured {f.measuredValue}
                    {f.unit} vs threshold {f.threshold}
                    {f.unit}
                  </div>
                </div>
              ))
            )}
          </div>
        </Card>

        <div className="stack">
          <Card title="Active now" subtitle="findings for the latest interval">
            {activeFindings.length === 0 ? (
              <div className="empty">No active findings in the current interval.</div>
            ) : (
              activeFindings.map((f, i) => (
                <div className="finding-item" key={`${f.ruleId}-${i}`}>
                  <div className="top">
                    <Badge tone={f.severity}>{f.severity}</Badge>
                    <span className="mono tiny faint">{f.ruleId}</span>
                  </div>
                  <div className="msg">{f.message}</div>
                </div>
              ))
            )}
          </Card>

          <Card title="Thresholds" subtitle="configurable on the Settings page">
            {config ? (
              <>
                <div className="kv">
                  <span className="k">Aggregate CPU</span>
                  <span className="v">
                    {config.cpuThresholdPercent}% × {config.cpuSustainSamples} samples
                  </span>
                </div>
                <div className="kv">
                  <span className="k">Memory usage</span>
                  <span className="v">{config.memoryThresholdPercent}%</span>
                </div>
                <div className="kv">
                  <span className="k">Process CPU (one core)</span>
                  <span className="v">
                    {config.processCpuThresholdPercent}% × {config.cpuSustainSamples} samples
                  </span>
                </div>
                <div className="kv">
                  <span className="k">Memory growth</span>
                  <span className="v">
                    {config.memoryGrowthMbPerMin} MB/min × {config.memoryGrowthSamples} samples
                  </span>
                </div>
                <div className="kv">
                  <span className="k">Disk read / write</span>
                  <span className="v">
                    {config.diskReadMbPerSec} / {config.diskWriteMbPerSec} MB/s
                  </span>
                </div>
                <div className="kv">
                  <span className="k">Network</span>
                  <span className="v">{config.networkMbPerSec} MB/s</span>
                </div>
                <div className="kv">
                  <span className="k">Cooldown</span>
                  <span className="v">{config.cooldownSeconds}s</span>
                </div>
              </>
            ) : (
              <div className="empty">Loading configuration…</div>
            )}
          </Card>
        </div>
      </div>

      <Card title="Rule catalogue" subtitle="documented logic used by the engine">
        <div className="table-wrap">
          <table className="data">
            <thead>
              <tr>
                <th>Rule</th>
                <th>Logic</th>
              </tr>
            </thead>
            <tbody>
              {rules.map((r) => (
                <tr key={r.rule}>
                  <td className="mono">{r.rule}</td>
                  <td className="muted">{r.logic}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>
    </>
  )
}
