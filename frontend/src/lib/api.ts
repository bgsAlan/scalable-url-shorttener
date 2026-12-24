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
}

export class ApiError extends Error {
    status: number
    fields?: Record<string, string>

    constructor(status: number, message: string, fields?: Record<string, string>) {
        super(message)
        this.name = 'ApiError'
        this.status = status
        this.fields = fields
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
            data.fields,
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
