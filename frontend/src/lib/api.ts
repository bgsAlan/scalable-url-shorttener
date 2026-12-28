import type { LoginPayload, RegisterPayload } from '../components/AuthForm.vue'

export type UserRole = 'guest' | 'user' | 'admin'
export type AccountRole = 'user' | 'admin'

export interface User {
    id: string
    firstName: string
    lastName: string
    email: string
    username: string
    role: AccountRole
    createdAt: string
    updatedAt: string
}

export interface RoleDefinition {
    role: UserRole
    label: string
    description: string
    permissions: string[]
}

export interface AccessOverviewResponse {
    authenticated: boolean
    role: UserRole
    label: string
    permissions: string[]
    user?: User
    roles: RoleDefinition[]
}

export interface UserSummary {
    total: number
    admins: number
    users: number
}

export interface ListUsersResponse {
    users: User[]
    summary: UserSummary
}

export interface UpdateRoleResponse {
    message: string
    user: User
}

export interface AuthResponse {
    message: string
    token: string
    user: User
}

export interface UpdateProfilePayload {
    firstName: string
    lastName: string
    email: string
    username: string
}

export interface UpdateProfileResponse {
    message: string
    user: User
}

export interface ChangePasswordPayload {
    currentPassword: string
    newPassword: string
    confirmed: string
}

export interface DeleteAccountPayload {
    password: string
}

interface ApiErrorBody {
    error?: string
    fields?: Record<string, string>
    field?: string
    collision?: boolean
    reason?: string
    suggestions?: string[]
    retryLog?: string[]
    guestQuota?: GuestQuota
}

export class ApiError extends Error {
    status: number
    fields?: Record<string, string>
    field?: string
    collision?: boolean
    reason?: string
    suggestions?: string[]
    retryLog?: string[]
    guestQuota?: GuestQuota

    constructor(
        status: number,
        message: string,
        extras?: Omit<ApiErrorBody, 'error'>,
    ) {
        super(message)
        this.name = 'ApiError'
        this.status = status
        this.fields = extras?.fields
        this.field = extras?.field
        this.collision = extras?.collision
        this.reason = extras?.reason
        this.suggestions = extras?.suggestions
        this.retryLog = extras?.retryLog
        this.guestQuota = extras?.guestQuota
    }
}

const API_BASE_URL = (import.meta.env.VITE_API_URL ?? '').replace(/\/+$/, '')

async function request<T>(path: string, init?: RequestInit): Promise<T> {
    const response = await fetch(`${API_BASE_URL}${path}`, {
        ...init,
        credentials: 'include',
        headers: {
            'Content-Type': 'application/json',
            ...init?.headers,
        },
    })

    const data = (await response.json().catch(() => ({}))) as T & ApiErrorBody

    if (!response.ok) {
        throw new ApiError(
            response.status,
            data.error ?? 'Terjadi kesalahan saat menghubungi server.',
            {
                fields: data.fields,
                field: data.field,
                collision: data.collision,
                reason: data.reason,
                suggestions: data.suggestions,
                retryLog: data.retryLog,
                guestQuota: data.guestQuota,
            },
        )
    }

    return data
}

export function loginApi(payload: LoginPayload): Promise<AuthResponse> {
    return request<AuthResponse>('/api/auth/login', {
        method: 'POST',
        body: JSON.stringify(payload),
    })
}

export function registerApi(payload: RegisterPayload): Promise<AuthResponse> {
    return request<AuthResponse>('/api/auth/register', {
        method: 'POST',
        body: JSON.stringify(payload),
    })
}

export function meApi(): Promise<{ user: User }> {
    return request<{ user: User }>('/api/auth/me')
}

export function logoutApi(): Promise<{ message: string }> {
    return request<{ message: string }>('/api/auth/logout', {
        method: 'POST',
    })
}

export function getProfileApi(): Promise<{ user: User }> {
    return request<{ user: User }>('/api/profile')
}

export function updateProfileApi(
    payload: UpdateProfilePayload,
): Promise<UpdateProfileResponse> {
    return request<UpdateProfileResponse>('/api/profile', {
        method: 'PUT',
        body: JSON.stringify(payload),
    })
}

export function changePasswordApi(
    payload: ChangePasswordPayload,
): Promise<{ message: string }> {
    return request<{ message: string }>('/api/profile/password', {
        method: 'PUT',
        body: JSON.stringify(payload),
    })
}

export function deleteAccountApi(
    payload: DeleteAccountPayload,
): Promise<{ message: string }> {
    return request<{ message: string }>('/api/profile', {
        method: 'DELETE',
        body: JSON.stringify(payload),
    })
}

export function getAccessOverviewApi(): Promise<AccessOverviewResponse> {
    return request<AccessOverviewResponse>('/api/access/me')
}

export function listUsersApi(params?: {
    search?: string
    role?: '' | AccountRole
}): Promise<ListUsersResponse> {
    const query = new URLSearchParams()
    if (params?.search?.trim()) {
        query.set('search', params.search.trim())
    }
    if (params?.role) {
        query.set('role', params.role)
    }
    const suffix = query.toString() ? `?${query.toString()}` : ''
    return request<ListUsersResponse>(`/api/admin/users${suffix}`)
}

export function updateUserRoleApi(
    userId: string,
    role: AccountRole,
): Promise<UpdateRoleResponse> {
    return request<UpdateRoleResponse>(
        `/api/admin/users/${encodeURIComponent(userId)}/role`,
        {
            method: 'PUT',
            body: JSON.stringify({ role }),
        },
    )
}

export function deleteUserApi(userId: string): Promise<{ message: string }> {
    return request<{ message: string }>(
        `/api/admin/users/${encodeURIComponent(userId)}`,
        {
            method: 'DELETE',
        },
    )
}

export type ShortCodeMode = 'auto' | 'custom'
export type RedirectCode = 301 | 302 | 307
export type LinkStatus =
    | 'active'
    | 'redirect'
    | 'broken'
    | 'timeout'
    | 'unreachable'
    | 'unsafe'

export type LinkStateFilter =
    | ''
    | 'active'
    | 'inactive'
    | 'expired'
    | 'protected'
    | 'public'
export type LinkHealthFilter = '' | LinkStatus | 'unchecked'
export type LinkSortBy =
    | 'created_at'
    | 'updated_at'
    | 'clicks'
    | 'code'
    | 'expires_at'
    | 'last_accessed_at'
export type LinkSortDir = 'asc' | 'desc'

export interface LinkOwner {
    id: string
    username: string
    email: string
    fullName: string
}

export interface PaginationMeta {
    page: number
    pageSize: number
    totalItems: number
    totalPages: number
    hasNext: boolean
    hasPrev: boolean
}

export interface SortMeta {
    by: LinkSortBy
    dir: LinkSortDir
}

export interface ShortUrlItem {
    id: string
    userId?: string
    owner?: LinkOwner
    code: string
    originalUrl: string
    normalizedUrl: string
    mode: ShortCodeMode
    collisionRetries: number
    clicks: number
    lastLinkStatus?: LinkStatus
    lastHttpStatus?: number
    lastCheckedAt?: string
    lastStatusError?: string
    lastResponseTimeMs?: number
    expiresAt?: string
    isExpired?: boolean
    isActive?: boolean
    hasPassword?: boolean
    redirectCode?: RedirectCode
    lastAccessedAt?: string
    createdAt: string
    updatedAt: string
}

export interface ShortUrlSummary {
    total: number
    active?: number
    inactive?: number
    expired?: number
    protected?: number
    auto: number
    custom: number
    clicks: number
    filtered?: number
}

export interface CreateShortUrlApiPayload {
    originalUrl: string
    mode: ShortCodeMode
    customAlias?: string
    codeLength?: number
    preferredCode?: string
    simulateCollisions?: boolean
    expiresAt?: string | null
    password?: string
    redirectCode?: RedirectCode
}

export interface UpdateExpirationResponse {
    message: string
    url: ShortUrlItem
}

export interface UpdatePasswordResponse {
    message: string
    url: ShortUrlItem
}

export interface UpdateRedirectCodeResponse {
    message: string
    url: ShortUrlItem
}

export interface UpdateShortUrlPayload {
    originalUrl?: string
    customAlias?: string
    expiresAt?: string | null
    password?: string | null
    redirectCode?: RedirectCode
}

export interface UpdateShortUrlResponse {
    message: string
    url: ShortUrlItem
}

export interface SetLinkActiveResponse {
    message: string
    url: ShortUrlItem
}

export interface UnlockShortUrlApiResponse {
    code: string
    originalUrl: string
    normalizedUrl: string
    destinationHost: string
    clicks: number
    redirectPath: string
}

export interface GuestQuota {
    limited: boolean
    limit: number
    used: number
    remaining: number
}

export interface CreateShortUrlApiResponse {
    message: string
    url: ShortUrlItem
    retryLog?: string[]
    guestQuota?: GuestQuota
}

export interface AliasCheckApiResponse {
    alias: string
    available: boolean
    status: 'empty' | 'valid' | 'invalid' | 'reserved' | 'taken'
    error?: string
    suggestions?: string[]
}

export interface GenerateCodeApiResponse {
    code: string
    length: number
}

export interface ListShortUrlsApiResponse {
    urls: ShortUrlItem[]
    summary: ShortUrlSummary
    pagination?: PaginationMeta
    sort?: SortMeta
}

export interface LinkDetailApiResponse {
    url: ShortUrlItem
}

export function createShortUrlApi(
    payload: CreateShortUrlApiPayload,
): Promise<CreateShortUrlApiResponse> {
    return request<CreateShortUrlApiResponse>('/api/urls', {
        method: 'POST',
        body: JSON.stringify(payload),
    })
}

export function checkShortAliasApi(
    alias: string,
): Promise<AliasCheckApiResponse> {
    const query = new URLSearchParams({ alias })
    return request<AliasCheckApiResponse>(`/api/urls/check?${query.toString()}`)
}

export function generateShortCodeApi(
    length: number,
): Promise<GenerateCodeApiResponse> {
    const query = new URLSearchParams({ length: String(length) })
    return request<GenerateCodeApiResponse>(`/api/urls/generate?${query.toString()}`)
}

export interface ListShortUrlsParams {
    search?: string
    mode?: '' | ShortCodeMode
    scope?: '' | 'all'
    status?: LinkStateFilter
    linkStatus?: LinkHealthFilter
    redirectCode?: '' | RedirectCode
    sortBy?: LinkSortBy
    sortDir?: LinkSortDir
    page?: number
    pageSize?: number
}

export function listShortUrlsApi(
    params?: ListShortUrlsParams,
): Promise<ListShortUrlsApiResponse> {
    const query = new URLSearchParams()
    if (params?.search?.trim()) {
        query.set('search', params.search.trim())
    }
    if (params?.mode) {
        query.set('mode', params.mode)
    }
    if (params?.scope === 'all') {
        query.set('scope', 'all')
    }
    if (params?.status) {
        query.set('status', params.status)
    }
    if (params?.linkStatus) {
        query.set('linkStatus', params.linkStatus)
    }
    if (params?.redirectCode) {
        query.set('redirectCode', String(params.redirectCode))
    }
    if (params?.sortBy) {
        query.set('sortBy', params.sortBy)
    }
    if (params?.sortDir) {
        query.set('sortDir', params.sortDir)
    }
    if (params?.page && params.page >= 1) {
        query.set('page', String(params.page))
    }
    if (params?.pageSize && params.pageSize >= 1) {
        query.set('pageSize', String(params.pageSize))
    }
    const suffix = query.toString() ? `?${query.toString()}` : ''
    return request<ListShortUrlsApiResponse>(`/api/urls${suffix}`)
}

export function getShortUrlDetailApi(id: string): Promise<LinkDetailApiResponse> {
    return request<LinkDetailApiResponse>(`/api/urls/${encodeURIComponent(id)}`)
}

export function updateShortUrlApi(
    id: string,
    payload: UpdateShortUrlPayload,
): Promise<UpdateShortUrlResponse> {
    return request<UpdateShortUrlResponse>(`/api/urls/${encodeURIComponent(id)}`, {
        method: 'PUT',
        body: JSON.stringify(payload),
    })
}

export function activateShortUrlApi(id: string): Promise<SetLinkActiveResponse> {
    return request<SetLinkActiveResponse>(
        `/api/urls/${encodeURIComponent(id)}/activate`,
        {
            method: 'POST',
        },
    )
}

export function deactivateShortUrlApi(id: string): Promise<SetLinkActiveResponse> {
    return request<SetLinkActiveResponse>(
        `/api/urls/${encodeURIComponent(id)}/deactivate`,
        {
            method: 'POST',
        },
    )
}

export function deleteShortUrlApi(id: string): Promise<{ message: string }> {
    return request<{ message: string }>(`/api/urls/${encodeURIComponent(id)}`, {
        method: 'DELETE',
    })
}

export function updateShortUrlExpirationApi(
    id: string,
    expiresAt: string | null,
): Promise<UpdateExpirationResponse> {
    return request<UpdateExpirationResponse>(
        `/api/urls/${encodeURIComponent(id)}/expiration`,
        {
            method: 'PUT',
            body: JSON.stringify({ expiresAt }),
        },
    )
}

export function updateShortUrlPasswordApi(
    id: string,
    password: string | null,
): Promise<UpdatePasswordResponse> {
    return request<UpdatePasswordResponse>(
        `/api/urls/${encodeURIComponent(id)}/password`,
        {
            method: 'PUT',
            body: JSON.stringify({ password }),
        },
    )
}

export function updateShortUrlRedirectCodeApi(
    id: string,
    redirectCode: RedirectCode,
): Promise<UpdateRedirectCodeResponse> {
    return request<UpdateRedirectCodeResponse>(
        `/api/urls/${encodeURIComponent(id)}/redirect-code`,
        {
            method: 'PUT',
            body: JSON.stringify({ redirectCode }),
        },
    )
}

export function unlockShortUrlApi(
    code: string,
    password: string,
): Promise<UnlockShortUrlApiResponse> {
    return request<UnlockShortUrlApiResponse>(
        `/api/urls/${encodeURIComponent(code.trim())}/unlock`,
        {
            method: 'POST',
            body: JSON.stringify({ password }),
        },
    )
}

export function getGuestQuotaApi(): Promise<GuestQuota> {
    return request<GuestQuota>('/api/urls/quota')
}

export interface ResolveShortUrlApiResponse {
    code: string
    originalUrl: string
    normalizedUrl: string
    destinationHost: string
    mode: ShortCodeMode
    clicks: number
    expiresAt?: string
    isExpired: boolean
    isActive?: boolean
    hasPassword: boolean
    createdAt: string
    redirectPath: string
}

export function resolveShortUrlApi(
    code: string,
): Promise<ResolveShortUrlApiResponse> {
    return request<ResolveShortUrlApiResponse>(
        `/api/urls/resolve/${encodeURIComponent(code.trim())}`,
    )
}

export interface LinkStatusApiResponse {
    id?: string
    code: string
    originalUrl: string
    normalizedUrl: string
    finalUrl?: string
    status: LinkStatus
    healthy: boolean
    httpStatus?: number
    redirected: boolean
    redirectCount: number
    responseTimeMs: number
    methodUsed?: string
    error?: string
    checkedAt: string
}

export function checkLinkStatusByCodeApi(
    code: string,
): Promise<LinkStatusApiResponse> {
    return request<LinkStatusApiResponse>(
        `/api/urls/status/${encodeURIComponent(code.trim())}`,
    )
}

export function validateLinkStatusByIdApi(
    id: string,
): Promise<LinkStatusApiResponse> {
    return request<LinkStatusApiResponse>(
        `/api/urls/${encodeURIComponent(id)}/validate`,
        {
            method: 'POST',
        },
    )
}
