import type { RedirectCode, ShortCodeMode, ShortUrlItem } from './api'

export interface UrlValidationResult {
    valid: boolean
    normalizedUrl: string
    hostname: string
    protocol: string
    error: string
    suggestion?: string
}

export interface AliasFormatResult {
    valid: boolean
    normalizedAlias: string
    error: string
}

const GUEST_HISTORY_KEY = 'guest_short_links_v1'
const BASE62_ALPHABET =
    '0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ'

export const DEFAULT_CODE_LENGTH = 6
export const MIN_CODE_LENGTH = 5
export const MAX_CODE_LENGTH = 10
export const MAX_URL_LENGTH = 2048
export const MIN_ALIAS_LENGTH = 3
export const MAX_ALIAS_LENGTH = 32
export const MIN_EXPIRATION_MS = 60 * 1000
export const MAX_EXPIRATION_MS = 365 * 24 * 60 * 60 * 1000
export const MIN_LINK_PASSWORD_LENGTH = 4
export const MAX_LINK_PASSWORD_LENGTH = 72
export const DEFAULT_REDIRECT_CODE: RedirectCode = 302

export const REDIRECT_CODE_OPTIONS: Array<{
    value: RedirectCode
    label: string
    description: string
}> = [
    {
        value: 301,
        label: '301 Permanen',
        description: 'Redirect permanen (di-cache 60 detik), cocok untuk SEO.',
    },
    {
        value: 302,
        label: '302 Standar',
        description: 'Redirect sementara tanpa cache (default).',
    },
    {
        value: 307,
        label: '307 Sementara',
        description: 'Redirect sementara tanpa cache dengan method HTTP tetap.',
    },
]

export function formatLastAccessed(iso?: string | null): string {
    if (!iso) return ''
    const date = new Date(iso)
    if (Number.isNaN(date.getTime())) return ''
    return date.toLocaleString('id-ID', {
        dateStyle: 'short',
        timeStyle: 'short',
    })
}

export function validateLinkPasswordInput(raw: string): {
    valid: boolean
    value: string | null
    error: string
} {
    const trimmed = raw.trim()
    if (!trimmed) {
        return { valid: true, value: null, error: '' }
    }

    const byteLength = new TextEncoder().encode(trimmed).length
    if (byteLength < MIN_LINK_PASSWORD_LENGTH) {
        return {
            valid: false,
            value: null,
            error: `Password minimal ${MIN_LINK_PASSWORD_LENGTH} karakter.`,
        }
    }
    if (byteLength > MAX_LINK_PASSWORD_LENGTH) {
        return {
            valid: false,
            value: null,
            error: `Password maksimal ${MAX_LINK_PASSWORD_LENGTH} byte.`,
        }
    }

    return { valid: true, value: trimmed, error: '' }
}

export function toRfc3339Utc(date: Date): string {
    return date.toISOString().replace(/\.\d{3}Z$/, 'Z')
}

export function isLinkExpired(
    expiresAt?: string | null,
    now = new Date(),
): boolean {
    if (!expiresAt) return false
    const ts = Date.parse(expiresAt)
    if (Number.isNaN(ts)) return false
    return now.getTime() >= ts
}

export function formatExpirationDate(expiresAt?: string | null): string {
    if (!expiresAt) return 'Permanen'
    const date = new Date(expiresAt)
    if (Number.isNaN(date.getTime())) return 'Permanen'
    return date.toLocaleString('id-ID', {
        dateStyle: 'medium',
        timeStyle: 'short',
    })
}

export function toDatetimeLocalValue(iso?: string | null): string {
    if (!iso) return ''
    const date = new Date(iso)
    if (Number.isNaN(date.getTime())) return ''
    const pad = (n: number) => String(n).padStart(2, '0')
    return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

export function validateExpirationInput(localValue: string): {
    valid: boolean
    iso: string | null
    error: string
} {
    const trimmed = localValue.trim()
    if (!trimmed) {
        return { valid: true, iso: null, error: '' }
    }

    const parsed = new Date(trimmed)
    if (Number.isNaN(parsed.getTime())) {
        return {
            valid: false,
            iso: null,
            error: 'Format waktu kedaluwarsa tidak valid.',
        }
    }

    const nowMs = Date.now()
    const diffMs = parsed.getTime() - nowMs
    if (diffMs <= 0) {
        return {
            valid: false,
            iso: null,
            error: 'Waktu kedaluwarsa harus di masa depan.',
        }
    }
    if (diffMs < MIN_EXPIRATION_MS) {
        return {
            valid: false,
            iso: null,
            error: 'Waktu kedaluwarsa minimal 1 menit dari sekarang.',
        }
    }
    if (diffMs > MAX_EXPIRATION_MS) {
        return {
            valid: false,
            iso: null,
            error: 'Waktu kedaluwarsa maksimal 365 hari dari sekarang.',
        }
    }

    return { valid: true, iso: toRfc3339Utc(parsed), error: '' }
}

const ALIAS_PATTERN = /^[a-zA-Z0-9_-]+$/
const EDGE_HYPHEN_UNDERSCORE = /^[-_]|[-_]$/
const REPEATED_SEPARATOR = /[-_]{2,}/

export function getShortBaseUrl(): string {
    if (typeof window !== 'undefined' && window.location?.origin) {
        return `${window.location.origin}/s`
    }
    return 'http://localhost:5173/s'
}

export function buildShortUrl(code: string, customDomain?: string | null): string {
    const cleanDomain = customDomain?.trim()
    if (cleanDomain) {
        return `https://${cleanDomain}/s/${code}`
    }
    return `${getShortBaseUrl()}/${code}`
}

export function parseTagsInput(raw: string): string[] {
    const parts = raw.split(',')
    const out: string[] = []
    const seen = new Set<string>()
    for (const part of parts) {
        const cleaned = part.replace(/\s+/g, ' ').trim()
        if (!cleaned) continue
        const key = cleaned.toLowerCase()
        if (seen.has(key)) continue
        seen.add(key)
        out.push(cleaned)
    }
    return out
}

export function loadGuestHistory(): ShortUrlItem[] {
    if (typeof window === 'undefined') return []
    try {
        const raw = window.localStorage.getItem(GUEST_HISTORY_KEY)
        if (!raw) return []
        const parsed = JSON.parse(raw)
        if (!Array.isArray(parsed)) return []
        return parsed.filter(
            (item): item is ShortUrlItem =>
                typeof item === 'object' &&
                item !== null &&
                typeof item.id === 'string' &&
                typeof item.code === 'string' &&
                typeof item.originalUrl === 'string',
        )
    } catch {
        return []
    }
}

export function saveGuestHistory(links: ShortUrlItem[]): void {
    if (typeof window === 'undefined') return
    try {
        window.localStorage.setItem(GUEST_HISTORY_KEY, JSON.stringify(links))
    } catch {
        // Abaikan jika storage penuh atau diblokir browser
    }
}

export function generateRandomCode(length = DEFAULT_CODE_LENGTH): string {
    const safeLength = Math.min(
        MAX_CODE_LENGTH,
        Math.max(MIN_CODE_LENGTH, Math.floor(length)),
    )
    const chars: string[] = []
    if (typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function') {
        const bytes = new Uint8Array(safeLength)
        crypto.getRandomValues(bytes)
        for (let i = 0; i < safeLength; i++) {
            const value = bytes[i] ?? 0
            chars.push(BASE62_ALPHABET[value % BASE62_ALPHABET.length] ?? 'a')
        }
        return chars.join('')
    }

    for (let i = 0; i < safeLength; i++) {
        const idx = Math.floor(Math.random() * BASE62_ALPHABET.length)
        chars.push(BASE62_ALPHABET[idx] ?? 'a')
    }
    return chars.join('')
}

function hasValidHostname(hostname: string): boolean {
    if (!hostname) return false
    if (hostname.toLowerCase() === 'localhost') return true
    if (/\s/.test(hostname)) return false
    if (hostname.startsWith('.') || hostname.endsWith('.') || hostname.includes('..')) {
        return false
    }

    const ipv4Pattern = /^(\d{1,3}\.){3}\d{1,3}$/
    if (ipv4Pattern.test(hostname)) {
        return hostname.split('.').every((part) => {
            const num = Number(part)
            return num >= 0 && num <= 255
        })
    }

    const parts = hostname.split('.')
    if (parts.length < 2) return false
    const tld = parts[parts.length - 1] ?? ''
    if (!/^[a-zA-Z]{2,}$/.test(tld)) return false

    return parts.every(
        (label) =>
            /^[a-zA-Z0-9-]+$/.test(label) &&
            !label.startsWith('-') &&
            !label.endsWith('-'),
    )
}

export function validateOriginalUrl(rawInput: string): UrlValidationResult {
    const trimmed = rawInput.trim()

    if (!trimmed) {
        return {
            valid: false,
            normalizedUrl: '',
            hostname: '',
            protocol: '',
            error: 'Original URL wajib diisi.',
        }
    }

    if (/\s/.test(trimmed)) {
        return {
            valid: false,
            normalizedUrl: '',
            hostname: '',
            protocol: '',
            error: 'URL tidak boleh mengandung spasi.',
        }
    }

    if (trimmed.length > MAX_URL_LENGTH) {
        return {
            valid: false,
            normalizedUrl: '',
            hostname: '',
            protocol: '',
            error: `URL terlalu panjang (maksimal ${MAX_URL_LENGTH} karakter).`,
        }
    }

    const hasScheme = /^[a-zA-Z][a-zA-Z0-9+.-]*:/.test(trimmed)
    if (!hasScheme) {
        const candidate = `https://${trimmed}`
        let candidateValid = false
        try {
            const testUrl = new URL(candidate)
            candidateValid = hasValidHostname(testUrl.hostname)
        } catch {
            candidateValid = false
        }

        return {
            valid: false,
            normalizedUrl: '',
            hostname: '',
            protocol: '',
            error: 'URL harus diawali dengan http:// atau https://.',
            suggestion: candidateValid ? candidate : undefined,
        }
    }

    let parsed: URL
    try {
        parsed = new URL(trimmed)
    } catch {
        return {
            valid: false,
            normalizedUrl: '',
            hostname: '',
            protocol: '',
            error: 'Format URL tidak valid. Contoh: https://contoh.com/halaman',
        }
    }

    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
        return {
            valid: false,
            normalizedUrl: '',
            hostname: parsed.hostname,
            protocol: parsed.protocol,
            error: `Protokol "${parsed.protocol}" tidak didukung. Gunakan http:// atau https://.`,
        }
    }

    if (!hasValidHostname(parsed.hostname)) {
        return {
            valid: false,
            normalizedUrl: '',
            hostname: parsed.hostname,
            protocol: parsed.protocol,
            error: 'Nama domain pada URL tidak valid.',
        }
    }

    if (typeof window !== 'undefined' && window.location?.origin) {
        const shortBase = `${window.location.origin}/s/`
        if (parsed.href.startsWith(shortBase)) {
            return {
                valid: false,
                normalizedUrl: '',
                hostname: parsed.hostname,
                protocol: parsed.protocol,
                error: 'Tidak dapat memendekkan URL yang sudah berupa short link aplikasi ini.',
            }
        }
    }

    return {
        valid: true,
        normalizedUrl: parsed.href,
        hostname: parsed.hostname,
        protocol: parsed.protocol,
        error: '',
    }
}

export function validateAliasFormat(rawAlias: string): AliasFormatResult {
    const normalized = rawAlias.trim()

    if (!normalized) {
        return { valid: false, normalizedAlias: '', error: '' }
    }

    if (normalized.length < MIN_ALIAS_LENGTH) {
        return {
            valid: false,
            normalizedAlias: normalized,
            error: `Custom alias minimal ${MIN_ALIAS_LENGTH} karakter.`,
        }
    }

    if (normalized.length > MAX_ALIAS_LENGTH) {
        return {
            valid: false,
            normalizedAlias: normalized,
            error: `Custom alias maksimal ${MAX_ALIAS_LENGTH} karakter.`,
        }
    }

    if (!ALIAS_PATTERN.test(normalized)) {
        return {
            valid: false,
            normalizedAlias: normalized,
            error: 'Alias hanya boleh berisi huruf, angka, tanda hubung (-), atau garis bawah (_).',
        }
    }

    if (EDGE_HYPHEN_UNDERSCORE.test(normalized)) {
        return {
            valid: false,
            normalizedAlias: normalized,
            error: 'Alias tidak boleh diawali atau diakhiri tanda (-) atau (_).',
        }
    }

    if (REPEATED_SEPARATOR.test(normalized)) {
        return {
            valid: false,
            normalizedAlias: normalized,
            error: 'Alias tidak boleh memiliki tanda (-) atau (_) berurutan.',
        }
    }

    return { valid: true, normalizedAlias: normalized, error: '' }
}

export type { ShortCodeMode, ShortUrlItem }
