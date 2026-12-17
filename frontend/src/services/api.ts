import type {
  ActionRecord,
  AnalyticsConfig,
  CgroupStats,
  CgroupStatus,
  DashboardResponse,
  EBPFStatus,
  Experiment,
  Finding,
  ProcessDetail,
  ProcessInfo,
  Settings,
  SystemEvent,
  SystemInfo,
} from '../types'

const BASE = import.meta.env.VITE_API_BASE ?? ''

export class ApiError extends Error {
  status: number
  constructor(message: string, status: number) {
    super(message)
    this.status = status
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`${BASE}${path}`, {
    headers: { 'Content-Type': 'application/json', ...(init?.headers ?? {}) },
    ...init,
  })
  if (!res.ok) {
    let message = `${res.status} ${res.statusText}`
    try {
      const body = await res.json()
      if (body?.error) message = body.error
    } catch {
      /* ignore non-JSON error body */
    }
    throw new ApiError(message, res.status)
  }
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

export const api = {
  dashboard: () => request<DashboardResponse>('/api/v1/dashboard'),
  systemInfo: () => request<SystemInfo>('/api/v1/system/info'),

  processes: (params: { sort?: string; order?: string; search?: string; limit?: number } = {}) => {
    const q = new URLSearchParams()
    if (params.sort) q.set('sort', params.sort)
    if (params.order) q.set('order', params.order)
    if (params.search) q.set('search', params.search)
    if (params.limit) q.set('limit', String(params.limit))
    return request<{ processes: ProcessInfo[]; count: number; timestamp: string }>(
      `/api/v1/processes?${q.toString()}`,
    )
  },
  processDetail: (pid: number) => request<ProcessDetail>(`/api/v1/processes/${pid}`),
  processPriority: (pid: number) => request<{ pid: number; nice: number }>(`/api/v1/processes/${pid}/priority`),
  renice: (pid: number, nice: number) =>
    request<{ pid: number; nice: number; success: boolean }>(`/api/v1/processes/${pid}/renice`, {
      method: 'POST',
      body: JSON.stringify({ nice, confirm: true }),
    }),
  signal: (pid: number, signal: string) =>
    request<{ pid: number; signal: string; success: boolean }>(`/api/v1/processes/${pid}/signal`, {
      method: 'POST',
      body: JSON.stringify({ signal, confirm: true }),
    }),

  analytics: () =>
    request<{ current: Finding[]; config: AnalyticsConfig; description: { rule: string; logic: string }[] }>(
      '/api/v1/analytics',
    ),
  analyticsHistory: (limit = 100) => request<{ findings: Finding[] }>(`/api/v1/analytics/history?limit=${limit}`),
  actions: (limit = 100) => request<{ actions: ActionRecord[] }>(`/api/v1/actions?limit=${limit}`),

  events: (limit = 200) => request<{ events: SystemEvent[]; status: EBPFStatus }>(`/api/v1/events?limit=${limit}`),
  ebpfStatus: () => request<EBPFStatus>('/api/v1/ebpf/status'),

  cgroupStatus: () => request<CgroupStatus>('/api/v1/cgroups/status'),
  createCgroup: (name: string) =>
    request<{ name: string; success: boolean }>('/api/v1/cgroups', {
      method: 'POST',
      body: JSON.stringify({ name, confirm: true }),
    }),
  setCgroupLimits: (name: string, cpuPercent: number, memoryBytes: number | null) =>
    request<{ success: boolean; stats: CgroupStats }>(`/api/v1/cgroups/${encodeURIComponent(name)}/limits`, {
      method: 'POST',
      body: JSON.stringify({ cpuPercent, memoryBytes, confirm: true }),
    }),
  addCgroupPid: (name: string, pid: number) =>
    request<{ success: boolean; stats: CgroupStats }>(`/api/v1/cgroups/${encodeURIComponent(name)}/pids`, {
      method: 'POST',
      body: JSON.stringify({ pid, confirm: true }),
    }),
  cgroupStats: (name: string) =>
    request<CgroupStats>(`/api/v1/cgroups/${encodeURIComponent(name)}/stats`),
  deleteCgroup: (name: string) =>
    request<{ success: boolean }>(`/api/v1/cgroups/${encodeURIComponent(name)}?confirm=true`, {
      method: 'DELETE',
    }),

  settings: () => request<Settings>('/api/v1/settings'),
  updateSettings: (settings: Settings) =>
    request<Settings>('/api/v1/settings', { method: 'PUT', body: JSON.stringify(settings) }),

  experiments: (limit = 50) => request<{ experiments: Experiment[] }>(`/api/v1/experiments?limit=${limit}`),
  experiment: (id: number) => request<Experiment>(`/api/v1/experiments/${id}`),
  runExperiment: (name: string, scenario: string, workload: string, durationSec: number, parameters: Record<string, unknown>) =>
    request<{ id: number; running: boolean }>('/api/v1/experiments/run', {
      method: 'POST',
      body: JSON.stringify({ name, scenario, workload, durationSec, parameters }),
    }),
  createExperiment: (name: string, scenario: string, durationSec: number, parameters: Record<string, unknown>) =>
    request<{ id: number }>('/api/v1/experiments', {
      method: 'POST',
      body: JSON.stringify({ name, scenario, durationSec, parameters }),
    }),
  finishExperiment: (id: number, notes: string) =>
    request<{ success: boolean }>(`/api/v1/experiments/${id}/finish`, {
      method: 'POST',
      body: JSON.stringify({ notes }),
    }),
  addExperimentResults: (id: number, results: { method: string; metric: string; value: number; unit: string; notes: string }[]) =>
    request<{ success: boolean }>(`/api/v1/experiments/${id}/results`, {
      method: 'POST',
      body: JSON.stringify({ results }),
    }),
  experimentCsvUrl: (id: number) => `${BASE}/api/v1/experiments/${id}/export.csv`,
}
