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
    isSuspended?: boolean
    suspendedAt?: string | null
    suspendedReason?: string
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

export interface LinkTag {
    id: string
    userId?: string
    name: string
    slug: string
    linkCount?: number
    createdAt: string
    updatedAt: string
}

export type CustomDomainStatus = 'pending' | 'verified' | 'failed'

export interface CustomDomainItem {
    id: string
    userId: string
    domain: string
    status: CustomDomainStatus
    verificationHost: string
    verificationValue: string
    verifiedAt?: string
    lastCheckedAt?: string
    lastError?: string
    createdAt: string
    updatedAt: string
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
    domainId?: string
    domain?: string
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
    tags?: LinkTag[]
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
    domainId?: string | null
    tags?: string[]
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
    domainId?: string | null
    tags?: string[]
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
    tag?: string
    domainId?: string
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
    if (params?.tag?.trim()) {
        query.set('tag', params.tag.trim())
    }
    if (params?.domainId?.trim()) {
        query.set('domainId', params.domainId.trim())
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

// --- Bulk URL Shortening ---

export interface BulkCreateSummary {
    total: number
    succeeded: number
    failed: number
}

export interface BulkCreateItemResult {
    index: number
    ok: boolean
    url?: ShortUrlItem
    retryLog?: string[]
    error?: string
    fields?: Record<string, string>
    collision?: boolean
    suggestions?: string[]
}

export interface BulkCreateApiResponse {
    message: string
    summary: BulkCreateSummary
    results: BulkCreateItemResult[]
}

export async function bulkCreateShortUrlsApi(
    items: CreateShortUrlApiPayload[],
): Promise<BulkCreateApiResponse> {
    const response = await fetch(`${API_BASE_URL}/api/urls/bulk`, {
        method: 'POST',
        credentials: 'include',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ items }),
    })

    const data = (await response.json().catch(() => ({}))) as Partial<BulkCreateApiResponse> & ApiErrorBody

    // Backend returns 201 (all ok), 207 (partial), or 400 (all failed with results).
    if (Array.isArray(data.results) && data.summary) {
        return {
            message: data.message ?? '',
            summary: data.summary,
            results: data.results,
        }
    }

    if (!response.ok) {
        throw new ApiError(
            response.status,
            data.error ?? 'Gagal memproses bulk URL shortening.',
            { fields: data.fields },
        )
    }

    return data as BulkCreateApiResponse
}

// --- QR Code Generation ---

export type QrFormat = 'png' | 'svg'

export function getQrCodeByCodeUrl(
    code: string,
    opts?: { format?: QrFormat; size?: number; download?: boolean },
): string {
    const query = new URLSearchParams()
    if (opts?.format) query.set('format', opts.format)
    if (opts?.size) query.set('size', String(opts.size))
    if (opts?.download) query.set('download', 'true')
    const suffix = query.toString() ? `?${query.toString()}` : ''
    return `${API_BASE_URL}/api/urls/qr/${encodeURIComponent(code.trim())}${suffix}`
}

export function getQrCodeByIdUrl(
    id: string,
    opts?: { format?: QrFormat; size?: number; download?: boolean },
): string {
    const query = new URLSearchParams()
    if (opts?.format) query.set('format', opts.format)
    if (opts?.size) query.set('size', String(opts.size))
    if (opts?.download) query.set('download', 'true')
    const suffix = query.toString() ? `?${query.toString()}` : ''
    return `${API_BASE_URL}/api/urls/qr/id/${encodeURIComponent(id)}${suffix}`
}

// --- Link Tagging ---

export function listTagsApi(): Promise<{ tags: LinkTag[] }> {
    return request<{ tags: LinkTag[] }>('/api/tags')
}

export function createTagApi(
    name: string,
): Promise<{ message: string; tag: LinkTag }> {
    return request<{ message: string; tag: LinkTag }>('/api/tags', {
        method: 'POST',
        body: JSON.stringify({ name }),
    })
}

export function deleteTagApi(id: string): Promise<{ message: string }> {
    return request<{ message: string }>(`/api/tags/${encodeURIComponent(id)}`, {
        method: 'DELETE',
    })
}

export function updateLinkTagsApi(
    linkId: string,
    tags: string[],
): Promise<{ message: string; urlId: string; tags: LinkTag[] }> {
    return request<{ message: string; urlId: string; tags: LinkTag[] }>(
        `/api/urls/${encodeURIComponent(linkId)}/tags`,
        {
            method: 'PUT',
            body: JSON.stringify({ tags }),
        },
    )
}

// --- Custom Domains ---

export function listDomainsApi(
    scope?: '' | 'all',
): Promise<{ domains: CustomDomainItem[] }> {
    const suffix = scope === 'all' ? '?scope=all' : ''
    return request<{ domains: CustomDomainItem[] }>(`/api/domains${suffix}`)
}

export function createDomainApi(
    domain: string,
): Promise<{ message: string; domain: CustomDomainItem }> {
    return request<{ message: string; domain: CustomDomainItem }>('/api/domains', {
        method: 'POST',
        body: JSON.stringify({ domain }),
    })
}

export function getDomainApi(
    id: string,
): Promise<{ domain: CustomDomainItem }> {
    return request<{ domain: CustomDomainItem }>(
        `/api/domains/${encodeURIComponent(id)}`,
    )
}

export interface VerifyDomainResponse {
    message: string
    verified: boolean
    domain: CustomDomainItem
}

export async function verifyDomainApi(
    id: string,
): Promise<VerifyDomainResponse> {
    const response = await fetch(
        `${API_BASE_URL}/api/domains/${encodeURIComponent(id)}/verify`,
        {
            method: 'POST',
            credentials: 'include',
            headers: { 'Content-Type': 'application/json' },
        },
    )
    const data = (await response.json().catch(() => ({}))) as Partial<VerifyDomainResponse> & ApiErrorBody

    // Backend returns 200 (verified) or 422 (DNS not matching yet, still with domain payload).
    if (typeof data.verified === 'boolean' && data.domain) {
        return {
            message: data.message ?? '',
            verified: data.verified,
            domain: data.domain,
        }
    }

    if (!response.ok) {
        throw new ApiError(
            response.status,
            data.error ?? 'Gagal memverifikasi custom domain.',
        )
    }

    return data as VerifyDomainResponse
}

export function deleteDomainApi(id: string): Promise<{ message: string }> {
    return request<{ message: string }>(
        `/api/domains/${encodeURIComponent(id)}`,
        {
            method: 'DELETE',
        },
    )
}

// --- Analytics ---

export type AnalyticsRangePreset = '24h' | '7d' | '30d' | '90d' | 'all' | 'custom'

export interface ClickEventItem {
    id: string
    shortUrlId: string
    ownerId?: string
    code: string
    isBot: boolean
    botName?: string
    country: string
    city?: string
    deviceType: string
    browser: string
    os: string
    referrerUrl?: string
    referrerHost?: string
    trafficSource: string
    utmSource?: string
    utmMedium?: string
    utmCampaign?: string
    utmTerm?: string
    utmContent?: string
    redirectStatus: number
    clickedAt: string
}

export interface AnalyticsDateRange {
    preset: AnalyticsRangePreset
    from?: string
    to?: string
    bucket: 'hour' | 'day'
}

export interface AnalyticsSummary {
    totalClicks: number
    humanClicks: number
    botClicks: number
    uniqueVisitors: number
    activeLinks: number
    botPercentage: number
}

export interface TimeSeriesPoint {
    bucket: string
    clicks: number
    uniqueVisitors: number
    botClicks: number
}

export interface BreakdownItem {
    label: string
    count: number
    percentage: number
}

export interface TopLinkItem {
    shortUrlId: string
    code: string
    originalUrl: string
    domain?: string
    clicks: number
    uniqueVisitors: number
    lastClickedAt?: string
}

export interface AnalyticsDashboardResponse {
    range: AnalyticsDateRange
    includeBots: boolean
    summary: AnalyticsSummary
    trends: TimeSeriesPoint[]
    topLinks: TopLinkItem[]
    devices: BreakdownItem[]
    browsers: BreakdownItem[]
    os: BreakdownItem[]
    countries: BreakdownItem[]
    referrers: BreakdownItem[]
    trafficSources: BreakdownItem[]
    utmCampaigns: BreakdownItem[]
    utmSources: BreakdownItem[]
    utmMediums: BreakdownItem[]
    recentActivity: ClickEventItem[]
}

export interface LinkAnalyticsResponse {
    shortUrlId: string
    code: string
    originalUrl: string
    domain?: string
    range: AnalyticsDateRange
    includeBots: boolean
    summary: AnalyticsSummary
    trends: TimeSeriesPoint[]
    devices: BreakdownItem[]
    browsers: BreakdownItem[]
    os: BreakdownItem[]
    countries: BreakdownItem[]
    referrers: BreakdownItem[]
    trafficSources: BreakdownItem[]
    utmCampaigns: BreakdownItem[]
    utmSources: BreakdownItem[]
    utmMediums: BreakdownItem[]
    recentActivity: ClickEventItem[]
}

export interface AnalyticsQueryParams {
    range?: Exclude<AnalyticsRangePreset, 'custom'> | ''
    from?: string
    to?: string
    includeBots?: boolean
    scope?: '' | 'all'
}

function buildAnalyticsQuery(params?: AnalyticsQueryParams, extra?: Record<string, string>): string {
    const query = new URLSearchParams()
    if (params?.range) query.set('range', params.range)
    if (params?.from?.trim()) query.set('from', params.from.trim())
    if (params?.to?.trim()) query.set('to', params.to.trim())
    if (params?.includeBots) query.set('includeBots', 'true')
    if (params?.scope === 'all') query.set('scope', 'all')
    if (extra) {
        for (const [k, v] of Object.entries(extra)) {
            if (v) query.set(k, v)
        }
    }
    const str = query.toString()
    return str ? `?${str}` : ''
}

export function getAnalyticsOverviewApi(
    params?: AnalyticsQueryParams,
): Promise<AnalyticsDashboardResponse> {
    return request<AnalyticsDashboardResponse>(
        `/api/analytics/overview${buildAnalyticsQuery(params)}`,
    )
}

export function getLinkAnalyticsApi(
    linkId: string,
    params?: AnalyticsQueryParams,
): Promise<LinkAnalyticsResponse> {
    return request<LinkAnalyticsResponse>(
        `/api/analytics/links/${encodeURIComponent(linkId)}${buildAnalyticsQuery(params)}`,
    )
}

export function getAnalyticsExportUrl(
    params?: AnalyticsQueryParams,
    linkId?: string,
): string {
    return `${API_BASE_URL}/api/analytics/export${buildAnalyticsQuery(params, linkId ? { linkId } : undefined)}`
}

export function getAnalyticsStreamUrl(opts?: {
    scope?: '' | 'all'
    linkId?: string
}): string {
    const query = new URLSearchParams()
    if (opts?.scope === 'all') query.set('scope', 'all')
    if (opts?.linkId) query.set('linkId', opts.linkId)
    const str = query.toString()
    return `${API_BASE_URL}/api/analytics/stream${str ? `?${str}` : ''}`
}

// ---------- Developer API (4.1 - 4.4) ----------

export interface ApiKeyItem {
    id: string
    userId: string
    ownerEmail?: string
    ownerUsername?: string
    name: string
    keyPrefix: string
    scopes: string[]
    rateLimitPerMin: number
    dailyQuota: number
    requestsCount: number
    lastUsedAt?: string | null
    expiresAt?: string | null
    revokedAt?: string | null
    isActive: boolean
    createdAt: string
}

export interface CreateApiKeyPayload {
    name: string
    scopes?: string[]
    rateLimitPerMin?: number
    dailyQuota?: number
    expiresAt?: string | null
}

export interface CreateApiKeyResponse {
    message: string
    apiKey: ApiKeyItem
    key: string
}

export function listApiKeysApi(scope?: '' | 'all'): Promise<{ keys: ApiKeyItem[] }> {
    const q = scope === 'all' ? '?scope=all' : ''
    return request<{ keys: ApiKeyItem[] }>(`/api/developer/keys${q}`)
}

export function createApiKeyApi(payload: CreateApiKeyPayload): Promise<CreateApiKeyResponse> {
    return request<CreateApiKeyResponse>('/api/developer/keys', {
        method: 'POST',
        body: JSON.stringify(payload),
    })
}

export function revokeApiKeyApi(id: string): Promise<{ message: string; apiKey: ApiKeyItem }> {
    return request<{ message: string; apiKey: ApiKeyItem }>(
        `/api/developer/keys/${encodeURIComponent(id)}`,
        { method: 'DELETE' },
    )
}

export interface ApiUsageSummary {
    totalRequests: number
    requestsToday: number
    rateLimitedCount: number
    errorCount: number
    activeKeys: number
    avgLatencyMs: number
}

export interface ApiUsageTrendPoint {
    day: string
    requests: number
    errors: number
}

export interface KeyUsageBreakdown {
    apiKeyId: string
    name: string
    keyPrefix: string
    requestsTotal: number
    requestsToday: number
    dailyQuota: number
    rateLimitPerMin: number
    quotaUsedPct: number
    isActive: boolean
    lastUsedAt?: string | null
}

export interface ApiUsageLogItem {
    id: string
    apiKeyId: string
    keyName?: string
    keyPrefix?: string
    method: string
    path: string
    statusCode: number
    latencyMs: number
    ipAddress?: string
    requestedAt: string
}

export interface ApiUsageReportResponse {
    summary: ApiUsageSummary
    trends: ApiUsageTrendPoint[]
    perKey: KeyUsageBreakdown[]
    history: ApiUsageLogItem[]
}

export function getApiUsageReportApi(opts?: {
    keyId?: string
    scope?: '' | 'all'
}): Promise<ApiUsageReportResponse> {
    const q = new URLSearchParams()
    if (opts?.keyId) q.set('keyId', opts.keyId)
    if (opts?.scope === 'all') q.set('scope', 'all')
    const str = q.toString()
    return request<ApiUsageReportResponse>(`/api/developer/usage${str ? `?${str}` : ''}`)
}

export interface WebhookItem {
    id: string
    userId: string
    name: string
    url: string
    secret?: string
    events: string[]
    isActive: boolean
    lastTriggeredAt?: string | null
    lastStatusCode?: number | null
    createdAt: string
    updatedAt: string
}

export interface WebhookDeliveryItem {
    id: string
    webhookId: string
    eventType: string
    statusCode?: number | null
    success: boolean
    responseTimeMs: number
    errorMessage?: string
    deliveredAt: string
}

export function listWebhooksApi(): Promise<{ webhooks: WebhookItem[] }> {
    return request<{ webhooks: WebhookItem[] }>('/api/developer/webhooks')
}

export function createWebhookApi(payload: {
    name: string
    url: string
    events: string[]
}): Promise<{ message: string; webhook: WebhookItem }> {
    return request<{ message: string; webhook: WebhookItem }>('/api/developer/webhooks', {
        method: 'POST',
        body: JSON.stringify(payload),
    })
}

export function updateWebhookApi(
    id: string,
    payload: { name?: string; url?: string; events?: string[]; isActive?: boolean },
): Promise<{ message: string; webhook: WebhookItem }> {
    return request<{ message: string; webhook: WebhookItem }>(
        `/api/developer/webhooks/${encodeURIComponent(id)}`,
        { method: 'PUT', body: JSON.stringify(payload) },
    )
}

export function deleteWebhookApi(id: string): Promise<{ message: string }> {
    return request<{ message: string }>(
        `/api/developer/webhooks/${encodeURIComponent(id)}`,
        { method: 'DELETE' },
    )
}

export function testWebhookApi(
    id: string,
): Promise<{ message: string; delivery: WebhookDeliveryItem }> {
    return request<{ message: string; delivery: WebhookDeliveryItem }>(
        `/api/developer/webhooks/${encodeURIComponent(id)}/test`,
        { method: 'POST' },
    )
}

export function listWebhookDeliveriesApi(
    id: string,
): Promise<{ deliveries: WebhookDeliveryItem[] }> {
    return request<{ deliveries: WebhookDeliveryItem[] }>(
        `/api/developer/webhooks/${encodeURIComponent(id)}/deliveries`,
    )
}

export function getOpenApiSpecUrl(): string {
    return `${API_BASE_URL}/api/openapi.json`
}

export function getOpenApiSpecApi(): Promise<Record<string, unknown>> {
    return request<Record<string, unknown>>('/api/openapi.json')
}

// ---------- Administration & Abuse (5.1 - 5.4) ----------

export interface AdminUserSummary {
    total: number
    active: number
    suspended: number
    admins: number
}

export function listAdminUsersApi(params?: {
    search?: string
    status?: string
    role?: string
}): Promise<{ users: User[]; summary: AdminUserSummary }> {
    const q = new URLSearchParams()
    if (params?.search?.trim()) q.set('search', params.search.trim())
    if (params?.status?.trim()) q.set('status', params.status.trim())
    if (params?.role?.trim()) q.set('role', params.role.trim())
    const str = q.toString()
    return request<{ users: User[]; summary: AdminUserSummary }>(
        `/api/admin/users/directory${str ? `?${str}` : ''}`,
    )
}

export function suspendUserApi(
    id: string,
    reason: string,
): Promise<{ message: string; user: User }> {
    return request<{ message: string; user: User }>(
        `/api/admin/users/${encodeURIComponent(id)}/suspend`,
        { method: 'POST', body: JSON.stringify({ reason }) },
    )
}

export function restoreUserApi(id: string): Promise<{ message: string; user: User }> {
    return request<{ message: string; user: User }>(
        `/api/admin/users/${encodeURIComponent(id)}/restore`,
        { method: 'POST' },
    )
}

export interface ModeratedLinkItem {
    id: string
    code: string
    domain?: string
    originalUrl: string
    clicks: number
    isActive: boolean
    isBlocked: boolean
    isExpired: boolean
    blockedAt?: string | null
    blockedReason?: string
    ownerEmail?: string
    ownerUsername?: string
    expiresAt?: string | null
    createdAt: string
}

export interface ModerationSummary {
    total: number
    active: number
    blocked: number
    expired: number
}

export function listAdminLinksApi(params?: {
    search?: string
    status?: string
    page?: number
    pageSize?: number
}): Promise<{ links: ModeratedLinkItem[]; totalFiltered: number; summary: ModerationSummary }> {
    const q = new URLSearchParams()
    if (params?.search?.trim()) q.set('search', params.search.trim())
    if (params?.status?.trim()) q.set('status', params.status.trim())
    if (params?.page) q.set('page', String(params.page))
    if (params?.pageSize) q.set('pageSize', String(params.pageSize))
    const str = q.toString()
    return request(`/api/admin/links${str ? `?${str}` : ''}`)
}

export function blockAdminLinkApi(
    id: string,
    reason: string,
): Promise<{ message: string; link: ModeratedLinkItem }> {
    return request(`/api/admin/links/${encodeURIComponent(id)}/block`, {
        method: 'POST',
        body: JSON.stringify({ reason }),
    })
}

export function unblockAdminLinkApi(
    id: string,
): Promise<{ message: string; link: ModeratedLinkItem }> {
    return request(`/api/admin/links/${encodeURIComponent(id)}/unblock`, {
        method: 'POST',
    })
}

export function removeAdminLinkApi(id: string): Promise<{ message: string }> {
    return request(`/api/admin/links/${encodeURIComponent(id)}`, {
        method: 'DELETE',
    })
}

export interface AbuseReportItem {
    id: string
    shortUrlId?: string | null
    code: string
    originalUrl?: string
    linkBlocked: boolean
    reporterEmail?: string
    reason: string
    details?: string
    status: 'pending' | 'reviewing' | 'resolved' | 'dismissed'
    resolutionNote?: string
    reviewedAt?: string | null
    resolvedAt?: string | null
    createdAt: string
}

export interface AbuseSummary {
    total: number
    pending: number
    reviewing: number
    resolved: number
    dismissed: number
}

export function submitAbuseReportApi(payload: {
    code: string
    reason: string
    details?: string
    reporterEmail?: string
}): Promise<{ message: string; report: AbuseReportItem }> {
    return request('/api/abuse/reports', {
        method: 'POST',
        body: JSON.stringify(payload),
    })
}

export function listAbuseReportsApi(params?: {
    status?: string
    search?: string
}): Promise<{ reports: AbuseReportItem[]; summary: AbuseSummary }> {
    const q = new URLSearchParams()
    if (params?.status?.trim()) q.set('status', params.status.trim())
    if (params?.search?.trim()) q.set('search', params.search.trim())
    const str = q.toString()
    return request(`/api/admin/abuse/reports${str ? `?${str}` : ''}`)
}

export function reviewAbuseReportApi(
    id: string,
): Promise<{ message: string; report: AbuseReportItem }> {
    return request(`/api/admin/abuse/reports/${encodeURIComponent(id)}/review`, {
        method: 'POST',
    })
}

export function resolveAbuseReportApi(
    id: string,
    payload: { action: 'resolved' | 'dismissed'; note?: string; blockLink?: boolean },
): Promise<{ message: string; report: AbuseReportItem }> {
    return request(`/api/admin/abuse/reports/${encodeURIComponent(id)}/resolve`, {
        method: 'POST',
        body: JSON.stringify(payload),
    })
}

export interface SystemOverviewResponse {
    totalUsers: number
    suspendedUsers: number
    adminUsers: number
    totalLinks: number
    activeLinks: number
    blockedLinks: number
    expiredLinks: number
    totalClicks: number
    clicks24h: number
    botClicks24h: number
    activeApiKeys: number
    apiRequests24h: number
    activeWebhooks: number
    pendingAbuseCount: number
}

export interface SystemTrafficPoint {
    bucket: string
    clicks: number
    uniqueVisitors: number
    botClicks: number
    apiRequests: number
}

export interface SystemHealthResponse {
    status: string
    databaseStatus: string
    databaseLatencyMs: number
    uptimeSeconds: number
    goVersion: string
    goroutines: number
    memoryAllocMb: number
    memorySysMb: number
    numCpu: number
    dbOpenConns: number
    dbIdleConns: number
    dbMaxConns: number
    sseSubscribers: number
    checkedAt: string
}

export interface AuditLogItem {
    id: string
    actorId?: string | null
    actorEmail?: string
    actorRole: string
    action: string
    targetType: string
    targetId?: string
    details?: unknown
    ipAddress?: string
    createdAt: string
}

export function getSystemOverviewApi(): Promise<SystemOverviewResponse> {
    return request('/api/admin/system/overview')
}

export function getSystemTrafficApi(
    range: '24h' | '7d' | '30d' = '24h',
): Promise<{ bucket: string; points: SystemTrafficPoint[] }> {
    return request(`/api/admin/system/traffic?range=${range}`)
}

export function getSystemHealthApi(): Promise<SystemHealthResponse> {
    return request('/api/admin/system/health')
}

export interface SystemMetricsSnapshot {
    uptimeSeconds: number
    totalRequests: number
    inFlight: number
    totalErrors5xx: number
    total4xx: number
    avgLatencyMs: number
    statusCounts: Record<string, number>
    goroutines: number
    memoryAllocMb: number
    queueWorkers: number
    queueDepth: number
    queueEnqueued: number
    queueProcessed: number
    queueDropped: number
    queuePanics: number
}

export interface SystemErrorEvent {
    timestamp: string
    requestId?: string
    method?: string
    path?: string
    status: number
    message: string
}

export function getSystemMetricsApi(): Promise<SystemMetricsSnapshot> {
    return request('/api/admin/system/metrics')
}

export function getSystemErrorsApi(): Promise<{ errors: SystemErrorEvent[] }> {
    return request('/api/admin/system/errors')
}

export function listAuditLogsApi(params?: {
    action?: string
    targetType?: string
    search?: string
    limit?: number
}): Promise<{ logs: AuditLogItem[] }> {
    const q = new URLSearchParams()
    if (params?.action?.trim()) q.set('action', params.action.trim())
    if (params?.targetType?.trim()) q.set('targetType', params.targetType.trim())
    if (params?.search?.trim()) q.set('search', params.search.trim())
    if (params?.limit) q.set('limit', String(params.limit))
    const str = q.toString()
    return request(`/api/admin/audit-logs${str ? `?${str}` : ''}`)
}
