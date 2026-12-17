import { useEffect, useState } from 'react'
import { Badge, Card, Notice } from '../components/ui'
import { useLive } from '../hooks/useLive'
import { api } from '../services/api'
import type { Settings as SettingsType, SystemInfo } from '../types'
import { formatBytes, formatDateTime, formatUptime } from '../utils/format'

const num = (v: string) => (v === '' ? 0 : Number(v))

export default function Settings() {
  const live = useLive()
  const [settings, setSettings] = useState<SettingsType | null>(null)
  const [info, setInfo] = useState<SystemInfo | null>(null)
  const [notice, setNotice] = useState<{ tone: 'ok' | 'err'; text: string } | null>(null)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    api.settings().then(setSettings).catch((err) => setNotice({ tone: 'err', text: String(err.message ?? err) }))
    api.systemInfo().then(setInfo).catch(() => undefined)
  }, [])

  const update = <K extends keyof SettingsType>(key: K, value: SettingsType[K]) => {
    setSettings((prev) => (prev ? { ...prev, [key]: value } : prev))
  }

  const updateAnalytics = (key: keyof SettingsType['analytics'], value: number) => {
    setSettings((prev) => (prev ? { ...prev, analytics: { ...prev.analytics, [key]: value } } : prev))
  }

  const save = async () => {
    if (!settings) return
    setSaving(true)
    setNotice(null)
    try {
      const saved = await api.updateSettings(settings)
      setSettings(saved)
      setNotice({ tone: 'ok', text: 'Settings saved and applied to the running engine (except eBPF enable, which needs a restart).' })
    } catch (err) {
      setNotice({ tone: 'err', text: err instanceof Error ? err.message : String(err) })
    } finally {
      setSaving(false)
    }
  }

  return (
    <>
      <div className="page-header">
        <div>
          <h1>Settings &amp; System Information</h1>
          <p>Runtime tuning for sampling and analytics, plus host information and capability diagnostics.</p>
        </div>
        <div className="page-actions">
          <button className="btn primary" onClick={save} disabled={!settings || saving}>
            {saving ? <span className="spinner" /> : null} Save settings
          </button>
        </div>
      </div>

      {notice && (
        <div style={{ marginBottom: 14 }}>
          <Notice tone={notice.tone}>{notice.text}</Notice>
        </div>
      )}

      <div className="grid g2" style={{ marginBottom: 16 }}>
        <Card title="System information" subtitle={info?.hostname}>
          <div className="kv">
            <span className="k">Operating system</span>
            <span className="v">{info?.os ?? '—'}</span>
          </div>
          <div className="kv">
            <span className="k">Kernel</span>
            <span className="v mono">{info?.kernel ?? '—'}</span>
          </div>
          <div className="kv">
            <span className="k">Architecture</span>
            <span className="v mono">{info?.architecture ?? '—'}</span>
          </div>
          <div className="kv">
            <span className="k">Logical CPUs</span>
            <span className="v">{info?.logicalCores ?? '—'}</span>
          </div>
          <div className="kv">
            <span className="k">Total memory</span>
            <span className="v">{info ? formatBytes(info.totalMemory) : '—'}</span>
          </div>
          <div className="kv">
            <span className="k">Boot time</span>
            <span className="v">{info?.bootTime ? formatDateTime(info.bootTime) : '—'}</span>
          </div>
          <div className="kv">
            <span className="k">Uptime</span>
            <span className="v">{info ? formatUptime(info.uptimeSeconds) : '—'}</span>
          </div>
          <div className="kv">
            <span className="k">App / Go version</span>
            <span className="v mono">{info ? `${info.appVersion} / ${info.goVersion}` : '—'}</span>
          </div>
        </Card>

        <Card title="Capabilities & limitations" subtitle="honest runtime diagnostics">
          <div className="kv">
            <span className="k">eBPF collector</span>
            <span className="v">
              {live.ebpf?.enabled ? <Badge tone="green">active</Badge> : <Badge tone="critical">unavailable</Badge>}
            </span>
          </div>
          {live.ebpf && !live.ebpf.enabled && (
            <div className="tiny faint" style={{ margin: '4px 0 10px' }}>{live.ebpf.reason}</div>
          )}
          <div className="kv">
            <span className="k">Kernel BTF</span>
            <span className="v">{live.ebpf?.btfAvailable ? 'present' : 'missing'}</span>
          </div>
          <div className="kv">
            <span className="k">cgroups v2 controllable</span>
            <span className="v">
              {live.cgroup?.canManage ? <Badge tone="green">writable</Badge> : <Badge tone="warning">read-only</Badge>}
            </span>
          </div>
          {live.cgroup && !live.cgroup.canManage && (
            <div className="tiny faint" style={{ margin: '4px 0 10px' }}>{live.cgroup.reason}</div>
          )}
          <div className="kv">
            <span className="k">API base</span>
            <span className="v mono">{import.meta.env.VITE_API_BASE || window.location.origin}</span>
          </div>
          <div className="kv">
            <span className="k">Stream</span>
            <span className="v">{live.connected ? 'WebSocket connected' : 'reconnecting'}</span>
          </div>
          <div className="tiny faint" style={{ marginTop: 12 }}>
            Privileged features (eBPF, cgroup writes, renice of other users' processes) are enforced by the kernel. The
            backend does not attempt to bypass them and reports the exact reason.
          </div>
        </Card>
      </div>

      {settings && (
        <>
          <Card title="Sampling & storage" subtitle="applies live to the running engine" className="flat" >
            <div className="grid g4">
              <div className="field">
                <label>Sample interval (ms)</label>
                <input type="number" min={200} max={60000} value={settings.sampleIntervalMs} onChange={(e) => update('sampleIntervalMs', num(e.target.value))} />
                <span className="hint">WebSocket/UI refresh rate. Default 1000.</span>
              </div>
              <div className="field">
                <label>Persistence interval (s)</label>
                <input type="number" min={1} value={settings.persistenceIntervalSec} onChange={(e) => update('persistenceIntervalSec', num(e.target.value))} />
                <span className="hint">How often samples are written to SQLite.</span>
              </div>
              <div className="field">
                <label>History point limit</label>
                <input type="number" min={60} value={settings.historyPointLimit} onChange={(e) => update('historyPointLimit', num(e.target.value))} />
                <span className="hint">Maximum retained time-series rows.</span>
              </div>
              <div className="field">
                <label>History retention (hours)</label>
                <input type="number" min={1} value={settings.historyRetentionHours} onChange={(e) => update('historyRetentionHours', num(e.target.value))} />
                <span className="hint">Older rows are pruned automatically.</span>
              </div>
            </div>
            <div className="row" style={{ marginTop: 4 }}>
              <label className="row small faint" style={{ gap: 6 }}>
                <input type="checkbox" checked={settings.ebpfEnabled} onChange={(e) => update('ebpfEnabled', e.target.checked)} />
                eBPF enabled (requires backend restart)
              </label>
            </div>
          </Card>

          <div style={{ height: 16 }} />

          <Card title="Analytics thresholds" subtitle="rule engine configuration">
            <div className="grid g3">
              <div className="field">
                <label>Aggregate CPU threshold (%)</label>
                <input type="number" min={1} max={100} value={settings.analytics.cpuThresholdPercent} onChange={(e) => updateAnalytics('cpuThresholdPercent', num(e.target.value))} />
              </div>
              <div className="field">
                <label>Sustain samples</label>
                <input type="number" min={1} max={60} value={settings.analytics.cpuSustainSamples} onChange={(e) => updateAnalytics('cpuSustainSamples', num(e.target.value))} />
              </div>
              <div className="field">
                <label>Memory usage threshold (%)</label>
                <input type="number" min={1} max={100} value={settings.analytics.memoryThresholdPercent} onChange={(e) => updateAnalytics('memoryThresholdPercent', num(e.target.value))} />
              </div>
              <div className="field">
                <label>Process CPU threshold (% of one core)</label>
                <input type="number" min={1} max={100} value={settings.analytics.processCpuThresholdPercent} onChange={(e) => updateAnalytics('processCpuThresholdPercent', num(e.target.value))} />
              </div>
              <div className="field">
                <label>Memory growth (MB/min)</label>
                <input type="number" min={1} value={settings.analytics.memoryGrowthMbPerMin} onChange={(e) => updateAnalytics('memoryGrowthMbPerMin', num(e.target.value))} />
              </div>
              <div className="field">
                <label>Memory growth samples</label>
                <input type="number" min={2} value={settings.analytics.memoryGrowthSamples} onChange={(e) => updateAnalytics('memoryGrowthSamples', num(e.target.value))} />
              </div>
              <div className="field">
                <label>Disk read (MB/s)</label>
                <input type="number" min={1} value={settings.analytics.diskReadMbPerSec} onChange={(e) => updateAnalytics('diskReadMbPerSec', num(e.target.value))} />
              </div>
              <div className="field">
                <label>Disk write (MB/s)</label>
                <input type="number" min={1} value={settings.analytics.diskWriteMbPerSec} onChange={(e) => updateAnalytics('diskWriteMbPerSec', num(e.target.value))} />
              </div>
              <div className="field">
                <label>Network (MB/s)</label>
                <input type="number" min={1} value={settings.analytics.networkMbPerSec} onChange={(e) => updateAnalytics('networkMbPerSec', num(e.target.value))} />
              </div>
              <div className="field">
                <label>Cooldown (seconds)</label>
                <input type="number" min={0} value={settings.analytics.cooldownSeconds} onChange={(e) => updateAnalytics('cooldownSeconds', num(e.target.value))} />
              </div>
            </div>
            <button className="btn primary" onClick={save} disabled={saving}>
              {saving ? <span className="spinner" /> : null} Save settings
            </button>
          </Card>
        </>
      )}
    </>
  )
}
