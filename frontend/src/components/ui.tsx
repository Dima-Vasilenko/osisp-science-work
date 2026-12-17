import type { ReactNode } from 'react'
import { levelClass } from '../utils/format'

export function Card({
  title,
  subtitle,
  right,
  children,
  className = '',
}: {
  title?: ReactNode
  subtitle?: ReactNode
  right?: ReactNode
  children: ReactNode
  className?: string
}) {
  return (
    <section className={`card ${className}`}>
      {(title || right) && (
        <div className="card-head">
          <div>
            {title && <div className="card-title">{title}</div>}
            {subtitle && <div className="card-sub">{subtitle}</div>}
          </div>
          {right && <div className="spacer" />}
          {right}
        </div>
      )}
      {children}
    </section>
  )
}

export function Gauge({
  value,
  label,
  sub,
  size = 150,
}: {
  value: number
  label: string
  sub?: string
  size?: number
}) {
  const clamped = Math.max(0, Math.min(100, value || 0))
  const stroke = 11
  const r = (size - stroke) / 2
  const c = 2 * Math.PI * r
  const offset = c - (clamped / 100) * c
  const color = clamped >= 90 ? '#ef4444' : clamped >= 75 ? '#eab308' : '#3b82f6'
  return (
    <div className="gauge" style={{ width: size, height: size }}>
      <svg width={size} height={size}>
        <circle cx={size / 2} cy={size / 2} r={r} stroke="#1a2532" strokeWidth={stroke} fill="none" />
        <circle
          cx={size / 2}
          cy={size / 2}
          r={r}
          stroke={color}
          strokeWidth={stroke}
          fill="none"
          strokeDasharray={c}
          strokeDashoffset={offset}
          strokeLinecap="round"
          style={{ transition: 'stroke-dashoffset 0.4s ease, stroke 0.4s ease' }}
        />
      </svg>
      <div className="gauge-center">
        <div>
          <div className="gauge-value" style={{ color }}>
            {clamped.toFixed(1)}%
          </div>
          <div className="gauge-name">{label}</div>
          {sub && <div className="tiny faint" style={{ marginTop: 3 }}>{sub}</div>}
        </div>
      </div>
    </div>
  )
}

export function ProgressBar({
  value,
  label,
  right,
  showLevel = true,
}: {
  value: number
  label?: ReactNode
  right?: ReactNode
  showLevel?: boolean
}) {
  const v = Math.max(0, Math.min(100, value || 0))
  return (
    <div className="bar-row">
      {(label || right) && (
        <div className="bar-label">
          <span>{label}</span>
          <span className="mono">{right}</span>
        </div>
      )}
      <div className="bar">
        <div className={`fill ${showLevel ? levelClass(v) : ''}`} style={{ width: `${v}%` }} />
      </div>
    </div>
  )
}

export function Badge({ children, tone = 'neutral' }: { children: ReactNode; tone?: string }) {
  return <span className={`badge ${tone}`}>{children}</span>
}

export function Notice({ tone = 'info', children }: { tone?: 'info' | 'warn' | 'err' | 'ok'; children: ReactNode }) {
  const cls = tone === 'warn' ? 'warn' : tone === 'err' ? 'err' : tone === 'ok' ? 'ok' : ''
  return <div className={`notice ${cls}`}>{children}</div>
}

export function ConfirmDialog({
  open,
  title,
  body,
  confirmLabel = 'Confirm',
  danger = false,
  busy = false,
  onCancel,
  onConfirm,
}: {
  open: boolean
  title: string
  body: ReactNode
  confirmLabel?: string
  danger?: boolean
  busy?: boolean
  onCancel: () => void
  onConfirm: () => void
}) {
  if (!open) return null
  return (
    <div className="modal-backdrop" onClick={() => !busy && onCancel()}>
      <div className="modal" onClick={(e) => e.stopPropagation()}>
        <h3>{title}</h3>
        <div className="modal-body">{body}</div>
        <div className="modal-actions">
          <button className="btn ghost" onClick={onCancel} disabled={busy}>
            Cancel
          </button>
          <button className={`btn ${danger ? 'danger' : 'primary'}`} onClick={onConfirm} disabled={busy}>
            {busy ? <span className="spinner" /> : null}
            {confirmLabel}
          </button>
        </div>
      </div>
    </div>
  )
}

export function LoadingBlock({ label = 'Loading…' }: { label?: string }) {
  return (
    <div className="empty">
      <span className="spinner" /> <span style={{ marginLeft: 8 }}>{label}</span>
    </div>
  )
}

export function ErrorBlock({ message }: { message: string }) {
  return <Notice tone="err">{message}</Notice>
}
