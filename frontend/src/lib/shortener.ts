import type { ShortCodeMode, ShortUrlItem } from './api'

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

const ALIAS_PATTERN = /^[a-zA-Z0-9_-]+$/
const EDGE_HYPHEN_UNDERSCORE = /^[-_]|[-_]$/
const REPEATED_SEPARATOR = /[-_]{2,}/

export function getShortBaseUrl(): string {
    if (typeof window !== 'undefined' && window.location?.origin) {
        return `${window.location.origin}/s`
    }
    return 'http://localhost:5173/s'
}

export function buildShortUrl(code: string): string {
    return `${getShortBaseUrl()}/${code}`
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
