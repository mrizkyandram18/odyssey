import type {
  ApiError,
  Explorer,
  TaskView,
  TodayTasksResponse,
  MonthlyTasksSummaryResponse,
  BatchDuplicateResponse,
  SubmitTaskResponse,
  RewardCatalogItem,
  ClaimView,
  PendingSubmissionView,
  RedemptionConfig,
  MemberView,
  CreateMemberInput,
  UpdateMemberInput,
  PaginatedResponse,
  TicketStatus,
  ClaimTicketResponse,
  OpenRewardResponse,
  CollectionItem,
  CosmeticCatalogItem,
} from '../types'
import { getSession, isSessionExpired } from './session'

// Same-origin by default (Vercel serverless + Vite dev proxy). Override with
// VITE_API_BASE_URL only when the UI must target a remote API explicitly.
const API_BASE = (import.meta.env.VITE_API_BASE_URL as string | undefined) || ''

export class ApiClient {
  private baseURL: string
  private csrfToken: string | null = null

  constructor(baseURL: string = API_BASE) {
    this.baseURL = baseURL
  }

  async get<T>(path: string): Promise<T> {
    return this.request<T>(path, { method: 'GET' })
  }

  async post<T>(path: string, body: unknown): Promise<T> {
    return this.request<T>(path, {
      method: 'POST',
      body: JSON.stringify(body),
    })
  }

  async patch<T>(path: string, body: unknown): Promise<T> {
    return this.request<T>(path, {
      method: 'PATCH',
      body: JSON.stringify(body),
    })
  }

  async delete<T>(path: string, body?: unknown): Promise<T> {
    return this.request<T>(path, {
      method: 'DELETE',
      body: body ? JSON.stringify(body) : undefined,
    })
  }

  private async ensureCsrfToken(): Promise<string | null> {
    if (this.csrfToken && this.csrfToken.length >= 32) {
      return this.csrfToken
    }
    try {
      const resp = await fetch(this.baseURL + '/api/csrf', {
        method: 'GET',
        credentials: 'include',
      })
      if (!resp.ok) return null
      const data = (await resp.json()) as { csrf_token?: string }
      if (data.csrf_token && data.csrf_token.length >= 32) {
        this.csrfToken = data.csrf_token
        return this.csrfToken
      }
    } catch {
      // Best-effort
    }
    return this.csrfToken
  }

  async request<T>(path: string, options: RequestInit = {}): Promise<T> {
    const session = getSession()
    const isAuthenticated = session !== null && !isSessionExpired(session)
    const headers: Record<string, string> = {
      'Content-Type': 'application/json',
      'Cache-Control': 'no-store',
      Pragma: 'no-cache',
    }

    if (isAuthenticated && session) {
      headers.Authorization = `Bearer ${session.token}`
      headers['X-User-Session'] = session.token
    }

    const method = (options.method || 'GET').toUpperCase()
    if (method !== 'GET' && method !== 'HEAD' && method !== 'OPTIONS') {
      if (path.startsWith('/api/push')) {
        const csrf = await this.ensureCsrfToken()
        if (csrf) {
          headers['X-CSRF-Token'] = csrf
        }
      }
    }

    const existingHeaders = (options.headers as Record<string, string> | undefined) ?? {}
    const mergedHeaders = { ...headers, ...existingHeaders }

    const resp = await fetch(this.baseURL + path, {
      ...options,
      credentials: 'include',
      headers: mergedHeaders,
    })

    if (!resp.ok) {
      let err: ApiError
      try {
        err = await resp.json()
      } catch {
        err = { error: resp.statusText }
      }
      throw new Error(err.error || 'request failed')
    }

    if (resp.status === 204) {
      return null as T
    }

    // Guard against empty body (e.g. Supabase PATCH without Prefer: return=representation)
    const text = await resp.text()
    if (!text || text.trim() === '' || text.trim() === '[]' || text.trim() === 'null') {
      return null as T
    }
    return JSON.parse(text) as T
  }
}

export const apiClient = new ApiClient()

export const crewsApi = {
  members: () => apiClient.get<Explorer[]>('/api/families/members').then(d => d || []),
}

export interface PushSubscribePayload {
  endpoint: string
  keys: {
    p256dh: string
    auth: string
  }
}

export const pushApi = {
  subscribe: (payload: PushSubscribePayload) => apiClient.post<{ status: string }>('/api/push', payload),
  unsubscribe: (endpoint?: string) => apiClient.delete<{ status: string }>('/api/push' + (endpoint ? '?endpoint=' + encodeURIComponent(endpoint) : ''), endpoint ? { endpoint } : undefined),
}

export const profileApi = {
  changePasswordFull: (data: { current_password?: string; new_password: string; confirm_password?: string }) =>
    apiClient.post<{ status: string; message: string }>('/api/me/change-password', data),
}

export const tasksApi = {
  getToday: () => apiClient.get<TodayTasksResponse>('/api/tasks/today'),
  setEndorsementConsent: (consent: 'OPTED_IN' | 'OPTED_OUT') =>
    apiClient.post<{ endorsement_consent: 'OPTED_IN' | 'OPTED_OUT'; endorsement_consent_updated_at?: string }>(
      '/api/tasks/endorsement-consent',
      { consent }
    ),
  submit: (taskId: number, data: { submission_type?: string; answers?: Record<string, any>; payload?: Record<string, any> }) =>
    apiClient.post<SubmitTaskResponse>(`/api/tasks/${taskId}/submit`, data),
  defer: (taskId: number) =>
    apiClient.post<{ success: boolean; task_id: number; active_date: string; deferred_from_date: string; step_order: number; deferred_at: string }>(
      `/api/tasks/${taskId}/defer`,
      {}
    ),
}

export const rewardsApi = {
  status: () => apiClient.get<TicketStatus>('/api/rewards'),
  claimTicket: () => apiClient.post<ClaimTicketResponse>('/api/rewards/claim', {}),
  openReward: () => apiClient.post<OpenRewardResponse>('/api/rewards/open', {}),
  collection: () => apiClient.get<{ items: CollectionItem[] }>('/api/rewards/collection'),
  equip: (cosmetic_id: string) => apiClient.post<{ status: string }>('/api/rewards/equip', { cosmetic_id }),
}

export const shopApi = {
  getConfig: () => apiClient.get<RedemptionConfig>('/api/shop/config'),
  getCatalog: () => apiClient.get<RewardCatalogItem[]>('/api/shop/items'),
  redeem: (data: { reward_id?: number; coins: number; target_type: string; target_value: string }) =>
    apiClient.post<{ success: boolean; claim_id: number; new_balance: number }>('/api/shop/redeem', data),
  getMyClaims: () => apiClient.get<ClaimView[]>('/api/shop/claims'),
}

export const adminMembersApi = {
  getMembers: (params?: { page?: number; limit?: number; year?: number; month?: number }) => {
    const q = new URLSearchParams()
    if (params?.page) q.append('page', String(params.page))
    if (params?.limit) q.append('limit', String(params.limit))
    if (params?.year) q.append('year', String(params.year))
    if (params?.month) q.append('month', String(params.month))
    const qs = q.toString()
    return apiClient.get<PaginatedResponse<MemberView>>(`/api/admin/members${qs ? '?' + qs : ''}`)
  },
  createMember: (data: CreateMemberInput) => apiClient.post<MemberView>('/api/admin/members', data),
  updateMember: (uid: string, patch: UpdateMemberInput) => apiClient.patch<MemberView>(`/api/admin/members/${uid}`, patch),
  resetPassword: (uid: string) => apiClient.post<{ temporary_password: string }>(`/api/admin/members/${uid}/reset-password`, {}),
  blockMember: (uid: string, reason?: string) => apiClient.post<{ success: boolean; uid: string; is_active: boolean; already_blocked?: boolean }>(`/api/admin/members/${uid}/block`, reason ? { reason } : {}),
  unblockMember: (uid: string) => apiClient.post<{ success: boolean; uid: string; is_active: boolean }>(`/api/admin/members/${uid}/unblock`, {}),
  deleteMember: (uid: string, reason?: string) => apiClient.delete<{ success: boolean; uid: string; is_active: boolean; deleted?: boolean; already_deleted?: boolean }>(`/api/admin/members/${uid}`, reason ? { reason } : undefined),
}

export const adminTasksApi = {
  getConfig: () => apiClient.get<RedemptionConfig>('/api/admin/config'),
  updateConfig: (data: {
    start_day?: number
    end_day?: number
    payout_day?: number
    earning_period_days?: number
    conversion_rate?: number
    payout_target_rupiah?: number
    payout_target_coins?: number
    max_payout_coins?: number
    timezone?: string
    auto_block_inactivity_days?: number
    default_monthly_coin_target?: number
    default_monthly_earning_cap?: number
    max_monthly_earning_cap_ceiling?: number
    level_cap_bonus?: Record<string, number>
    announcement_enabled?: boolean
    announcement_title?: string
    announcement_body?: string
    announcement_audience?: string
    announcement_start_at?: string
    announcement_end_at?: string
    announcement_priority?: string
  }) => apiClient.post<RedemptionConfig>('/api/admin/config', data),
  getTasks: (date?: string) => apiClient.get<TaskView[]>(`/api/admin/tasks${date ? '?date=' + date : ''}`),
  getMonthSummary: (month: string) =>
    apiClient.get<MonthlyTasksSummaryResponse>(`/api/admin/tasks?month=${encodeURIComponent(month)}&summary=true`),
  createTask: (data: any) => apiClient.post<TaskView>('/api/admin/tasks', data),
  updateTask: (id: number, patch: any) => apiClient.patch<any>(`/api/admin/tasks/${id}`, patch),
  duplicateTask: (id: number) => apiClient.post<TaskView>(`/api/admin/tasks/${id}/duplicate`, {}),
  duplicateTaskToDates: (
    id: number,
    payload: {
      target_dates: string[]
      idempotency_key: string
      keep_title?: boolean
      skip_non_empty_dates?: boolean
    }
  ) => apiClient.post<BatchDuplicateResponse>(`/api/admin/tasks/${id}/duplicate`, payload),
  deleteTask: (id: number) => apiClient.delete<{ status: string }>(`/api/admin/tasks/${id}`),
  notifyTask: (id: number) =>
    apiClient.post<{ success: boolean; sent_count: number; target_scope: string }>(`/api/admin/tasks/${id}/notify`, {}),
  reorderTasks: (taskIds: (number | string)[]) => apiClient.patch<TaskView[]>(`/api/admin/tasks/reorder`, { taskIds }),
  getSubmissions: (params?: string | { status?: string; page?: number; limit?: number }) => {
    const q = new URLSearchParams()
    if (typeof params === 'string') {
      if (params) q.append('status', params)
    } else if (params) {
      if (params.status) q.append('status', params.status)
      if (params.page) q.append('page', String(params.page))
      if (params.limit) q.append('limit', String(params.limit))
    }
    const qs = q.toString()
    return apiClient.get<PaginatedResponse<PendingSubmissionView>>(`/api/admin/submissions${qs ? '?' + qs : ''}`)
  },
  getPendingSubmissions: (params?: string | { status?: string; page?: number; limit?: number }) => {
    const q = new URLSearchParams()
    if (typeof params === 'string') {
      if (params) q.append('status', params)
    } else if (params) {
      if (params.status) q.append('status', params.status)
      if (params.page) q.append('page', String(params.page))
      if (params.limit) q.append('limit', String(params.limit))
    }
    const qs = q.toString()
    return apiClient.get<PaginatedResponse<PendingSubmissionView>>(`/api/admin/submissions${qs ? '?' + qs : ''}`)
  },
  verifySubmission: (id: number, status: 'APPROVED' | 'REJECTED', notes?: string, penaltyCoins?: number) =>
    apiClient.post<{ success: boolean; status: string; coins_earned?: number; coins_deducted?: number }>(
      `/api/admin/submissions/${id}/verify`,
      { status, notes, penalty_coins: penaltyCoins }
    ),
  editSubmission: (id: number, payload: Record<string, any>, notes?: string) =>
    apiClient.patch<{ success: boolean; submission_id: number; status: string; payload: Record<string, any> }>(
      `/api/admin/submissions/${id}`,
      { payload, notes }
    ),
  getClaims: (params?: string | { status?: string; page?: number; limit?: number }) => {
    const q = new URLSearchParams()
    if (typeof params === 'string') {
      if (params) q.append('status', params)
    } else if (params) {
      if (params.status) q.append('status', params.status)
      if (params.page) q.append('page', String(params.page))
      if (params.limit) q.append('limit', String(params.limit))
    }
    const qs = q.toString()
    return apiClient.get<PaginatedResponse<ClaimView>>(`/api/admin/claims${qs ? '?' + qs : ''}`)
  },
  processClaim: (id: number, status: 'APPROVED' | 'REJECTED', notes?: string) =>
    apiClient.post<{ success: boolean; status: string }>(`/api/admin/claims/${id}/process`, { status, notes }),
}

export const adminCosmeticsApi = {
  getCosmetics: () => apiClient.get<{ items: CosmeticCatalogItem[] }>('/api/admin/cosmetics'),
  createCosmetic: (payload: {
    id: string
    name?: string
    slot: 'frame' | 'effect'
    asset: string
    tier?: number
    is_active?: boolean
  }) => apiClient.post<CosmeticCatalogItem>('/api/admin/cosmetics', payload),
  updateCosmetic: (
    id: string,
    patch: Partial<{ name: string; slot: 'frame' | 'effect'; asset: string; tier: number; is_active: boolean }>
  ) => apiClient.patch<{ status: string }>(`/api/admin/cosmetics/${id}`, patch),
}
