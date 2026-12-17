import { createContext, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { api } from '../services/api'
import type {
  CgroupStatus,
  EBPFStatus,
  Finding,
  ProcessInfo,
  SnapshotUpdate,
  SystemEvent,
  SystemSnapshot,
} from '../types'

export interface ChartPoint {
  ts: number
  cpu: number
  mem: number
  diskRead: number
  diskWrite: number
  netRx: number
  netTx: number
}

interface LiveState {
  connected: boolean
  error: string | null
  snapshot: SystemSnapshot | null
  topProcesses: ProcessInfo[]
  processCount: number
  findings: Finding[]
  events: SystemEvent[]
  ebpf: EBPFStatus | null
  cgroup: CgroupStatus | null
  history: ChartPoint[]
  lastUpdate: number | null
}

const initialState: LiveState = {
  connected: false,
  error: null,
  snapshot: null,
  topProcesses: [],
  processCount: 0,
  findings: [],
  events: [],
  ebpf: null,
  cgroup: null,
  history: [],
  lastUpdate: null,
}

const MAX_HISTORY = 300
const MAX_EVENTS = 300

function snapshotToPoint(snap: SystemSnapshot): ChartPoint {
  const ios = snap.disk?.ios ?? []
  const diskRead = ios.reduce((a, d) => a + d.readBytesPerSec, 0)
  const diskWrite = ios.reduce((a, d) => a + d.writeBytesPerSec, 0)
  return {
    ts: Date.parse(snap.timestamp),
    cpu: snap.cpu.usagePercent,
    mem: snap.memory.usagePercent,
    diskRead,
    diskWrite,
    netRx: snap.network.totalRxBytesPerSec,
    netTx: snap.network.totalTxBytesPerSec,
  }
}

const LiveContext = createContext<LiveState>(initialState)

export function LiveProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<LiveState>(initialState)
  const wsRef = useRef<WebSocket | null>(null)
  const reconnectRef = useRef<number>(0)
  const closedRef = useRef(false)

  useEffect(() => {
    let cancelled = false

    api
      .dashboard()
      .then((d) => {
        if (cancelled) return
        setState((prev) => ({
          ...prev,
          snapshot: d.snapshot,
          topProcesses: d.topProcesses ?? [],
          processCount: d.processCount,
          findings: d.findings ?? [],
          ebpf: d.ebpf,
          cgroup: d.cgroup,
          history: (d.history ?? []).map((p) => ({
            ts: Date.parse(p.timestamp),
            cpu: p.cpu,
            mem: p.mem,
            diskRead: p.diskRead,
            diskWrite: p.diskWrite,
            netRx: p.netRx,
            netTx: p.netTx,
          })),
          lastUpdate: Date.now(),
        }))
      })
      .catch((err) => setState((prev) => ({ ...prev, error: String(err?.message ?? err) })))

    const connect = () => {
      if (cancelled) return
      const proto = window.location.protocol === 'https:' ? 'wss' : 'ws'
      const url = import.meta.env.VITE_WS_URL ?? `${proto}://${window.location.host}/ws`
      const ws = new WebSocket(url)
      wsRef.current = ws

      ws.onopen = () => {
        reconnectRef.current = 0
        setState((prev) => ({ ...prev, connected: true, error: null }))
      }
      ws.onclose = () => {
        setState((prev) => ({ ...prev, connected: false }))
        if (closedRef.current) return
        reconnectRef.current = Math.min(reconnectRef.current + 1, 6)
        const delay = 500 * 2 ** reconnectRef.current
        window.setTimeout(connect, Math.min(delay, 10000))
      }
      ws.onerror = () => {
        setState((prev) => ({ ...prev, connected: false }))
      }
      ws.onmessage = (ev) => {
        try {
          const msg = JSON.parse(ev.data) as { type: string; data: unknown }
          if (msg.type === 'snapshot') {
            const update = msg.data as SnapshotUpdate
            const point = snapshotToPoint(update.snapshot)
            setState((prev) => {
              const history = [...prev.history, point]
              if (history.length > MAX_HISTORY) history.splice(0, history.length - MAX_HISTORY)
              return {
                ...prev,
                snapshot: update.snapshot,
                topProcesses: update.topProcesses ?? [],
                processCount: update.processCount,
                findings: update.findings ?? [],
                ebpf: update.ebpf ?? prev.ebpf,
                cgroup: update.cgroup ?? prev.cgroup,
                history,
                lastUpdate: Date.now(),
                error: null,
              }
            })
          } else if (msg.type === 'event') {
            const evt = msg.data as SystemEvent
            setState((prev) => {
              const events = [evt, ...prev.events]
              if (events.length > MAX_EVENTS) events.length = MAX_EVENTS
              return { ...prev, events }
            })
          }
        } catch {
          /* ignore malformed message */
        }
      }
    }

    connect()

    return () => {
      cancelled = true
      closedRef.current = true
      wsRef.current?.close()
    }
  }, [])

  const value = useMemo(() => state, [state])
  return <LiveContext.Provider value={value}>{children}</LiveContext.Provider>
}

export function useLive(): LiveState {
  return useContext(LiveContext)
}
