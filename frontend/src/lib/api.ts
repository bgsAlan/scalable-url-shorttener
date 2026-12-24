import type { LoginPayload, RegisterPayload } from '../components/AuthForm.vue'

export interface User {
    id: string
    firstName: string
    lastName: string
    email: string
    username: string
    createdAt: string
    updatedAt: string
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
