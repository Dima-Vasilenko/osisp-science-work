import { NavLink, Outlet } from 'react-router-dom'
import { useLive } from '../hooks/useLive'
import { formatTime } from '../utils/format'
import {
  IconActivity,
  IconAnalytics,
  IconDashboard,
  IconEvents,
  IconActivity as IconResearch,
  IconProcesses,
  IconResources,
  IconSettings,
} from './icons'

const nav = [
  { to: '/', label: 'Dashboard', icon: IconDashboard, end: true },
  { to: '/processes', label: 'Processes', icon: IconProcesses },
  { to: '/analytics', label: 'Analytics', icon: IconAnalytics },
  { to: '/resources', label: 'Resource Control', icon: IconResources },
  { to: '/events', label: 'System Events', icon: IconEvents },
  { to: '/experiments', label: 'Experiments', icon: IconResearch },
  { to: '/settings', label: 'Settings & Info', icon: IconSettings },
]

export default function Layout() {
  const live = useLive()
  const ebpfTone = live.ebpf?.enabled ? 'ok' : live.ebpf?.available ? 'warn' : 'bad'
  const cgroupTone = live.cgroup?.canManage ? 'ok' : 'warn'

  return (
    <div className="app">
      <aside className="sidebar">
        <div className="brand">
          <div className="brand-mark">LR</div>
          <div>
            <div className="brand-name">Resource Monitor</div>
            <div className="brand-sub">Linux · Research v0.1</div>
          </div>
        </div>
        <nav className="nav">
          <div className="nav-section">Monitoring</div>
          {nav.slice(0, 3).map((n) => (
            <NavLink key={n.to} to={n.to} end={n.end} className={({ isActive }) => `nav-link ${isActive ? 'active' : ''}`}>
              <n.icon />
              <span>{n.label}</span>
            </NavLink>
          ))}
          <div className="nav-section">Control & Research</div>
          {nav.slice(3).map((n) => (
            <NavLink key={n.to} to={n.to} className={({ isActive }) => `nav-link ${isActive ? 'active' : ''}`}>
              <n.icon />
              <span>{n.label}</span>
            </NavLink>
          ))}
        </nav>
        <div className="sidebar-footer">
          <div className="conn">
            <span className={`dot ${live.connected ? 'ok' : 'bad'}`} />
            <span>{live.connected ? 'WebSocket connected' : 'Reconnecting…'}</span>
          </div>
          <div className="conn">
            <span className={`dot ${ebpfTone}`} />
            <span className="foot-note">eBPF {live.ebpf?.enabled ? 'active' : 'unavailable'}</span>
          </div>
          <div className="conn">
            <span className={`dot ${cgroupTone}`} />
            <span className="foot-note">cgroups {live.cgroup?.canManage ? 'writable' : 'read-only'}</span>
          </div>
        </div>
      </aside>
      <div className="main">
        <header className="topbar">
          <div className="topbar-title">
            <IconActivity style={{ verticalAlign: '-3px', marginRight: 7 }} />
            Live system telemetry
          </div>
          <div className="topbar-right">
            <span>
              processes: <span className="mono">{live.processCount}</span>
            </span>
            <span>
              CPU: <span className="mono">{live.snapshot ? live.snapshot.cpu.usagePercent.toFixed(1) : '—'}%</span>
            </span>
            <span>
              last update: <span className="mono">{live.lastUpdate ? formatTime(live.lastUpdate) : '—'}</span>
            </span>
          </div>
        </header>
        <main className="content">
          <Outlet />
        </main>
      </div>
    </div>
  )
}
