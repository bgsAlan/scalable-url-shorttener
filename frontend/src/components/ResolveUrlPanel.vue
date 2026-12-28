<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import {
    ApiError,
    checkLinkStatusByCodeApi,
    resolveShortUrlApi,
    unlockShortUrlApi,
    type LinkStatusApiResponse,
    type ResolveShortUrlApiResponse,
    type UnlockShortUrlApiResponse,
} from '../lib/api'
import {
    buildShortUrl,
    formatExpirationDate,
    validateAliasFormat,
} from '../lib/shortener'
import LinkStatusBadge from './LinkStatusBadge.vue'

const props = withDefaults(
    defineProps<{
        initialCode?: string
    }>(),
    {
        initialCode: '',
    },
)

const emit = defineEmits<{
    redirected: [code: string]
}>()

const codeInput = ref('')
const touched = ref(false)
const loading = ref(false)
const errorMessage = ref('')
const resolved = ref<ResolveShortUrlApiResponse | null>(null)
const checkingStatus = ref(false)
const statusError = ref('')
const linkStatus = ref<LinkStatusApiResponse | null>(null)
const unlocked = ref<UnlockShortUrlApiResponse | null>(null)
const unlockPassword = ref('')
const showUnlockPassword = ref(false)
const unlocking = ref(false)
const unlockError = ref('')
const copied = ref(false)

let copiedTimer: ReturnType<typeof setTimeout> | null = null
let refreshTimer: ReturnType<typeof setTimeout> | null = null
let statusCheckSeq = 0

onBeforeUnmount(() => {
    if (copiedTimer) clearTimeout(copiedTimer)
    if (refreshTimer) clearTimeout(refreshTimer)
})

function extractCode(raw: string): string {
    const trimmed = raw.trim()
    if (!trimmed) return ''
    const markerIndex = trimmed.indexOf('/s/')
    if (markerIndex !== -1) {
        const afterMarker = trimmed.slice(markerIndex + 3)
        return (afterMarker.split(/[?#/\s]/)[0] ?? '').trim()
    }
    return trimmed
}

const extractedCode = computed(() => extractCode(codeInput.value))
const formatCheck = computed(() => validateAliasFormat(extractedCode.value))
const showFormatError = computed(
    () =>
        (touched.value || Boolean(extractedCode.value)) &&
        Boolean(extractedCode.value) &&
        !formatCheck.value.valid,
)

const resolvedFullShortUrl = computed(() =>
    resolved.value ? buildShortUrl(resolved.value.code) : '',
)

const isUnsafe = computed(() => linkStatus.value?.status === 'unsafe')
const isInactive = computed(() => resolved.value?.isActive === false)
const isExpired = computed(() => Boolean(resolved.value?.isExpired))
const isLocked = computed(
    () =>
        Boolean(resolved.value?.hasPassword) &&
        !isInactive.value &&
        !isExpired.value &&
        !unlocked.value,
)
const displayHost = computed(() =>
    unlocked.value
        ? unlocked.value.destinationHost
        : resolved.value?.destinationHost || '',
)
const displayNormalizedUrl = computed(() =>
    unlocked.value
        ? unlocked.value.normalizedUrl
        : resolved.value?.normalizedUrl || '',
)
const activeOpenUrl = computed(() =>
    unlocked.value ? unlocked.value.normalizedUrl : resolvedFullShortUrl.value,
)

const showFinalUrl = computed(
    () =>
        !isLocked.value &&
        Boolean(linkStatus.value?.redirected) &&
        Boolean(linkStatus.value?.finalUrl) &&
        linkStatus.value?.finalUrl !== displayNormalizedUrl.value,
)

const cardToneClass = computed(() => {
    if (isInactive.value) {
        return 'border-slate-300 bg-gradient-to-br from-slate-100/90 to-white'
    }
    if (isExpired.value) {
        return 'border-red-200/90 bg-gradient-to-br from-red-50/80 to-white'
    }
    if (isLocked.value) {
        return 'border-indigo-200/90 bg-gradient-to-br from-indigo-50/70 to-white'
    }
    if (!linkStatus.value) {
        return 'border-slate-200 bg-gradient-to-br from-slate-50/90 to-white'
    }
    switch (linkStatus.value.status) {
        case 'active':
            return 'border-emerald-200/90 bg-gradient-to-br from-emerald-50/90 to-white'
        case 'redirect':
        case 'timeout':
            return 'border-amber-200/90 bg-gradient-to-br from-amber-50/80 to-white'
        default:
            return 'border-red-200/90 bg-gradient-to-br from-red-50/80 to-white'
    }
})

watch(
    () => props.initialCode,
    (next) => {
        const cleaned = extractCode(next ?? '')
        if (!cleaned) return
        codeInput.value = cleaned
        touched.value = true
        void handleResolve()
    },
    { immediate: true },
)

function clearFeedback() {
    errorMessage.value = ''
    statusError.value = ''
    unlockError.value = ''
}

async function runStatusCheck(code: string) {
    const currentSeq = ++statusCheckSeq
    checkingStatus.value = true
    statusError.value = ''
    try {
        const res = await checkLinkStatusByCodeApi(code)
        if (currentSeq !== statusCheckSeq) return
        linkStatus.value = res
    } catch (err) {
        if (currentSeq !== statusCheckSeq) return
        linkStatus.value = null
        statusError.value =
            err instanceof ApiError
                ? err.message
                : 'Gagal memeriksa status tautan.'
    } finally {
        if (currentSeq === statusCheckSeq) checkingStatus.value = false
    }
}

async function handleResolve(silent = false) {
    touched.value = true
    if (!silent) {
        clearFeedback()
        resolved.value = null
        unlocked.value = null
        unlockPassword.value = ''
        showUnlockPassword.value = false
        linkStatus.value = null
        statusCheckSeq += 1
        checkingStatus.value = false
    }

    const code = extractedCode.value
    if (!code) {
        errorMessage.value = 'Masukkan kode atau link pendek terlebih dahulu.'
        return
    }

    const check = validateAliasFormat(code)
    if (!check.valid) {
        errorMessage.value = 'Format kode tidak valid.'
        return
    }

    if (!silent) loading.value = true
    try {
        const data = await resolveShortUrlApi(check.normalizedAlias)
        resolved.value = data
        clearFeedback()
        if (!silent && !data.isExpired && !data.hasPassword) {
            void runStatusCheck(data.code)
        }
    } catch (err) {
        if (!silent) {
            resolved.value = null
            linkStatus.value = null
            errorMessage.value =
                err instanceof ApiError
                    ? err.message
                    : 'Link tidak dapat diperiksa saat ini.'
        }
    } finally {
        if (!silent) loading.value = false
    }
}

async function copyShortLink() {
    if (!resolved.value) return
    try {
        if (navigator.clipboard?.writeText) {
            await navigator.clipboard.writeText(resolvedFullShortUrl.value)
        } else {
            const textarea = document.createElement('textarea')
            textarea.value = resolvedFullShortUrl.value
            textarea.style.position = 'fixed'
            textarea.style.opacity = '0'
            document.body.appendChild(textarea)
            textarea.select()
            document.execCommand('copy')
            document.body.removeChild(textarea)
        }
        copied.value = true
        if (copiedTimer) clearTimeout(copiedTimer)
        copiedTimer = setTimeout(() => {
            copied.value = false
        }, 1800)
    } catch {
        errorMessage.value = 'Gagal menyalin link.'
    }
}

async function handleUnlock() {
    if (!resolved.value || isInactive.value || isExpired.value || unlocking.value) return
    const trimmed = unlockPassword.value.trim()
    if (!trimmed) {
        unlockError.value = 'Masukkan password terlebih dahulu.'
        return
    }

    unlocking.value = true
    unlockError.value = ''
    try {
        const res = await unlockShortUrlApi(resolved.value.code, trimmed)
        unlocked.value = res
        resolved.value = {
            ...resolved.value,
            clicks: res.clicks,
        }
        unlockPassword.value = ''
        showUnlockPassword.value = false
        emit('redirected', res.code)
    } catch (err) {
        unlockError.value =
            err instanceof ApiError
                ? err.message
                : 'Gagal membuka tautan berpassword.'
    } finally {
        unlocking.value = false
    }
}

function handleRedirectClick() {
    if (
        !resolved.value ||
        isUnsafe.value ||
        isInactive.value ||
        isExpired.value ||
        isLocked.value
    )
        return
    if (unlocked.value) return
    emit('redirected', resolved.value.code)
    if (refreshTimer) clearTimeout(refreshTimer)
    refreshTimer = setTimeout(() => {
        void handleResolve(true)
    }, 650)
}
</script>

<template>
    <div class="space-y-4">
        <form novalidate @submit.prevent="handleResolve(false)">
            <div
                class="flex flex-col gap-2 rounded-2xl border bg-white p-2 shadow-sm transition focus-within:ring-4 sm:flex-row sm:items-center"
                :class="
                    showFormatError
                        ? 'border-red-400 focus-within:border-red-500 focus-within:ring-red-500/15'
                        : 'border-slate-200 focus-within:border-primary focus-within:ring-primary/10'
                "
            >
                <div class="flex min-w-0 flex-1 items-center gap-2.5 px-2.5">
                    <svg class="h-5 w-5 shrink-0 text-slate-400" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <circle cx="11" cy="11" r="8" />
                        <path d="m21 21-4.3-4.3" />
                    </svg>
                    <input
                        id="resolve-code-input"
                        v-model="codeInput"
                        type="text"
                        name="resolveCode"
                        placeholder="Tempel link pendek atau kode (contoh: promo)"
                        class="w-full min-w-0 bg-transparent py-2.5 text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none sm:text-base"
                        :aria-invalid="showFormatError"
                        @blur="touched = true"
                        @input="clearFeedback"
                    />
                </div>
                <button
                    type="submit"
                    class="cursor-pointer rounded-xl bg-primary px-6 py-3 text-sm font-semibold text-white transition hover:bg-primary-hover disabled:cursor-not-allowed disabled:opacity-60"
                    :disabled="loading"
                >
                    {{ loading ? 'Memeriksa...' : 'Cek Tujuan' }}
                </button>
            </div>
        </form>

        <p v-if="errorMessage" role="alert" class="rounded-xl border border-red-200 bg-red-50 px-4 py-2.5 text-sm text-red-700">
            {{ errorMessage }}
        </p>

        <section
            v-if="resolved"
            role="status"
            class="space-y-3 rounded-2xl border p-5 shadow-sm transition-colors"
            :class="cardToneClass"
        >
            <div class="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
                <div class="min-w-0 space-y-1.5">
                    <div class="flex flex-wrap items-center gap-2">
                        <span
                            v-if="isInactive"
                            class="inline-flex items-center gap-1.5 rounded-full border border-slate-300 bg-slate-100 px-2.5 py-0.5 text-xs font-semibold text-slate-700"
                        >
                            <span class="h-1.5 w-1.5 rounded-full bg-slate-500" aria-hidden="true" />
                            Nonaktif
                        </span>
                        <span
                            v-else-if="isExpired"
                            class="inline-flex items-center gap-1.5 rounded-full border border-red-200 bg-red-50 px-2.5 py-0.5 text-xs font-semibold text-red-700"
                        >
                            <span class="h-1.5 w-1.5 rounded-full bg-red-500" aria-hidden="true" />
                            Kedaluwarsa
                        </span>
                        <span
                            v-else-if="isLocked"
                            class="inline-flex items-center gap-1.5 rounded-full border border-indigo-200 bg-indigo-50 px-2.5 py-0.5 text-xs font-semibold text-indigo-700"
                        >
                            <svg class="h-3 w-3" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                <rect x="3" y="11" width="18" height="11" rx="2" ry="2" />
                                <path d="M7 11V7a5 5 0 0 1 10 0v4" />
                            </svg>
                            Dilindungi password
                        </span>
                        <span
                            v-else-if="unlocked"
                            class="inline-flex items-center gap-1.5 rounded-full border border-emerald-200 bg-emerald-50 px-2.5 py-0.5 text-xs font-semibold text-emerald-800"
                        >
                            <svg class="h-3 w-3" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                <rect x="3" y="11" width="18" height="11" rx="2" ry="2" />
                                <path d="M7 11V7a5 5 0 0 1 9.9-1" />
                            </svg>
                            Terbuka
                        </span>
                        <span
                            v-else-if="checkingStatus"
                            class="inline-flex items-center gap-1.5 rounded-full border border-slate-200 bg-white px-2.5 py-0.5 text-xs font-medium text-slate-600"
                        >
                            <span class="h-3 w-3 animate-spin rounded-full border-2 border-primary/30 border-t-primary" aria-hidden="true" />
                            Memeriksa status...
                        </span>
                        <LinkStatusBadge
                            v-else-if="linkStatus"
                            :status="linkStatus.status"
                            :http-status="linkStatus.httpStatus"
                            :response-time-ms="linkStatus.responseTimeMs"
                            :checked-at="linkStatus.checkedAt"
                            :error="linkStatus.error"
                        />
                        <span
                            v-else-if="statusError"
                            class="inline-flex items-center gap-1.5 rounded-full border border-slate-200 bg-slate-100 px-2.5 py-0.5 text-xs font-medium text-slate-600"
                        >
                            Status belum tersedia
                        </span>

                        <span class="rounded-full bg-slate-100 px-2.5 py-0.5 text-xs font-medium text-slate-600">
                            {{ resolved.clicks }} klik
                        </span>

                        <span
                            v-if="resolved.expiresAt && !isExpired"
                            class="rounded-full border border-amber-200 bg-amber-50 px-2.5 py-0.5 text-xs font-medium text-amber-800"
                        >
                            Aktif hingga {{ formatExpirationDate(resolved.expiresAt) }}
                        </span>

                        <span
                            v-if="linkStatus && !checkingStatus"
                            class="rounded-full bg-white/80 px-2.5 py-0.5 font-mono text-xs text-slate-500 ring-1 ring-slate-200/70"
                        >
                            {{ linkStatus.responseTimeMs }} ms
                        </span>

                        <span
                            v-if="linkStatus?.redirected && !checkingStatus"
                            class="rounded-full bg-amber-100/80 px-2.5 py-0.5 text-xs font-medium text-amber-800"
                        >
                            {{ linkStatus.redirectCount }} redirect
                        </span>
                    </div>

                    <p class="truncate text-xl font-bold text-slate-900">
                        {{ isLocked ? `/s/${resolved.code}` : displayHost }}
                    </p>
                    <p
                        v-if="!isLocked"
                        class="truncate font-mono text-xs text-slate-500"
                        :title="displayNormalizedUrl"
                    >
                        {{ displayNormalizedUrl }}
                    </p>
                    <p
                        v-else
                        class="text-xs text-slate-600"
                    >
                        Masukkan password untuk melihat tujuan dan membuka tautan ini.
                    </p>
                    <p
                        v-if="showFinalUrl && linkStatus?.finalUrl"
                        class="truncate font-mono text-xs text-slate-600"
                        :title="linkStatus.finalUrl"
                    >
                        Tujuan akhir: {{ linkStatus.finalUrl }}
                    </p>
                </div>

                <div class="flex shrink-0 flex-wrap items-center gap-2">
                    <button
                        v-if="!isExpired && !isLocked && !unlocked"
                        type="button"
                        class="cursor-pointer rounded-xl border border-slate-200 bg-white px-3.5 py-2.5 text-xs font-semibold text-slate-700 transition hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-60"
                        :disabled="checkingStatus"
                        @click="runStatusCheck(resolved.code)"
                    >
                        {{ checkingStatus ? 'Mengecek...' : 'Cek Ulang' }}
                    </button>
                    <button
                        type="button"
                        class="cursor-pointer rounded-xl border border-slate-200 bg-white px-4 py-2.5 text-xs font-semibold text-slate-700 transition hover:bg-slate-50"
                        @click="copyShortLink"
                    >
                        {{ copied ? 'Tersalin!' : 'Salin' }}
                    </button>
                    <span
                        v-if="isInactive"
                        class="cursor-not-allowed rounded-xl bg-slate-200 px-5 py-2.5 text-xs font-semibold text-slate-700"
                    >
                        Nonaktif
                    </span>
                    <span
                        v-else-if="isExpired"
                        class="cursor-not-allowed rounded-xl bg-red-100 px-5 py-2.5 text-xs font-semibold text-red-700"
                    >
                        Kedaluwarsa
                    </span>
                    <span
                        v-else-if="isUnsafe"
                        class="cursor-not-allowed rounded-xl bg-red-100 px-5 py-2.5 text-xs font-semibold text-red-700"
                    >
                        Diblokir
                    </span>
                    <a
                        v-else-if="!isLocked"
                        :href="activeOpenUrl"
                        target="_blank"
                        rel="noopener noreferrer"
                        class="rounded-xl bg-primary px-5 py-2.5 text-xs font-semibold text-white shadow-sm shadow-primary/25 transition hover:bg-primary-hover"
                        @click="handleRedirectClick"
                    >
                        {{ unlocked ? 'Kunjungi Tujuan' : 'Buka Tautan' }}
                    </a>
                </div>
            </div>

            <form
                v-if="isLocked"
                class="space-y-2 rounded-xl border border-indigo-200/80 bg-white/80 p-3"
                novalidate
                @submit.prevent="handleUnlock"
            >
                <div class="flex flex-col gap-2 sm:flex-row sm:items-center">
                    <div class="relative min-w-0 flex-1">
                        <input
                            id="unlock-password-input"
                            v-model="unlockPassword"
                            :type="showUnlockPassword ? 'text' : 'password'"
                            autocomplete="off"
                            placeholder="Masukkan password tautan"
                            class="w-full rounded-lg border border-slate-200 bg-white py-2 pr-10 pl-3 text-sm text-slate-900 placeholder:text-slate-400 focus:border-primary focus:outline-none focus:ring-2 focus:ring-primary/15"
                            @input="unlockError = ''"
                        />
                        <button
                            type="button"
                            class="absolute inset-y-0 right-0 flex cursor-pointer items-center px-3 text-slate-400 hover:text-slate-700"
                            :aria-label="showUnlockPassword ? 'Sembunyikan password' : 'Tampilkan password'"
                            @click="showUnlockPassword = !showUnlockPassword"
                        >
                            <svg v-if="showUnlockPassword" class="h-4 w-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                                <path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z" />
                                <circle cx="12" cy="12" r="3" />
                            </svg>
                            <svg v-else class="h-4 w-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                                <path d="M17.94 17.94A10.94 10.94 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94" />
                                <path d="M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19" />
                                <line x1="1" y1="1" x2="23" y2="23" />
                            </svg>
                        </button>
                    </div>
                    <button
                        type="submit"
                        class="cursor-pointer rounded-lg bg-primary px-4 py-2 text-xs font-semibold text-white transition hover:bg-primary-hover disabled:cursor-not-allowed disabled:opacity-60"
                        :disabled="unlocking"
                    >
                        {{ unlocking ? 'Memeriksa...' : 'Buka Kunci' }}
                    </button>
                </div>
                <p v-if="unlockError" role="alert" class="text-xs text-danger">
                    {{ unlockError }}
                </p>
            </form>

            <p
                v-if="isInactive"
                class="rounded-xl border border-slate-300 bg-slate-100/90 px-3.5 py-2 text-xs text-slate-700"
            >
                Tautan ini sedang dinonaktifkan oleh pemilik atau administrator dan sementara tidak mengarahkan pengunjung.
            </p>
            <p
                v-else-if="isExpired"
                class="rounded-xl border border-red-200 bg-red-50/90 px-3.5 py-2 text-xs text-red-700"
            >
                Tautan ini sudah kedaluwarsa pada {{ formatExpirationDate(resolved.expiresAt) }} dan tidak lagi mengarahkan pengunjung.
            </p>
            <p
                v-else-if="linkStatus?.error && !checkingStatus"
                class="rounded-xl border px-3.5 py-2 text-xs"
                :class="
                    linkStatus.status === 'redirect' || linkStatus.status === 'timeout'
                        ? 'border-amber-200 bg-amber-50/90 text-amber-800'
                        : 'border-red-200 bg-red-50/90 text-red-700'
                "
            >
                {{ linkStatus.error }}
            </p>
            <p
                v-else-if="statusError && !checkingStatus"
                class="rounded-xl border border-slate-200 bg-white/80 px-3.5 py-2 text-xs text-slate-600"
            >
                {{ statusError }}
            </p>
        </section>
    </div>
</template>
