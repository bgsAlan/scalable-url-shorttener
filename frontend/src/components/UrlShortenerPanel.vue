<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
    ApiError,
    checkShortAliasApi,
    createShortUrlApi,
    deleteShortUrlApi,
    generateShortCodeApi,
    getGuestQuotaApi,
    listShortUrlsApi,
    type AliasCheckApiResponse,
    type GuestQuota,
    type ShortCodeMode,
    type ShortUrlItem,
    type ShortUrlSummary,
    type User,
} from '../lib/api'
import {
    DEFAULT_CODE_LENGTH,
    MAX_ALIAS_LENGTH,
    MIN_ALIAS_LENGTH,
    buildShortUrl,
    generateRandomCode,
    getShortBaseUrl,
    loadGuestHistory,
    saveGuestHistory,
    validateAliasFormat,
    validateOriginalUrl,
} from '../lib/shortener'

const props = withDefaults(
    defineProps<{
        currentUser?: User | null
    }>(),
    {
        currentUser: null,
    },
)

const emit = defineEmits<{
    'go-login': []
}>()

const isAuthenticated = computed(() => Boolean(props.currentUser))
const isAdmin = computed(() => props.currentUser?.role === 'admin')

const guestQuota = ref<GuestQuota>({
    limited: true,
    limit: 5,
    used: 0,
    remaining: 5,
})
const loadingGuestQuota = ref(false)
const isGuestLimitReached = computed(
    () =>
        !isAuthenticated.value &&
        guestQuota.value.limited &&
        guestQuota.value.remaining <= 0,
)
const guestQuotaPercent = computed(() => {
    if (!guestQuota.value.limit) return 0
    return Math.min(
        100,
        Math.round((guestQuota.value.used / guestQuota.value.limit) * 100),
    )
})

const links = ref<ShortUrlItem[]>([])
const serverSummary = ref<ShortUrlSummary>({
    total: 0,
    auto: 0,
    custom: 0,
    clicks: 0,
})
const loadingLinks = ref(false)
const listError = ref('')
const deletingId = ref<string | null>(null)

const originalUrl = ref('')
const urlTouched = ref(false)
const mode = ref<ShortCodeMode>('auto')
const codeLength = ref<number>(DEFAULT_CODE_LENGTH)
const previewCode = ref<string>(generateRandomCode(DEFAULT_CODE_LENGTH))
const loadingPreview = ref(false)
const customAlias = ref('')
const aliasTouched = ref(false)
const simulateCollisions = ref(false)

const checkingAlias = ref(false)
const aliasCheckResult = ref<AliasCheckApiResponse | null>(null)
const aliasCheckError = ref('')

const submitting = ref(false)
const formError = ref('')
const formCollision = ref(false)
const formSuggestions = ref<string[]>([])
const lastCreated = ref<ShortUrlItem | null>(null)
const lastCreatedRetryLog = ref<string[]>([])

const searchQuery = ref('')
const modeFilter = ref<'' | ShortCodeMode>('')
const adminScope = ref<'' | 'all'>('')
const copiedKey = ref<string | null>(null)
const confirmDeleteId = ref<string | null>(null)
const pasteHint = ref('')

const shortBaseUrl = computed(() => getShortBaseUrl())
const shortDomainPrefix = computed(() => `${shortBaseUrl.value}/`)

const urlValidation = computed(() => validateOriginalUrl(originalUrl.value))
const showUrlError = computed(
    () =>
        (urlTouched.value || originalUrl.value.trim().length > 0) &&
        !urlValidation.value.valid &&
        Boolean(originalUrl.value.trim()),
)

const aliasFormat = computed(() => validateAliasFormat(customAlias.value))
const showAliasFeedback = computed(
    () =>
        mode.value === 'custom' &&
        (aliasTouched.value || customAlias.value.trim().length > 0) &&
        Boolean(customAlias.value.trim()),
)

const activePreviewCode = computed(() => {
    if (mode.value === 'custom') {
        return customAlias.value.trim() || 'alias-anda'
    }
    return previewCode.value
})
const activePreviewUrl = computed(() => buildShortUrl(activePreviewCode.value))

const stats = computed<ShortUrlSummary>(() => {
    if (isAuthenticated.value) {
        return serverSummary.value
    }
    let auto = 0
    let custom = 0
    let clicks = 0
    for (const item of links.value) {
        if (item.mode === 'custom') custom += 1
        else auto += 1
        clicks += item.clicks ?? 0
    }
    return {
        total: links.value.length,
        auto,
        custom,
        clicks,
    }
})

const filteredLinks = computed(() => {
    if (isAuthenticated.value) {
        return links.value
    }
    const query = searchQuery.value.trim().toLowerCase()
    return links.value.filter((item) => {
        if (modeFilter.value && item.mode !== modeFilter.value) return false
        if (!query) return true
        return (
            item.code.toLowerCase().includes(query) ||
            item.originalUrl.toLowerCase().includes(query)
        )
    })
})

let aliasCheckTimer: ReturnType<typeof setTimeout> | null = null
let aliasCheckSeq = 0
let searchTimer: ReturnType<typeof setTimeout> | null = null
let copiedTimer: ReturnType<typeof setTimeout> | null = null
let refreshAfterClickTimer: ReturnType<typeof setTimeout> | null = null

onMounted(() => {
    void refreshPreviewCode()
    if (isAuthenticated.value) {
        void loadServerLinks()
    } else {
        links.value = loadGuestHistory()
        void loadGuestQuota()
    }
})

onBeforeUnmount(() => {
    if (aliasCheckTimer) clearTimeout(aliasCheckTimer)
    if (searchTimer) clearTimeout(searchTimer)
    if (copiedTimer) clearTimeout(copiedTimer)
    if (refreshAfterClickTimer) clearTimeout(refreshAfterClickTimer)
})

watch(
    () => props.currentUser?.id,
    () => {
        listError.value = ''
        confirmDeleteId.value = null
        adminScope.value = ''
        if (isAuthenticated.value) {
            void loadServerLinks()
        } else {
            links.value = loadGuestHistory()
            void loadGuestQuota()
        }
    },
)

watch(codeLength, () => {
    void refreshPreviewCode()
})

watch(customAlias, (raw) => {
    if (mode.value !== 'custom') return
    scheduleAliasCheck(raw)
})

watch(searchQuery, () => {
    if (!isAuthenticated.value) return
    if (searchTimer) clearTimeout(searchTimer)
    searchTimer = setTimeout(() => {
        void loadServerLinks()
    }, 250)
})

watch([modeFilter, adminScope], () => {
    if (!isAuthenticated.value) return
    void loadServerLinks()
})

function clearFormFeedback() {
    formError.value = ''
    formCollision.value = false
    formSuggestions.value = []
    pasteHint.value = ''
}

function scheduleAliasCheck(raw: string) {
    if (aliasCheckTimer) clearTimeout(aliasCheckTimer)
    aliasCheckError.value = ''
    const trimmed = raw.trim()

    if (!trimmed) {
        checkingAlias.value = false
        aliasCheckResult.value = null
        return
    }

    const format = validateAliasFormat(trimmed)
    if (!format.valid) {
        checkingAlias.value = false
        aliasCheckResult.value = {
            alias: format.normalizedAlias,
            available: false,
            status: 'invalid',
            error: format.error,
        }
        return
    }

    checkingAlias.value = true
    const currentSeq = ++aliasCheckSeq
    aliasCheckTimer = setTimeout(async () => {
        try {
            const res = await checkShortAliasApi(trimmed)
            if (currentSeq !== aliasCheckSeq) return
            aliasCheckResult.value = res
        } catch (err) {
            if (currentSeq !== aliasCheckSeq) return
            aliasCheckResult.value = null
            aliasCheckError.value =
                err instanceof ApiError
                    ? err.message
                    : 'Gagal memeriksa ketersediaan alias di server.'
        } finally {
            if (currentSeq === aliasCheckSeq) {
                checkingAlias.value = false
            }
        }
    }, 300)
}

async function loadGuestQuota() {
    if (isAuthenticated.value) return
    loadingGuestQuota.value = true
    try {
        const res = await getGuestQuotaApi()
        guestQuota.value = res
    } catch {
        // Biarkan state kuota lokal apa adanya jika server sementara tidak terjangkau
    } finally {
        loadingGuestQuota.value = false
    }
}

async function refreshPreviewCode() {
    loadingPreview.value = true
    try {
        const res = await generateShortCodeApi(codeLength.value)
        previewCode.value = res.code
    } catch {
        // Fallback lokal agar preview tetap muncul jika server sementara belum siap
        previewCode.value = generateRandomCode(codeLength.value)
    } finally {
        loadingPreview.value = false
    }
}

async function loadServerLinks() {
    if (!isAuthenticated.value) return
    loadingLinks.value = true
    listError.value = ''
    try {
        const res = await listShortUrlsApi({
            search: searchQuery.value,
            mode: modeFilter.value,
            scope: isAdmin.value ? adminScope.value : '',
        })
        links.value = res.urls
        serverSummary.value = res.summary
    } catch (err) {
        listError.value =
            err instanceof ApiError
                ? err.message
                : 'Gagal memuat daftar short URL dari server.'
    } finally {
        loadingLinks.value = false
    }
}

function switchMode(nextMode: ShortCodeMode) {
    mode.value = nextMode
    clearFormFeedback()
    if (nextMode === 'auto') {
        void refreshPreviewCode()
    } else if (customAlias.value.trim()) {
        scheduleAliasCheck(customAlias.value)
    }
}

function regeneratePreviewCode() {
    clearFormFeedback()
    void refreshPreviewCode()
}

function applyUrlSuggestion(suggested: string) {
    originalUrl.value = suggested
    urlTouched.value = true
    clearFormFeedback()
}

function applySuggestedAlias(alias: string) {
    mode.value = 'custom'
    customAlias.value = alias
    aliasTouched.value = true
    clearFormFeedback()
    scheduleAliasCheck(alias)
}

function switchToAutoFromCollision() {
    mode.value = 'auto'
    clearFormFeedback()
    void refreshPreviewCode()
}

function clearOriginalUrl() {
    originalUrl.value = ''
    urlTouched.value = false
    clearFormFeedback()
}

async function handlePasteUrl() {
    pasteHint.value = ''
    try {
        if (!navigator.clipboard?.readText) {
            pasteHint.value = 'Browser tidak mendukung tempel otomatis. Tekan Ctrl+V.'
            return
        }
        const text = (await navigator.clipboard.readText()).trim()
        if (!text) {
            pasteHint.value = 'Clipboard masih kosong.'
            return
        }
        originalUrl.value = text
        urlTouched.value = true
        clearFormFeedback()
    } catch {
        pasteHint.value = 'Izin clipboard ditolak. Tempel URL secara manual.'
    }
}

async function handleSubmit() {
    urlTouched.value = true
    if (mode.value === 'custom') {
        aliasTouched.value = true
    }
    clearFormFeedback()
    lastCreated.value = null
    lastCreatedRetryLog.value = []

    if (isGuestLimitReached.value) {
        formError.value =
            'Batas generate untuk Guest telah tercapai (maksimal 5 kali). Silakan masuk atau daftar akun untuk membuat short URL tanpa batas.'
        return
    }

    if (!urlValidation.value.valid) {
        formError.value = urlValidation.value.error
        return
    }

    if (mode.value === 'custom') {
        if (!customAlias.value.trim()) {
            formError.value = 'Custom alias wajib diisi jika mode Custom Alias dipilih.'
            return
        }
        if (!aliasFormat.value.valid) {
            formError.value = aliasFormat.value.error
            return
        }
    }

    submitting.value = true
    try {
        const res = await createShortUrlApi({
            originalUrl: originalUrl.value.trim(),
            mode: mode.value,
            customAlias: mode.value === 'custom' ? customAlias.value.trim() : undefined,
            codeLength: codeLength.value,
            preferredCode: mode.value === 'auto' ? previewCode.value : undefined,
            simulateCollisions:
                mode.value === 'auto' ? simulateCollisions.value : false,
        })

        lastCreated.value = res.url
        lastCreatedRetryLog.value = res.retryLog ?? []
        if (res.guestQuota) {
            guestQuota.value = res.guestQuota
        }

        if (isAuthenticated.value) {
            await loadServerLinks()
        } else {
            links.value = [res.url, ...links.value]
            saveGuestHistory(links.value)
        }

        originalUrl.value = ''
        urlTouched.value = false
        customAlias.value = ''
        aliasTouched.value = false
        aliasCheckResult.value = null
        aliasCheckError.value = ''
        void refreshPreviewCode()
    } catch (err) {
        if (err instanceof ApiError) {
            formError.value = err.message
            formCollision.value = Boolean(err.collision)
            formSuggestions.value = err.suggestions ?? []
            if (err.guestQuota) {
                guestQuota.value = err.guestQuota
            }
            if (err.collision && mode.value === 'custom' && err.suggestions) {
                aliasCheckResult.value = {
                    alias: customAlias.value.trim(),
                    available: false,
                    status: err.reason === 'reserved' ? 'reserved' : 'taken',
                    error: err.message,
                    suggestions: err.suggestions,
                }
            }
            return
        }
        formError.value = 'Gagal terhubung ke server.'
    } finally {
        submitting.value = false
    }
}

async function copyShortUrl(code: string, key: string) {
    const fullUrl = buildShortUrl(code)
    try {
        if (navigator.clipboard?.writeText) {
            await navigator.clipboard.writeText(fullUrl)
        } else {
            const textarea = document.createElement('textarea')
            textarea.value = fullUrl
            textarea.style.position = 'fixed'
            textarea.style.opacity = '0'
            document.body.appendChild(textarea)
            textarea.select()
            document.execCommand('copy')
            document.body.removeChild(textarea)
        }
        copiedKey.value = key
        if (copiedTimer) clearTimeout(copiedTimer)
        copiedTimer = setTimeout(() => {
            copiedKey.value = null
        }, 1800)
    } catch {
        formError.value = 'Gagal menyalin URL ke clipboard.'
    }
}

function handleShortLinkClick(item: ShortUrlItem) {
    // Redirect /s/{code} menaikkan click di server; refresh data sebentar setelahnya
    if (isAuthenticated.value) {
        if (refreshAfterClickTimer) clearTimeout(refreshAfterClickTimer)
        refreshAfterClickTimer = setTimeout(() => {
            void loadServerLinks()
        }, 600)
    } else {
        const target = links.value.find((link) => link.id === item.id)
        if (target) {
            target.clicks = (target.clicks ?? 0) + 1
            saveGuestHistory(links.value)
        }
    }
}

async function deleteLink(id: string) {
    if (!isAuthenticated.value) {
        links.value = links.value.filter((item) => item.id !== id)
        saveGuestHistory(links.value)
        confirmDeleteId.value = null
        if (lastCreated.value?.id === id) {
            lastCreated.value = null
            lastCreatedRetryLog.value = []
        }
        return
    }

    deletingId.value = id
    listError.value = ''
    try {
        await deleteShortUrlApi(id)
        confirmDeleteId.value = null
        if (lastCreated.value?.id === id) {
            lastCreated.value = null
            lastCreatedRetryLog.value = []
        }
        await loadServerLinks()
    } catch (err) {
        listError.value =
            err instanceof ApiError
                ? err.message
                : 'Gagal menghapus short URL dari server.'
    } finally {
        deletingId.value = null
    }
}

function formatDate(value: string): string {
    const date = new Date(value)
    if (Number.isNaN(date.getTime())) return '-'
    return new Intl.DateTimeFormat('id-ID', {
        dateStyle: 'medium',
        timeStyle: 'short',
    }).format(date)
}

function truncateUrl(url: string, max = 56): string {
    if (url.length <= max) return url
    return `${url.slice(0, max)}...`
}
</script>

<template>
    <div class="space-y-6">
        <!-- Info Status Koneksi Backend -->
        <div
            class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-emerald-200 bg-emerald-50/70 px-4 py-2.5 text-xs text-emerald-900"
        >
            <span v-if="isAuthenticated">
                <strong>Terhubung ke Backend API:</strong> semua tautan disimpan di
                PostgreSQL dan redirect berjalan lewat
                <code class="rounded bg-emerald-100 px-1 py-0.5 font-mono text-[11px]">/s/{kode}</code>.
            </span>
            <span v-else>
                <strong>Mode Guest (Terhubung ke API):</strong> pembuatan link, cek alias,
                dan redirect
                <code class="rounded bg-emerald-100 px-1 py-0.5 font-mono text-[11px]">/s/{kode}</code>
                langsung ke PostgreSQL. Riwayat tamu hanya disimpan di browser ini.
            </span>
            <span
                class="rounded-full border border-emerald-200 bg-white px-2 py-0.5 font-medium text-emerald-700"
            >
                API Aktif
            </span>
        </div>

        <!-- Info Kuota Guest (Maks. 5 Generate) -->
        <div
            v-if="!isAuthenticated"
            class="space-y-2.5 rounded-xl border p-4"
            :class="
                isGuestLimitReached
                    ? 'border-red-200 bg-red-50/70'
                    : guestQuota.remaining === 1
                      ? 'border-amber-200 bg-amber-50/70'
                      : 'border-indigo-200 bg-indigo-50/60'
            "
        >
            <div class="flex flex-wrap items-center justify-between gap-2">
                <div>
                    <p
                        class="text-sm font-semibold"
                        :class="
                            isGuestLimitReached
                                ? 'text-red-900'
                                : guestQuota.remaining === 1
                                  ? 'text-amber-900'
                                  : 'text-indigo-950'
                        "
                    >
                        Kuota Generate Guest
                    </p>
                    <p
                        class="text-xs"
                        :class="
                            isGuestLimitReached
                                ? 'text-red-700'
                                : guestQuota.remaining === 1
                                  ? 'text-amber-800'
                                  : 'text-indigo-800'
                        "
                    >
                        <template v-if="loadingGuestQuota">
                            Memeriksa sisa kuota...
                        </template>
                        <template v-else-if="isGuestLimitReached">
                            Batas 5/5 telah tercapai. Masuk atau daftar akun untuk
                            membuat short URL tanpa batas.
                        </template>
                        <template v-else>
                            Terpakai <strong>{{ guestQuota.used }}</strong> dari
                            <strong>{{ guestQuota.limit }}</strong> — tersisa
                            <strong>{{ guestQuota.remaining }}</strong> kali generate.
                        </template>
                    </p>
                </div>

                <button
                    v-if="isGuestLimitReached"
                    type="button"
                    class="cursor-pointer rounded-lg bg-primary px-3.5 py-2 text-xs font-medium text-white transition hover:bg-primary-hover"
                    @click="emit('go-login')"
                >
                    Masuk / Daftar
                </button>
                <span
                    v-else
                    class="rounded-full border px-2.5 py-0.5 font-mono text-xs font-semibold"
                    :class="
                        guestQuota.remaining === 1
                            ? 'border-amber-300 bg-white text-amber-800'
                            : 'border-indigo-200 bg-white text-indigo-700'
                    "
                >
                    {{ guestQuota.remaining }}/{{ guestQuota.limit }}
                </span>
            </div>

            <div class="h-2 w-full overflow-hidden rounded-full bg-white/80">
                <div
                    class="h-full rounded-full transition-all duration-300"
                    :class="
                        isGuestLimitReached
                            ? 'bg-danger'
                            : guestQuota.remaining === 1
                              ? 'bg-amber-500'
                              : 'bg-primary'
                    "
                    :style="{ width: `${guestQuotaPercent}%` }"
                />
            </div>
        </div>

        <!-- Form Utama URL Shortening -->
        <form
            class="space-y-5 rounded-xl border border-slate-200 bg-slate-50/60 p-4 sm:p-5"
            novalidate
            @submit.prevent="handleSubmit"
        >
            <div>
                <h2 class="text-base font-semibold text-slate-900">
                    Perpendek URL Baru
                </h2>
                <p class="mt-0.5 text-xs text-slate-500">
                    Masukkan URL tujuan, lalu pilih generate short code otomatis atau
                    custom alias.
                </p>
            </div>

            <!-- 1. Input Original URL + Validasi -->
            <div>
                <div class="mb-1.5 flex items-center justify-between gap-2">
                    <label for="original-url-input" class="form-label mb-0">
                        Original URL
                    </label>
                    <div class="flex items-center gap-2">
                        <button
                            type="button"
                            class="cursor-pointer text-xs font-medium text-primary hover:text-primary-hover hover:underline"
                            @click="handlePasteUrl"
                        >
                            Tempel
                        </button>
                        <button
                            v-if="originalUrl"
                            type="button"
                            class="cursor-pointer text-xs font-medium text-slate-500 hover:text-slate-700 hover:underline"
                            @click="clearOriginalUrl"
                        >
                            Bersihkan
                        </button>
                    </div>
                </div>

                <div class="relative">
                    <input
                        id="original-url-input"
                        v-model="originalUrl"
                        type="url"
                        name="originalUrl"
                        inputmode="url"
                        autocomplete="url"
                        placeholder="https://contoh.com/artikel/panduan-lengkap-url-shortener"
                        class="form-input pr-10"
                        :class="{
                            'form-input-error': showUrlError,
                            'border-emerald-500 focus:border-emerald-500 focus:ring-emerald-500/20':
                                originalUrl.trim() && urlValidation.valid,
                        }"
                        :aria-invalid="showUrlError"
                        @blur="urlTouched = true"
                        @input="clearFormFeedback"
                    />

                    <span
                        v-if="originalUrl.trim() && urlValidation.valid"
                        class="pointer-events-none absolute inset-y-0 right-0 flex items-center pr-3 text-emerald-600"
                        title="URL valid"
                    >
                        <svg
                            class="h-4 w-4"
                            viewBox="0 0 20 20"
                            fill="currentColor"
                            aria-hidden="true"
                        >
                            <path
                                fill-rule="evenodd"
                                d="M16.704 4.153a.75.75 0 0 1 .143 1.052l-8 10.5a.75.75 0 0 1-1.127.075l-4.5-4.5a.75.75 0 0 1 1.06-1.06l3.894 3.893 7.48-9.817a.75.75 0 0 1 1.05-.143Z"
                                clip-rule="evenodd"
                            />
                        </svg>
                    </span>
                    <span
                        v-else-if="showUrlError"
                        class="pointer-events-none absolute inset-y-0 right-0 flex items-center pr-3 text-danger"
                        title="URL tidak valid"
                    >
                        <svg
                            class="h-4 w-4"
                            viewBox="0 0 20 20"
                            fill="currentColor"
                            aria-hidden="true"
                        >
                            <path
                                fill-rule="evenodd"
                                d="M18 10a8 8 0 1 1-16 0 8 8 0 0 1 16 0Zm-8-5a.75.75 0 0 1 .75.75v4.5a.75.75 0 0 1-1.5 0v-4.5A.75.75 0 0 1 10 5Zm0 10a1 1 0 1 0 0-2 1 1 0 0 0 0 2Z"
                                clip-rule="evenodd"
                            />
                        </svg>
                    </span>
                </div>

                <p v-if="pasteHint" class="mt-1.5 text-xs text-slate-500">
                    {{ pasteHint }}
                </p>

                <div
                    v-else-if="originalUrl.trim() && urlValidation.valid"
                    class="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-emerald-700"
                >
                    <span class="font-medium">URL valid</span>
                    <span class="text-slate-400">·</span>
                    <span class="text-slate-600">
                        Domain: <strong>{{ urlValidation.hostname }}</strong>
                    </span>
                    <span class="text-slate-400">·</span>
                    <span class="uppercase text-slate-500">
                        {{ urlValidation.protocol.replace(':', '') }}
                    </span>
                </div>

                <div
                    v-else-if="showUrlError"
                    class="mt-1.5 flex flex-wrap items-center gap-2"
                >
                    <p class="form-error-text mt-0">
                        {{ urlValidation.error }}
                    </p>
                    <button
                        v-if="urlValidation.suggestion"
                        type="button"
                        class="cursor-pointer rounded-md border border-indigo-200 bg-indigo-50 px-2 py-0.5 text-xs font-medium text-primary hover:bg-indigo-100"
                        @click="applyUrlSuggestion(urlValidation.suggestion)"
                    >
                        Gunakan {{ urlValidation.suggestion }}
                    </button>
                </div>

                <p v-else class="mt-1.5 text-xs text-slate-500">
                    Mendukung protokol <code class="font-mono">http://</code> dan
                    <code class="font-mono">https://</code> (maks. 2.048 karakter).
                </p>
            </div>

            <!-- 2. Pilihan Mode: Generate Short Code vs Custom Alias -->
            <div class="space-y-3">
                <span class="form-label mb-0">Mode Short Code</span>
                <div
                    role="tablist"
                    aria-label="Pilih mode short code"
                    class="grid grid-cols-2 rounded-xl bg-slate-200/70 p-1"
                >
                    <button
                        type="button"
                        role="tab"
                        :aria-selected="mode === 'auto'"
                        class="tab-btn"
                        :class="
                            mode === 'auto' ? 'tab-btn-active' : 'tab-btn-inactive'
                        "
                        @click="switchMode('auto')"
                    >
                        Generate Otomatis
                    </button>
                    <button
                        type="button"
                        role="tab"
                        :aria-selected="mode === 'custom'"
                        class="tab-btn"
                        :class="
                            mode === 'custom' ? 'tab-btn-active' : 'tab-btn-inactive'
                        "
                        @click="switchMode('custom')"
                    >
                        Custom Alias
                    </button>
                </div>

                <!-- Mode Auto -->
                <div
                    v-if="mode === 'auto'"
                    class="space-y-3 rounded-xl border border-slate-200 bg-surface p-3.5"
                >
                    <div class="flex flex-col gap-3 sm:flex-row sm:items-end">
                        <div class="min-w-0 flex-1">
                            <p class="text-xs font-medium text-slate-500">
                                Pratinjau Short Code (Base62 dari Server)
                            </p>
                            <div
                                class="mt-1 flex items-center justify-between gap-2 rounded-lg border border-slate-200 bg-slate-50 px-3 py-2"
                            >
                                <span class="truncate font-mono text-sm font-semibold text-slate-900">
                                    {{ loadingPreview ? 'Membuat...' : previewCode }}
                                </span>
                                <button
                                    type="button"
                                    class="shrink-0 cursor-pointer rounded-md border border-slate-300 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60"
                                    :disabled="loadingPreview"
                                    @click="regeneratePreviewCode"
                                >
                                    Acak Ulang
                                </button>
                            </div>
                        </div>

                        <div class="sm:w-36">
                            <label
                                for="code-length-select"
                                class="block text-xs font-medium text-slate-500"
                            >
                                Panjang Kode
                            </label>
                            <select
                                id="code-length-select"
                                v-model.number="codeLength"
                                class="form-input mt-1 py-2"
                            >
                                <option :value="5">5 karakter</option>
                                <option :value="6">6 karakter</option>
                                <option :value="7">7 karakter</option>
                                <option :value="8">8 karakter</option>
                                <option :value="10">10 karakter</option>
                            </select>
                        </div>
                    </div>

                    <label
                        class="flex cursor-pointer items-start gap-2 rounded-lg border border-dashed border-slate-300 bg-slate-50/70 px-3 py-2 text-xs text-slate-600"
                    >
                        <input
                            v-model="simulateCollisions"
                            type="checkbox"
                            class="mt-0.5 h-3.5 w-3.5 rounded border-slate-300 text-primary focus:ring-primary/30"
                        />
                        <span>
                            <strong>Simulasi Collision Handling:</strong> uji mekanisme
                            auto-retry backend (2 percobaan bentrok sebelum memakai kode
                            unik). Nonaktif otomatis di production.
                        </span>
                    </label>
                </div>

                <!-- Mode Custom Alias -->
                <div
                    v-else
                    class="space-y-2.5 rounded-xl border border-slate-200 bg-surface p-3.5"
                >
                    <label
                        for="custom-alias-input"
                        class="block text-xs font-medium text-slate-600"
                    >
                        Custom Alias (dicek langsung ke PostgreSQL)
                    </label>
                    <div
                        class="flex items-stretch overflow-hidden rounded-lg border bg-surface focus-within:ring-2"
                        :class="
                            showAliasFeedback &&
                            aliasCheckResult &&
                            !aliasCheckResult.available
                                ? 'border-red-500 focus-within:border-red-500 focus-within:ring-red-500/20'
                                : showAliasFeedback &&
                                    aliasCheckResult?.available
                                  ? 'border-emerald-500 focus-within:border-emerald-500 focus-within:ring-emerald-500/20'
                                  : 'border-slate-300 focus-within:border-primary focus-within:ring-primary/20'
                        "
                    >
                        <span
                            class="flex shrink-0 items-center border-r border-slate-200 bg-slate-100 px-3 text-xs text-slate-500 sm:text-sm"
                        >
                            {{ shortDomainPrefix }}
                        </span>
                        <input
                            id="custom-alias-input"
                            v-model="customAlias"
                            type="text"
                            name="customAlias"
                            placeholder="promo-spesial"
                            :maxlength="MAX_ALIAS_LENGTH"
                            class="min-w-0 flex-1 bg-transparent px-3 py-2 text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none"
                            :aria-invalid="
                                showAliasFeedback &&
                                Boolean(aliasCheckResult) &&
                                !aliasCheckResult?.available
                            "
                            @blur="aliasTouched = true"
                            @input="clearFormFeedback"
                        />
                    </div>

                    <div v-if="checkingAlias" class="text-xs text-slate-500">
                        Memeriksa ketersediaan alias di database...
                    </div>

                    <div
                        v-else-if="aliasCheckError"
                        class="text-xs font-medium text-amber-700"
                    >
                        {{ aliasCheckError }}
                    </div>

                    <div
                        v-else-if="showAliasFeedback && aliasCheckResult?.available"
                        class="text-xs font-medium text-emerald-700"
                    >
                        Alias "{{ aliasCheckResult.alias }}" tersedia dan siap digunakan.
                    </div>

                    <div
                        v-else-if="
                            showAliasFeedback &&
                            aliasCheckResult &&
                            !aliasCheckResult.available
                        "
                        class="space-y-2"
                    >
                        <p
                            class="text-xs font-medium"
                            :class="
                                aliasCheckResult.status === 'reserved'
                                    ? 'text-amber-700'
                                    : 'text-danger'
                            "
                        >
                            {{ aliasCheckResult.error }}
                        </p>

                        <div
                            v-if="
                                aliasCheckResult.suggestions &&
                                aliasCheckResult.suggestions.length > 0
                            "
                            class="flex flex-wrap items-center gap-1.5"
                        >
                            <span class="text-xs text-slate-500">Saran tersedia:</span>
                            <button
                                v-for="suggestion in aliasCheckResult.suggestions"
                                :key="suggestion"
                                type="button"
                                class="cursor-pointer rounded-full border border-indigo-200 bg-indigo-50 px-2.5 py-0.5 font-mono text-xs font-medium text-primary hover:bg-indigo-100"
                                @click="applySuggestedAlias(suggestion)"
                            >
                                {{ suggestion }}
                            </button>
                        </div>
                    </div>

                    <p v-else class="text-xs text-slate-500">
                        {{ MIN_ALIAS_LENGTH }}–{{ MAX_ALIAS_LENGTH }} karakter: huruf,
                        angka, <code class="font-mono">-</code>, atau
                        <code class="font-mono">_</code>. Coba ketik
                        <button
                            type="button"
                            class="cursor-pointer font-mono font-medium text-primary hover:underline"
                            @click="applySuggestedAlias('admin')"
                        >
                            admin
                        </button>
                        untuk melihat deteksi alias tercadang.
                    </p>
                </div>

                <!-- Preview URL Akhir -->
                <div
                    class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-200/80 bg-white px-3 py-2 text-xs"
                >
                    <span class="text-slate-500">Pratinjau hasil:</span>
                    <span class="break-all font-mono font-medium text-slate-800">
                        {{ activePreviewUrl }}
                    </span>
                </div>
            </div>

            <!-- Alert Error / Collision pada Submit -->
            <div
                v-if="formError"
                role="alert"
                class="rounded-xl border px-4 py-3 text-sm"
                :class="
                    formCollision
                        ? 'border-amber-200 bg-amber-50 text-amber-900'
                        : 'border-red-200 bg-red-50 text-red-700'
                "
            >
                <p class="font-medium">{{ formError }}</p>

                <div
                    v-if="formCollision && formSuggestions.length > 0"
                    class="mt-2.5 flex flex-wrap items-center gap-2"
                >
                    <span class="text-xs text-amber-800">Pilih alternatif:</span>
                    <button
                        v-for="suggestion in formSuggestions"
                        :key="suggestion"
                        type="button"
                        class="cursor-pointer rounded-full border border-amber-300 bg-white px-2.5 py-1 font-mono text-xs font-medium text-amber-900 hover:bg-amber-100"
                        @click="applySuggestedAlias(suggestion)"
                    >
                        {{ suggestion }}
                    </button>
                    <button
                        type="button"
                        class="cursor-pointer text-xs font-medium text-primary underline hover:text-primary-hover"
                        @click="switchToAutoFromCollision"
                    >
                        Gunakan Generate Otomatis
                    </button>
                </div>
            </div>

            <button
                type="submit"
                class="btn-primary"
                :disabled="submitting || isGuestLimitReached"
            >
                {{
                    isGuestLimitReached
                        ? `Batas Guest Tercapai (${guestQuota.used}/${guestQuota.limit})`
                        : submitting
                          ? 'Menyimpan ke Server...'
                          : mode === 'custom'
                            ? 'Buat Short URL dengan Custom Alias'
                            : 'Generate Short URL'
                }}
            </button>
        </form>

        <!-- Hasil Short URL yang Baru Dibuat -->
        <section
            v-if="lastCreated"
            role="status"
            class="space-y-3 rounded-xl border border-emerald-200 bg-emerald-50/70 p-4 sm:p-5"
        >
            <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
                <div class="min-w-0 space-y-1">
                    <div class="flex flex-wrap items-center gap-2">
                        <span class="text-xs font-semibold uppercase tracking-wide text-emerald-700">
                            Berhasil Disimpan
                        </span>
                        <span
                            class="rounded-full border px-2 py-0.5 text-[11px] font-medium"
                            :class="
                                lastCreated.mode === 'custom'
                                    ? 'border-indigo-200 bg-indigo-50 text-indigo-700'
                                    : 'border-slate-200 bg-white text-slate-700'
                            "
                        >
                            {{
                                lastCreated.mode === 'custom'
                                    ? 'Custom Alias'
                                    : 'Auto-Generated'
                            }}
                        </span>
                        <span
                            v-if="lastCreated.collisionRetries > 0"
                            class="rounded-full border border-amber-200 bg-amber-50 px-2 py-0.5 text-[11px] font-medium text-amber-800"
                        >
                            Collision diatasi ({{ lastCreated.collisionRetries }} retry)
                        </span>
                    </div>

                    <p class="break-all font-mono text-base font-semibold text-emerald-950">
                        {{ buildShortUrl(lastCreated.code) }}
                    </p>
                    <p class="break-all text-xs text-slate-600">
                        Tujuan: {{ lastCreated.normalizedUrl }}
                    </p>
                </div>

                <div class="flex shrink-0 items-center gap-2">
                    <button
                        type="button"
                        class="cursor-pointer rounded-lg bg-emerald-600 px-3.5 py-2 text-xs font-medium text-white transition hover:bg-emerald-700"
                        @click="copyShortUrl(lastCreated.code, `result-${lastCreated.id}`)"
                    >
                        {{
                            copiedKey === `result-${lastCreated.id}`
                                ? 'Tersalin!'
                                : 'Salin Link'
                        }}
                    </button>
                    <a
                        :href="buildShortUrl(lastCreated.code)"
                        target="_blank"
                        rel="noopener noreferrer"
                        class="rounded-lg border border-emerald-300 bg-white px-3.5 py-2 text-xs font-medium text-emerald-800 transition hover:bg-emerald-100"
                        @click="handleShortLinkClick(lastCreated)"
                    >
                        Tes Redirect
                    </a>
                </div>
            </div>

            <div
                v-if="lastCreatedRetryLog.length > 0"
                class="rounded-lg border border-amber-200 bg-amber-50/90 p-3 text-xs text-amber-900"
            >
                <p class="font-semibold">Log Collision Handling dari Server:</p>
                <ul class="mt-1.5 space-y-1 font-mono text-[11px]">
                    <li v-for="(entry, index) in lastCreatedRetryLog" :key="index">
                        {{ entry }}
                    </li>
                </ul>
            </div>
        </section>

        <!-- Ringkasan Statistik -->
        <section class="grid grid-cols-2 gap-3 sm:grid-cols-4">
            <div class="rounded-xl border border-slate-200 bg-surface p-3.5">
                <p class="text-xs font-medium text-slate-500">Total Link</p>
                <p class="mt-1 text-xl font-semibold text-slate-900">{{ stats.total }}</p>
            </div>
            <div class="rounded-xl border border-slate-200 bg-surface p-3.5">
                <p class="text-xs font-medium text-slate-500">Auto-Generated</p>
                <p class="mt-1 text-xl font-semibold text-slate-900">{{ stats.auto }}</p>
            </div>
            <div class="rounded-xl border border-indigo-200 bg-indigo-50/50 p-3.5">
                <p class="text-xs font-medium text-indigo-700">Custom Alias</p>
                <p class="mt-1 text-xl font-semibold text-indigo-900">{{ stats.custom }}</p>
            </div>
            <div class="rounded-xl border border-emerald-200 bg-emerald-50/50 p-3.5">
                <p class="text-xs font-medium text-emerald-700">Total Klik</p>
                <p class="mt-1 text-xl font-semibold text-emerald-900">{{ stats.clicks }}</p>
            </div>
        </section>

        <!-- Daftar Shortened URLs -->
        <section class="space-y-3">
            <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
                <div>
                    <h2 class="text-base font-semibold text-slate-900">
                        {{ isAuthenticated ? 'Daftar Short URL' : 'Riwayat Guest Sesi Ini' }}
                    </h2>
                    <p class="text-xs text-slate-500">
                        {{
                            isAuthenticated
                                ? 'Data diambil langsung dari PostgreSQL. Klik short link untuk menguji redirect /s/{kode}.'
                                : 'Menampilkan link yang Anda buat sebagai tamu di browser ini (hapus hanya menghapus dari riwayat lokal).'
                        }}
                    </p>
                </div>

                <button
                    v-if="isAuthenticated"
                    type="button"
                    class="btn-secondary sm:w-auto"
                    :disabled="loadingLinks"
                    @click="loadServerLinks"
                >
                    {{ loadingLinks ? 'Memuat...' : 'Muat Ulang' }}
                </button>
            </div>

            <div v-if="listError" role="alert" class="alert alert-error mb-0">
                {{ listError }}
            </div>

            <div
                class="grid grid-cols-1 gap-3"
                :class="isAdmin ? 'sm:grid-cols-4' : 'sm:grid-cols-3'"
            >
                <div class="sm:col-span-2">
                    <label for="shortener-search" class="sr-only">Cari short URL</label>
                    <input
                        id="shortener-search"
                        v-model="searchQuery"
                        type="search"
                        placeholder="Cari short code, alias, atau URL asli..."
                        class="form-input"
                    />
                </div>
                <div>
                    <label for="shortener-mode-filter" class="sr-only">Filter mode</label>
                    <select
                        id="shortener-mode-filter"
                        v-model="modeFilter"
                        class="form-input"
                    >
                        <option value="">Semua Tipe</option>
                        <option value="auto">Auto-Generated</option>
                        <option value="custom">Custom Alias</option>
                    </select>
                </div>
                <div v-if="isAdmin">
                    <label for="shortener-scope-filter" class="sr-only">Cakupan data</label>
                    <select
                        id="shortener-scope-filter"
                        v-model="adminScope"
                        class="form-input"
                    >
                        <option value="">Link Saya</option>
                        <option value="all">Semua Pengguna</option>
                    </select>
                </div>
            </div>

            <div class="overflow-x-auto rounded-xl border border-slate-200">
                <table class="min-w-full divide-y divide-slate-200 text-left text-sm">
                    <thead class="bg-slate-50 text-xs font-medium text-slate-500">
                        <tr>
                            <th scope="col" class="px-4 py-3">Short Link</th>
                            <th scope="col" class="px-4 py-3">Original URL</th>
                            <th scope="col" class="px-4 py-3">Tipe</th>
                            <th scope="col" class="px-4 py-3">Dibuat</th>
                            <th scope="col" class="px-4 py-3 text-right">Aksi</th>
                        </tr>
                    </thead>
                    <tbody class="divide-y divide-slate-200 bg-surface">
                        <tr v-if="loadingLinks && filteredLinks.length === 0">
                            <td
                                colspan="5"
                                class="px-4 py-8 text-center text-sm text-slate-500"
                            >
                                Memuat daftar short URL...
                            </td>
                        </tr>

                        <tr v-else-if="filteredLinks.length === 0">
                            <td
                                colspan="5"
                                class="px-4 py-8 text-center text-sm text-slate-500"
                            >
                                {{
                                    !searchQuery && !modeFilter
                                        ? 'Belum ada short URL. Buat tautan pertama Anda di atas.'
                                        : 'Tidak ada tautan yang cocok dengan filter pencarian.'
                                }}
                            </td>
                        </tr>

                        <tr
                            v-for="item in filteredLinks"
                            :key="item.id"
                            class="hover:bg-slate-50/70"
                        >
                            <td class="px-4 py-3 align-top">
                                <a
                                    :href="buildShortUrl(item.code)"
                                    target="_blank"
                                    rel="noopener noreferrer"
                                    class="font-mono text-sm font-semibold text-primary hover:text-primary-hover hover:underline"
                                    @click="handleShortLinkClick(item)"
                                >
                                    /s/{{ item.code }}
                                </a>
                                <div
                                    v-if="item.collisionRetries > 0"
                                    class="mt-1 inline-flex rounded bg-amber-50 px-1.5 py-0.5 text-[10px] font-medium text-amber-800"
                                >
                                    {{ item.collisionRetries }} retry collision
                                </div>
                                <div
                                    v-if="isAdmin && adminScope === 'all' && !item.userId"
                                    class="mt-1 inline-flex rounded bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium text-slate-600"
                                >
                                    Guest
                                </div>
                            </td>

                            <td class="max-w-xs px-4 py-3 align-top">
                                <a
                                    :href="item.normalizedUrl"
                                    target="_blank"
                                    rel="noopener noreferrer"
                                    :title="item.normalizedUrl"
                                    class="block truncate text-xs text-slate-700 hover:text-primary hover:underline"
                                >
                                    {{ truncateUrl(item.normalizedUrl) }}
                                </a>
                                <span class="mt-0.5 block text-[11px] text-slate-400">
                                    {{ item.clicks ?? 0 }} klik
                                </span>
                            </td>

                            <td class="px-4 py-3 align-top whitespace-nowrap">
                                <span
                                    class="inline-flex rounded-full border px-2 py-0.5 text-[11px] font-medium"
                                    :class="
                                        item.mode === 'custom'
                                            ? 'border-indigo-200 bg-indigo-50 text-indigo-700'
                                            : 'border-slate-200 bg-slate-100 text-slate-700'
                                    "
                                >
                                    {{ item.mode === 'custom' ? 'Custom' : 'Auto' }}
                                </span>
                            </td>

                            <td class="px-4 py-3 align-top text-xs whitespace-nowrap text-slate-500">
                                {{ formatDate(item.createdAt) }}
                            </td>

                            <td class="px-4 py-3 align-top text-right whitespace-nowrap">
                                <div
                                    v-if="confirmDeleteId === item.id"
                                    class="inline-flex items-center gap-2"
                                >
                                    <button
                                        type="button"
                                        class="cursor-pointer rounded-md border border-slate-300 px-2 py-1 text-xs font-medium text-slate-700 hover:bg-slate-100"
                                        :disabled="deletingId === item.id"
                                        @click="confirmDeleteId = null"
                                    >
                                        Batal
                                    </button>
                                    <button
                                        type="button"
                                        class="cursor-pointer rounded-md bg-danger px-2 py-1 text-xs font-medium text-white hover:bg-red-700 disabled:opacity-60"
                                        :disabled="deletingId === item.id"
                                        @click="deleteLink(item.id)"
                                    >
                                        {{
                                            deletingId === item.id
                                                ? 'Menghapus...'
                                                : 'Ya, Hapus'
                                        }}
                                    </button>
                                </div>
                                <div v-else class="inline-flex items-center gap-3">
                                    <button
                                        type="button"
                                        class="cursor-pointer text-xs font-medium text-primary hover:text-primary-hover hover:underline"
                                        @click="copyShortUrl(item.code, item.id)"
                                    >
                                        {{ copiedKey === item.id ? 'Tersalin!' : 'Salin' }}
                                    </button>
                                    <button
                                        type="button"
                                        class="cursor-pointer text-xs font-medium text-danger hover:underline"
                                        @click="confirmDeleteId = item.id"
                                    >
                                        Hapus
                                    </button>
                                </div>
                            </td>
                        </tr>
                    </tbody>
                </table>
            </div>
        </section>
    </div>
</template>
