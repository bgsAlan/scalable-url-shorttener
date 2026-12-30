<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
    ApiError,
    checkShortAliasApi,
    createShortUrlApi,
    deleteShortUrlApi,
    generateShortCodeApi,
    getGuestQuotaApi,
    listDomainsApi,
    listShortUrlsApi,
    updateShortUrlExpirationApi,
    updateShortUrlPasswordApi,
    updateShortUrlRedirectCodeApi,
    validateLinkStatusByIdApi,
    type AliasCheckApiResponse,
    type CustomDomainItem,
    type GuestQuota,
    type RedirectCode,
    type ShortCodeMode,
    type ShortUrlItem,
    type ShortUrlSummary,
    type User,
} from '../lib/api'
import {
    DEFAULT_CODE_LENGTH,
    DEFAULT_REDIRECT_CODE,
    MAX_ALIAS_LENGTH,
    REDIRECT_CODE_OPTIONS,
    buildShortUrl,
    formatExpirationDate,
    formatLastAccessed,
    generateRandomCode,
    getShortBaseUrl,
    isLinkExpired,
    loadGuestHistory,
    parseTagsInput,
    saveGuestHistory,
    toDatetimeLocalValue,
    toRfc3339Utc,
    validateAliasFormat,
    validateExpirationInput,
    validateLinkPasswordInput,
    validateOriginalUrl,
} from '../lib/shortener'
import BulkShortenerPanel from './BulkShortenerPanel.vue'
import LinkStatusBadge from './LinkStatusBadge.vue'
import QrCodeModal from './QrCodeModal.vue'
import ResolveUrlPanel from './ResolveUrlPanel.vue'

type ShortenerSubTab = 'create' | 'bulk' | 'resolve'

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
    'go-register': []
}>()

const activeSubTab = ref<ShortenerSubTab>('create')
const resolveTargetCode = ref('')

const isAuthenticated = computed(() => Boolean(props.currentUser))
const isAdmin = computed(() => props.currentUser?.role === 'admin')

const guestQuota = ref<GuestQuota>({
    limited: true,
    limit: 5,
    used: 0,
    remaining: 5,
})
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
const validatingId = ref<string | null>(null)
const editingExpirationId = ref<string | null>(null)
const editExpirationValue = ref('')
const editExpirationError = ref('')
const updatingExpirationId = ref<string | null>(null)

const editingPasswordId = ref<string | null>(null)
const editPasswordValue = ref('')
const showEditPassword = ref(false)
const editPasswordError = ref('')
const updatingPasswordId = ref<string | null>(null)

const showPasswordOptions = ref(false)
const linkPassword = ref('')
const showLinkPassword = ref(false)

const showRedirectOptions = ref(false)
const selectedRedirectCode = ref<RedirectCode>(DEFAULT_REDIRECT_CODE)
const editingRedirectId = ref<string | null>(null)
const editRedirectCode = ref<RedirectCode>(DEFAULT_REDIRECT_CODE)
const editRedirectError = ref('')
const updatingRedirectId = ref<string | null>(null)

const showTagOptions = ref(false)
const tagsInput = ref('')
const showDomainOptions = ref(false)
const selectedDomainId = ref('')
const userDomains = ref<CustomDomainItem[]>([])
const verifiedDomains = computed(() =>
    userDomains.value.filter((d) => d.status === 'verified'),
)
const qrTarget = ref<{ code: string; linkId?: string; domain?: string } | null>(null)

type ExpirationPreset = 'none' | '1h' | '24h' | '7d' | '30d' | 'custom'

const EXPIRATION_PRESETS: Array<{ value: ExpirationPreset; label: string; ms?: number }> = [
    { value: 'none', label: 'Permanen' },
    { value: '1h', label: '1 jam', ms: 60 * 60 * 1000 },
    { value: '24h', label: '24 jam', ms: 24 * 60 * 60 * 1000 },
    { value: '7d', label: '7 hari', ms: 7 * 24 * 60 * 60 * 1000 },
    { value: '30d', label: '30 hari', ms: 30 * 24 * 60 * 60 * 1000 },
    { value: 'custom', label: 'Pilih waktu' },
]

const showExpirationOptions = ref(false)
const expirationPreset = ref<ExpirationPreset>('none')
const customExpirationInput = ref('')

const originalUrl = ref('')
const urlTouched = ref(false)
const useCustomAlias = ref(false)
const customAlias = ref('')
const aliasTouched = ref(false)
const codeLength = ref<number>(DEFAULT_CODE_LENGTH)
const previewCode = ref<string>(generateRandomCode(DEFAULT_CODE_LENGTH))
const loadingPreview = ref(false)

const checkingAlias = ref(false)
const aliasCheckResult = ref<AliasCheckApiResponse | null>(null)

const submitting = ref(false)
const formError = ref('')
const formSuggestions = ref<string[]>([])
const lastCreated = ref<ShortUrlItem | null>(null)

const searchQuery = ref('')
const modeFilter = ref<'' | ShortCodeMode>('')
const adminScope = ref<'' | 'all'>('')
const copiedKey = ref<string | null>(null)
const confirmDeleteId = ref<string | null>(null)

const shortHost = computed(() => {
    try {
        return new URL(getShortBaseUrl()).host
    } catch {
        return 'localhost'
    }
})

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
        useCustomAlias.value &&
        (aliasTouched.value || customAlias.value.trim().length > 0) &&
        Boolean(customAlias.value.trim()),
)

const stats = computed<ShortUrlSummary>(() => {
    if (isAuthenticated.value) return serverSummary.value
    let auto = 0
    let custom = 0
    let clicks = 0
    for (const item of links.value) {
        if (item.mode === 'custom') custom += 1
        else auto += 1
        clicks += item.clicks ?? 0
    }
    return { total: links.value.length, auto, custom, clicks }
})

const filteredLinks = computed(() => {
    if (isAuthenticated.value) return links.value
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
        void loadUserDomains()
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
        closeExpirationEditor()
        closePasswordEditor()
        closeRedirectEditor()
        adminScope.value = ''
        if (isAuthenticated.value) {
            void loadServerLinks()
            void loadUserDomains()
        } else {
            links.value = loadGuestHistory()
            userDomains.value = []
            selectedDomainId.value = ''
            void loadGuestQuota()
        }
    },
)

watch(codeLength, () => {
    void refreshPreviewCode()
})

watch(customAlias, (raw) => {
    if (!useCustomAlias.value) return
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
    formSuggestions.value = []
}

function toggleCustomAlias(next: boolean) {
    useCustomAlias.value = next
    clearFormFeedback()
    if (next && customAlias.value.trim()) {
        scheduleAliasCheck(customAlias.value)
    } else if (!next) {
        aliasCheckResult.value = null
        void refreshPreviewCode()
    }
}

function toggleExpirationOptions() {
    showExpirationOptions.value = !showExpirationOptions.value
    clearFormFeedback()
}

function selectExpirationPreset(preset: ExpirationPreset) {
    expirationPreset.value = preset
    clearFormFeedback()
    if (preset === 'custom' && !customExpirationInput.value) {
        customExpirationInput.value = toDatetimeLocalValue(
            new Date(Date.now() + 24 * 60 * 60 * 1000).toISOString(),
        )
    }
    if (preset !== 'custom') {
        customExpirationInput.value = ''
    }
}

function resolveCreateExpiration(): { valid: boolean; iso: string | null; error: string } {
    if (expirationPreset.value === 'none') {
        return { valid: true, iso: null, error: '' }
    }
    if (expirationPreset.value === 'custom') {
        if (!customExpirationInput.value.trim()) {
            return {
                valid: false,
                iso: null,
                error: 'Pilih tanggal dan waktu kedaluwarsa terlebih dahulu.',
            }
        }
        return validateExpirationInput(customExpirationInput.value)
    }
    const preset = EXPIRATION_PRESETS.find((p) => p.value === expirationPreset.value)
    if (!preset?.ms) {
        return { valid: true, iso: null, error: '' }
    }
    return {
        valid: true,
        iso: toRfc3339Utc(new Date(Date.now() + preset.ms)),
        error: '',
    }
}

function openExpirationEditor(item: ShortUrlItem) {
    confirmDeleteId.value = null
    closePasswordEditor()
    closeRedirectEditor()
    editingExpirationId.value = item.id
    editExpirationValue.value = toDatetimeLocalValue(item.expiresAt)
    editExpirationError.value = ''
}

function togglePasswordOptions() {
    showPasswordOptions.value = !showPasswordOptions.value
    clearFormFeedback()
}

function toggleRedirectOptions() {
    showRedirectOptions.value = !showRedirectOptions.value
    clearFormFeedback()
}

function openRedirectEditor(item: ShortUrlItem) {
    confirmDeleteId.value = null
    closeExpirationEditor()
    closePasswordEditor()
    editingRedirectId.value = item.id
    editRedirectCode.value = item.redirectCode ?? DEFAULT_REDIRECT_CODE
    editRedirectError.value = ''
}

function closeRedirectEditor() {
    editingRedirectId.value = null
    editRedirectCode.value = DEFAULT_REDIRECT_CODE
    editRedirectError.value = ''
}

async function saveRedirectCode(item: ShortUrlItem) {
    if (!isAuthenticated.value || updatingRedirectId.value === item.id) return
    updatingRedirectId.value = item.id
    editRedirectError.value = ''
    listError.value = ''
    try {
        const res = await updateShortUrlRedirectCodeApi(
            item.id,
            editRedirectCode.value,
        )
        const idx = links.value.findIndex((link) => link.id === item.id)
        if (idx !== -1) {
            links.value[idx] = res.url
        }
        if (lastCreated.value?.id === item.id) {
            lastCreated.value = res.url
        }
        closeRedirectEditor()
    } catch (err) {
        editRedirectError.value =
            err instanceof ApiError
                ? err.message
                : 'Gagal memperbarui kode redirect.'
    } finally {
        if (updatingRedirectId.value === item.id) {
            updatingRedirectId.value = null
        }
    }
}

function openPasswordEditor(item: ShortUrlItem) {
    confirmDeleteId.value = null
    closeExpirationEditor()
    closeRedirectEditor()
    editingPasswordId.value = item.id
    editPasswordValue.value = ''
    showEditPassword.value = false
    editPasswordError.value = ''
}

function closePasswordEditor() {
    editingPasswordId.value = null
    editPasswordValue.value = ''
    showEditPassword.value = false
    editPasswordError.value = ''
}

async function savePassword(item: ShortUrlItem, remove = false) {
    if (!isAuthenticated.value || updatingPasswordId.value === item.id) return

    let nextPassword: string | null = null
    if (!remove) {
        const check = validateLinkPasswordInput(editPasswordValue.value)
        if (!check.valid) {
            editPasswordError.value = check.error
            return
        }
        if (!check.value) {
            editPasswordError.value = 'Masukkan password baru atau klik Hapus password.'
            return
        }
        nextPassword = check.value
    }

    updatingPasswordId.value = item.id
    editPasswordError.value = ''
    listError.value = ''
    try {
        const res = await updateShortUrlPasswordApi(item.id, nextPassword)
        const idx = links.value.findIndex((link) => link.id === item.id)
        if (idx !== -1) {
            links.value[idx] = res.url
        }
        if (lastCreated.value?.id === item.id) {
            lastCreated.value = res.url
        }
        closePasswordEditor()
    } catch (err) {
        editPasswordError.value =
            err instanceof ApiError
                ? err.message
                : 'Gagal memperbarui password tautan.'
    } finally {
        if (updatingPasswordId.value === item.id) {
            updatingPasswordId.value = null
        }
    }
}

function closeExpirationEditor() {
    editingExpirationId.value = null
    editExpirationValue.value = ''
    editExpirationError.value = ''
}

function setEditExpirationPreset(ms: number | null) {
    editExpirationError.value = ''
    if (ms === null) {
        editExpirationValue.value = ''
        return
    }
    editExpirationValue.value = toDatetimeLocalValue(
        new Date(Date.now() + ms).toISOString(),
    )
}

async function saveExpiration(item: ShortUrlItem) {
    if (!isAuthenticated.value || updatingExpirationId.value === item.id) return
    const check = validateExpirationInput(editExpirationValue.value)
    if (!check.valid) {
        editExpirationError.value = check.error
        return
    }

    updatingExpirationId.value = item.id
    editExpirationError.value = ''
    listError.value = ''
    try {
        const res = await updateShortUrlExpirationApi(item.id, check.iso)
        const idx = links.value.findIndex((link) => link.id === item.id)
        if (idx !== -1) {
            links.value[idx] = res.url
        }
        if (lastCreated.value?.id === item.id) {
            lastCreated.value = res.url
        }
        closeExpirationEditor()
    } catch (err) {
        editExpirationError.value =
            err instanceof ApiError
                ? err.message
                : 'Gagal memperbarui waktu kedaluwarsa.'
    } finally {
        if (updatingExpirationId.value === item.id) {
            updatingExpirationId.value = null
        }
    }
}

const expirationButtonLabel = computed(() => {
    if (expirationPreset.value === 'none') return '+ Masa aktif'
    if (expirationPreset.value === 'custom') {
        if (!customExpirationInput.value) return 'Exp: Pilih waktu'
        const parsed = new Date(customExpirationInput.value)
        if (Number.isNaN(parsed.getTime())) return 'Exp: Waktu tidak valid'
        return `Exp: ${formatExpirationDate(parsed.toISOString())}`
    }
    const found = EXPIRATION_PRESETS.find((p) => p.value === expirationPreset.value)
    return found ? `Exp: ${found.label}` : '+ Masa aktif'
})

function scheduleAliasCheck(raw: string) {
    if (aliasCheckTimer) clearTimeout(aliasCheckTimer)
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
        } catch {
            if (currentSeq !== aliasCheckSeq) return
            aliasCheckResult.value = null
        } finally {
            if (currentSeq === aliasCheckSeq) checkingAlias.value = false
        }
    }, 280)
}

async function loadGuestQuota() {
    if (isAuthenticated.value) return
    try {
        guestQuota.value = await getGuestQuotaApi()
    } catch {
        // Biarkan state default jika server sementara tidak terjangkau
    }
}

async function refreshPreviewCode() {
    loadingPreview.value = true
    try {
        const res = await generateShortCodeApi(codeLength.value)
        previewCode.value = res.code
    } catch {
        previewCode.value = generateRandomCode(codeLength.value)
    } finally {
        loadingPreview.value = false
    }
}

async function loadUserDomains() {
    if (!isAuthenticated.value) return
    try {
        const res = await listDomainsApi()
        userDomains.value = res.domains
    } catch {
        userDomains.value = []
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
                : 'Gagal memuat daftar tautan.'
    } finally {
        loadingLinks.value = false
    }
}

function applyUrlSuggestion(suggested: string) {
    originalUrl.value = suggested
    urlTouched.value = true
    clearFormFeedback()
}

function applySuggestedAlias(alias: string) {
    useCustomAlias.value = true
    customAlias.value = alias
    aliasTouched.value = true
    clearFormFeedback()
    scheduleAliasCheck(alias)
}

async function handleSubmit() {
    urlTouched.value = true
    if (useCustomAlias.value) aliasTouched.value = true
    clearFormFeedback()
    lastCreated.value = null

    if (isGuestLimitReached.value) {
        formError.value = 'Kuota gratis habis. Daftar untuk membuat link tanpa batas.'
        return
    }

    if (!urlValidation.value.valid) {
        formError.value = urlValidation.value.error
        return
    }

    if (useCustomAlias.value) {
        if (!customAlias.value.trim()) {
            formError.value = 'Masukkan alias yang diinginkan.'
            return
        }
        if (!aliasFormat.value.valid) {
            formError.value = aliasFormat.value.error
            return
        }
    }

    const expCheck = resolveCreateExpiration()
    if (!expCheck.valid) {
        formError.value = expCheck.error
        return
    }

    const pwCheck = validateLinkPasswordInput(linkPassword.value)
    if (!pwCheck.valid) {
        formError.value = pwCheck.error
        return
    }

    submitting.value = true
    try {
        const mode: ShortCodeMode = useCustomAlias.value ? 'custom' : 'auto'
        const parsedTags = isAuthenticated.value ? parseTagsInput(tagsInput.value) : []
        const res = await createShortUrlApi({
            originalUrl: originalUrl.value.trim(),
            mode,
            customAlias: mode === 'custom' ? customAlias.value.trim() : undefined,
            codeLength: codeLength.value,
            preferredCode: mode === 'auto' ? previewCode.value : undefined,
            expiresAt: expCheck.iso ?? undefined,
            password: pwCheck.value ?? undefined,
            redirectCode: selectedRedirectCode.value,
            domainId: isAuthenticated.value && selectedDomainId.value ? selectedDomainId.value : undefined,
            tags: parsedTags.length > 0 ? parsedTags : undefined,
        })

        lastCreated.value = res.url
        if (res.guestQuota) guestQuota.value = res.guestQuota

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
        expirationPreset.value = 'none'
        customExpirationInput.value = ''
        showExpirationOptions.value = false
        linkPassword.value = ''
        showLinkPassword.value = false
        showPasswordOptions.value = false
        selectedRedirectCode.value = DEFAULT_REDIRECT_CODE
        showRedirectOptions.value = false
        tagsInput.value = ''
        showTagOptions.value = false
        selectedDomainId.value = ''
        showDomainOptions.value = false
        void refreshPreviewCode()
    } catch (err) {
        if (err instanceof ApiError) {
            formError.value = err.message
            formSuggestions.value = err.suggestions ?? []
            if (err.guestQuota) guestQuota.value = err.guestQuota
            return
        }
        formError.value = 'Tidak dapat terhubung ke server.'
    } finally {
        submitting.value = false
    }
}

async function copyShortUrl(code: string, key: string, domain?: string) {
    const fullUrl = buildShortUrl(code, domain)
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
        formError.value = 'Gagal menyalin link.'
    }
}

function openResolveForCode(code: string) {
    resolveTargetCode.value = code
    activeSubTab.value = 'resolve'
}

async function validateLink(item: ShortUrlItem) {
    if (!isAuthenticated.value || validatingId.value === item.id) return
    validatingId.value = item.id
    listError.value = ''
    try {
        const res = await validateLinkStatusByIdApi(item.id)
        const idx = links.value.findIndex((link) => link.id === item.id)
        if (idx !== -1) {
            links.value[idx] = {
                ...links.value[idx]!,
                lastLinkStatus: res.status,
                lastHttpStatus: res.httpStatus,
                lastCheckedAt: res.checkedAt,
                lastStatusError: res.error || undefined,
                lastResponseTimeMs: res.responseTimeMs,
            }
        }
    } catch (err) {
        listError.value =
            err instanceof ApiError
                ? err.message
                : 'Gagal memvalidasi status tautan.'
    } finally {
        if (validatingId.value === item.id) {
            validatingId.value = null
        }
    }
}

function handleResolveRedirected(code: string) {
    if (isAuthenticated.value) {
        if (refreshAfterClickTimer) clearTimeout(refreshAfterClickTimer)
        refreshAfterClickTimer = setTimeout(() => {
            void loadServerLinks()
        }, 650)
    } else {
        const target = links.value.find(
            (link) => link.code.toLowerCase() === code.toLowerCase(),
        )
        if (target) {
            target.clicks = (target.clicks ?? 0) + 1
            saveGuestHistory(links.value)
        }
    }
}

function handleShortLinkClick(item: ShortUrlItem) {
    if (isLinkExpired(item.expiresAt) || item.hasPassword) return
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
        if (lastCreated.value?.id === id) lastCreated.value = null
        return
    }

    deletingId.value = id
    listError.value = ''
    try {
        await deleteShortUrlApi(id)
        confirmDeleteId.value = null
        if (lastCreated.value?.id === id) lastCreated.value = null
        await loadServerLinks()
    } catch (err) {
        listError.value =
            err instanceof ApiError ? err.message : 'Gagal menghapus tautan.'
    } finally {
        deletingId.value = null
    }
}

function truncateUrl(url: string, max = 52): string {
    return url.length <= max ? url : `${url.slice(0, max)}...`
}
</script>

<template>
    <div class="space-y-6">
        <!-- Switcher: Perpendek vs Cek Link -->
        <div class="flex flex-wrap items-center justify-between gap-3">
            <div
                role="tablist"
                aria-label="Fitur URL Shortener"
                class="inline-flex rounded-xl bg-slate-100 p-1"
            >
                <button
                    type="button"
                    role="tab"
                    :aria-selected="activeSubTab === 'create'"
                    class="cursor-pointer rounded-lg px-4 py-1.5 text-sm font-medium transition"
                    :class="
                        activeSubTab === 'create'
                            ? 'bg-white text-slate-900 shadow-xs'
                            : 'text-slate-500 hover:text-slate-700'
                    "
                    @click="activeSubTab = 'create'"
                >
                    Perpendek
                </button>
                <button
                    v-if="isAuthenticated"
                    type="button"
                    role="tab"
                    :aria-selected="activeSubTab === 'bulk'"
                    class="cursor-pointer rounded-lg px-4 py-1.5 text-sm font-medium transition"
                    :class="
                        activeSubTab === 'bulk'
                            ? 'bg-white text-slate-900 shadow-xs'
                            : 'text-slate-500 hover:text-slate-700'
                    "
                    @click="activeSubTab = 'bulk'"
                >
                    Bulk
                </button>
                <button
                    type="button"
                    role="tab"
                    :aria-selected="activeSubTab === 'resolve'"
                    class="cursor-pointer rounded-lg px-4 py-1.5 text-sm font-medium transition"
                    :class="
                        activeSubTab === 'resolve'
                            ? 'bg-white text-slate-900 shadow-xs'
                            : 'text-slate-500 hover:text-slate-700'
                    "
                    @click="activeSubTab = 'resolve'"
                >
                    Cek Link
                </button>
            </div>

            <!-- Compact Guest Quota Pill -->
            <div v-if="!isAuthenticated" class="flex items-center gap-2.5">
                <span
                    class="inline-flex items-center gap-2 rounded-full border px-3 py-1 text-xs font-medium"
                    :class="
                        isGuestLimitReached
                            ? 'border-red-200 bg-red-50 text-red-700'
                            : guestQuota.remaining === 1
                              ? 'border-amber-200 bg-amber-50 text-amber-800'
                              : 'border-slate-200 bg-slate-50 text-slate-600'
                    "
                >
                    <span
                        class="h-1.5 w-1.5 rounded-full"
                        :class="
                            isGuestLimitReached
                                ? 'bg-danger'
                                : guestQuota.remaining === 1
                                  ? 'bg-amber-500'
                                  : 'bg-emerald-500'
                        "
                        aria-hidden="true"
                    />
                    {{
                        isGuestLimitReached
                            ? 'Kuota habis (5/5)'
                            : `Sisa ${guestQuota.remaining}/${guestQuota.limit} link gratis`
                    }}
                </span>
            </div>
        </div>

        <ResolveUrlPanel
            v-if="activeSubTab === 'resolve'"
            :initial-code="resolveTargetCode"
            @redirected="handleResolveRedirected"
        />

        <BulkShortenerPanel
            v-else-if="activeSubTab === 'bulk' && isAuthenticated"
            :domains="userDomains"
            @created="loadServerLinks"
            @open-qr="(item) => qrTarget = { code: item.code, linkId: item.id, domain: item.domain }"
        />

        <template v-else>
            <!-- Main Input Card -->
            <form class="space-y-3" novalidate @submit.prevent="handleSubmit">
                <div
                    class="flex flex-col gap-2 rounded-2xl border bg-white p-2 shadow-sm transition focus-within:ring-4 sm:flex-row sm:items-center"
                    :class="
                        showUrlError
                            ? 'border-red-400 focus-within:border-red-500 focus-within:ring-red-500/15'
                            : 'border-slate-200 focus-within:border-primary focus-within:ring-primary/10'
                    "
                >
                    <div class="flex min-w-0 flex-1 items-center gap-2.5 px-2.5">
                        <svg class="h-5 w-5 shrink-0 text-slate-400" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                            <path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71" />
                            <path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71" />
                        </svg>
                        <input
                            id="original-url-input"
                            v-model="originalUrl"
                            type="url"
                            name="originalUrl"
                            inputmode="url"
                            autocomplete="url"
                            placeholder="Tempel link panjang Anda di sini..."
                            class="w-full min-w-0 bg-transparent py-2.5 text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none sm:text-base"
                            :disabled="isGuestLimitReached"
                            :aria-invalid="showUrlError"
                            @blur="urlTouched = true"
                            @input="clearFormFeedback"
                        />
                    </div>

                    <button
                        type="submit"
                        class="cursor-pointer rounded-xl bg-primary px-6 py-3 text-sm font-semibold text-white shadow-sm shadow-primary/25 transition hover:bg-primary-hover disabled:cursor-not-allowed disabled:opacity-60"
                        :disabled="submitting || isGuestLimitReached"
                    >
                        {{
                            submitting
                                ? 'Memproses...'
                                : isGuestLimitReached
                                  ? 'Batas Tercapai'
                                  : 'Perpendek'
                        }}
                    </button>
                </div>

                <!-- Slim Guest Quota Bar -->
                <div
                    v-if="!isAuthenticated && guestQuota.used > 0"
                    class="h-1 w-full overflow-hidden rounded-full bg-slate-100"
                >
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

                <!-- Quick URL Feedback -->
                <div v-if="showUrlError" class="flex flex-wrap items-center gap-2 px-1 text-xs">
                    <span class="text-danger">{{ urlValidation.error }}</span>
                    <button
                        v-if="urlValidation.suggestion"
                        type="button"
                        class="cursor-pointer rounded-full bg-indigo-50 px-2.5 py-0.5 font-medium text-primary hover:bg-indigo-100"
                        @click="applyUrlSuggestion(urlValidation.suggestion)"
                    >
                        Gunakan {{ urlValidation.suggestion }}
                    </button>
                </div>

                <!-- Compact Options Row: Auto vs Custom Alias -->
                <div class="flex flex-wrap items-center justify-between gap-2 px-1 pt-1">
                    <div class="flex flex-wrap items-center gap-2">
                        <button
                            type="button"
                            class="cursor-pointer rounded-lg px-2.5 py-1 text-xs font-medium transition"
                            :class="
                                !useCustomAlias
                                    ? 'bg-indigo-50 text-primary'
                                    : 'text-slate-500 hover:bg-slate-100 hover:text-slate-700'
                            "
                            @click="toggleCustomAlias(false)"
                        >
                            Kode otomatis
                        </button>
                        <button
                            type="button"
                            class="cursor-pointer rounded-lg px-2.5 py-1 text-xs font-medium transition"
                            :class="
                                useCustomAlias
                                    ? 'bg-indigo-50 text-primary'
                                    : 'text-slate-500 hover:bg-slate-100 hover:text-slate-700'
                            "
                            @click="toggleCustomAlias(true)"
                        >
                            + Custom alias
                        </button>
                        <button
                            type="button"
                            class="cursor-pointer rounded-lg px-2.5 py-1 text-xs font-medium transition"
                            :class="
                                showExpirationOptions || expirationPreset !== 'none'
                                    ? 'bg-amber-50 text-amber-800'
                                    : 'text-slate-500 hover:bg-slate-100 hover:text-slate-700'
                            "
                            @click="toggleExpirationOptions"
                        >
                            {{ expirationButtonLabel }}
                        </button>
                        <button
                            type="button"
                            class="cursor-pointer rounded-lg px-2.5 py-1 text-xs font-medium transition"
                            :class="
                                showPasswordOptions || linkPassword.trim()
                                    ? 'bg-indigo-50 text-indigo-700'
                                    : 'text-slate-500 hover:bg-slate-100 hover:text-slate-700'
                            "
                            @click="togglePasswordOptions"
                        >
                            {{ linkPassword.trim() ? 'Password aktif' : '+ Password' }}
                        </button>
                        <button
                            type="button"
                            class="cursor-pointer rounded-lg px-2.5 py-1 text-xs font-medium transition"
                            :class="
                                showRedirectOptions || selectedRedirectCode !== DEFAULT_REDIRECT_CODE
                                    ? 'bg-sky-50 text-sky-700'
                                    : 'text-slate-500 hover:bg-slate-100 hover:text-slate-700'
                            "
                            @click="toggleRedirectOptions"
                        >
                            {{
                                selectedRedirectCode !== DEFAULT_REDIRECT_CODE
                                    ? `HTTP ${selectedRedirectCode}`
                                    : '+ Redirect'
                            }}
                        </button>
                        <button
                            v-if="isAuthenticated"
                            type="button"
                            class="cursor-pointer rounded-lg px-2.5 py-1 text-xs font-medium transition"
                            :class="
                                showTagOptions || tagsInput.trim()
                                    ? 'bg-violet-50 text-violet-700'
                                    : 'text-slate-500 hover:bg-slate-100 hover:text-slate-700'
                            "
                            @click="showTagOptions = !showTagOptions"
                        >
                            {{ tagsInput.trim() ? 'Tag aktif' : '+ Tag' }}
                        </button>
                        <button
                            v-if="isAuthenticated && verifiedDomains.length > 0"
                            type="button"
                            class="cursor-pointer rounded-lg px-2.5 py-1 text-xs font-medium transition"
                            :class="
                                showDomainOptions || selectedDomainId
                                    ? 'bg-emerald-50 text-emerald-700'
                                    : 'text-slate-500 hover:bg-slate-100 hover:text-slate-700'
                            "
                            @click="showDomainOptions = !showDomainOptions"
                        >
                            {{
                                selectedDomainId
                                    ? verifiedDomains.find((d) => d.id === selectedDomainId)?.domain ?? 'Custom Domain'
                                    : '+ Domain'
                            }}
                        </button>
                    </div>

                    <div v-if="!useCustomAlias" class="flex items-center gap-2 text-xs text-slate-500">
                        <span class="font-mono font-medium text-slate-700">
                            /s/{{ loadingPreview ? '...' : previewCode }}
                        </span>
                        <button
                            type="button"
                            class="cursor-pointer rounded-md p-1 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700"
                            title="Acak ulang kode"
                            @click="refreshPreviewCode"
                        >
                            <svg class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                <path d="M21 12a9 9 0 0 0-9-9 9.75 9.75 0 0 0-6.74 2.74L3 8" />
                                <path d="M3 3v5h5" />
                                <path d="M3 12a9 9 0 0 0 9 9 9.75 9.75 0 0 0 6.74-2.74L21 16" />
                                <path d="M16 16h5v5" />
                            </svg>
                        </button>
                        <select
                            v-model.number="codeLength"
                            aria-label="Panjang kode"
                            class="cursor-pointer rounded-md border border-slate-200 bg-white px-1.5 py-0.5 text-xs text-slate-600 focus:border-primary focus:outline-none"
                        >
                            <option :value="5">5</option>
                            <option :value="6">6</option>
                            <option :value="7">7</option>
                            <option :value="8">8</option>
                            <option :value="10">10</option>
                        </select>
                    </div>
                </div>

                <!-- Custom Alias Input (expandable) -->
                <div v-if="useCustomAlias" class="space-y-2 rounded-xl border border-slate-200 bg-slate-50/70 p-3">
                    <div
                        class="flex items-stretch overflow-hidden rounded-lg border bg-white focus-within:ring-2"
                        :class="
                            showAliasFeedback && aliasCheckResult && !aliasCheckResult.available
                                ? 'border-red-400 focus-within:ring-red-500/15'
                                : showAliasFeedback && aliasCheckResult?.available
                                  ? 'border-emerald-400 focus-within:ring-emerald-500/15'
                                  : 'border-slate-200 focus-within:border-primary focus-within:ring-primary/15'
                        "
                    >
                        <span class="flex shrink-0 items-center border-r border-slate-200 bg-slate-50 px-3 text-xs font-medium text-slate-500">
                            {{ shortHost }}/s/
                        </span>
                        <input
                            id="custom-alias-input"
                            v-model="customAlias"
                            type="text"
                            name="customAlias"
                            placeholder="nama-link"
                            :maxlength="MAX_ALIAS_LENGTH"
                            class="min-w-0 flex-1 bg-transparent px-3 py-2 font-mono text-sm text-slate-900 placeholder:text-slate-400 focus:outline-none"
                            @blur="aliasTouched = true"
                            @input="clearFormFeedback"
                        />
                        <span
                            v-if="checkingAlias"
                            class="flex items-center px-3 text-xs text-slate-400"
                        >
                            ...
                        </span>
                        <span
                            v-else-if="showAliasFeedback && aliasCheckResult?.available"
                            class="flex items-center px-3 text-xs font-semibold text-emerald-600"
                        >
                            Tersedia
                        </span>
                    </div>

                    <div
                        v-if="showAliasFeedback && aliasCheckResult && !aliasCheckResult.available"
                        class="flex flex-wrap items-center gap-2 text-xs"
                    >
                        <span class="text-danger">{{ aliasCheckResult.error }}</span>
                        <button
                            v-for="suggestion in aliasCheckResult.suggestions ?? []"
                            :key="suggestion"
                            type="button"
                            class="cursor-pointer rounded-full border border-indigo-200 bg-white px-2.5 py-0.5 font-mono font-medium text-primary hover:bg-indigo-50"
                            @click="applySuggestedAlias(suggestion)"
                        >
                            {{ suggestion }}
                        </button>
                    </div>
                </div>

                <!-- Expiration Input (expandable) -->
                <div
                    v-if="showExpirationOptions"
                    class="space-y-2.5 rounded-xl border border-slate-200 bg-slate-50/70 p-3"
                >
                    <div class="flex flex-wrap items-center gap-1.5">
                        <span class="mr-1 text-xs font-medium text-slate-600">
                            Masa aktif:
                        </span>
                        <button
                            v-for="preset in EXPIRATION_PRESETS"
                            :key="preset.value"
                            type="button"
                            class="cursor-pointer rounded-lg border px-2.5 py-1 text-xs font-medium transition"
                            :class="
                                expirationPreset === preset.value
                                    ? 'border-primary bg-indigo-50 text-primary'
                                    : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-100'
                            "
                            @click="selectExpirationPreset(preset.value)"
                        >
                            {{ preset.label }}
                        </button>
                    </div>

                    <div
                        v-if="expirationPreset === 'custom'"
                        class="flex flex-wrap items-center gap-2"
                    >
                        <input
                            id="expiration-datetime-input"
                            v-model="customExpirationInput"
                            type="datetime-local"
                            aria-label="Waktu kedaluwarsa"
                            class="rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs text-slate-900 focus:border-primary focus:outline-none focus:ring-2 focus:ring-primary/15"
                            @input="clearFormFeedback"
                        />
                        <span class="text-[11px] text-slate-500">
                            Minimal 1 menit, maksimal 365 hari dari sekarang.
                        </span>
                    </div>
                </div>

                <!-- Password Input (expandable) -->
                <div
                    v-if="showPasswordOptions"
                    class="flex flex-wrap items-center gap-2 rounded-xl border border-slate-200 bg-slate-50/70 p-3"
                >
                    <div class="relative min-w-[200px] flex-1">
                        <input
                            id="link-password-input"
                            v-model="linkPassword"
                            :type="showLinkPassword ? 'text' : 'password'"
                            autocomplete="new-password"
                            placeholder="Kosongkan jika publik (4-72 byte)"
                            class="w-full rounded-lg border border-slate-200 bg-white py-1.5 pr-9 pl-3 text-xs text-slate-900 placeholder:text-slate-400 focus:border-primary focus:outline-none focus:ring-2 focus:ring-primary/15"
                            @input="clearFormFeedback"
                        />
                        <button
                            type="button"
                            class="absolute inset-y-0 right-0 flex cursor-pointer items-center px-2.5 text-slate-400 hover:text-slate-700"
                            :aria-label="showLinkPassword ? 'Sembunyikan password' : 'Tampilkan password'"
                            @click="showLinkPassword = !showLinkPassword"
                        >
                            <svg v-if="showLinkPassword" class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                                <path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z" />
                                <circle cx="12" cy="12" r="3" />
                            </svg>
                            <svg v-else class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                                <path d="M17.94 17.94A10.94 10.94 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94" />
                                <path d="M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19" />
                                <line x1="1" y1="1" x2="23" y2="23" />
                            </svg>
                        </button>
                    </div>
                    <button
                        v-if="linkPassword"
                        type="button"
                        class="cursor-pointer rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-600 hover:bg-slate-100"
                        @click="linkPassword = ''"
                    >
                        Hapus
                    </button>
                    <span class="text-[11px] text-slate-500">
                        Pengunjung harus memasukkan password untuk membuka link.
                    </span>
                </div>

                <!-- Redirect Code Options (expandable) -->
                <div
                    v-if="showRedirectOptions"
                    class="space-y-2 rounded-xl border border-slate-200 bg-slate-50/70 p-3"
                >
                    <div class="flex flex-wrap items-center gap-1.5">
                        <span class="mr-1 text-xs font-medium text-slate-600">
                            Kode HTTP redirect:
                        </span>
                        <button
                            v-for="option in REDIRECT_CODE_OPTIONS"
                            :key="option.value"
                            type="button"
                            class="cursor-pointer rounded-lg border px-2.5 py-1 text-xs font-medium transition"
                            :class="
                                selectedRedirectCode === option.value
                                    ? 'border-sky-500 bg-sky-50 text-sky-800'
                                    : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-100'
                            "
                            @click="selectedRedirectCode = option.value"
                        >
                            {{ option.label }}
                        </button>
                    </div>
                    <p class="text-[11px] text-slate-500">
                        {{
                            REDIRECT_CODE_OPTIONS.find((o) => o.value === selectedRedirectCode)
                                ?.description
                        }}
                    </p>
                </div>

                <!-- Tags Input (expandable) -->
                <div
                    v-if="isAuthenticated && showTagOptions"
                    class="flex flex-wrap items-center gap-2 rounded-xl border border-slate-200 bg-slate-50/70 p-3"
                >
                    <input
                        v-model="tagsInput"
                        type="text"
                        placeholder="Pisahkan tag dengan koma (contoh: promo, marketing, 2026)"
                        class="min-w-[220px] flex-1 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs text-slate-900 placeholder:text-slate-400 focus:border-primary focus:outline-none focus:ring-2 focus:ring-primary/15"
                    />
                    <button
                        v-if="tagsInput"
                        type="button"
                        class="cursor-pointer rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-600 hover:bg-slate-100"
                        @click="tagsInput = ''"
                    >
                        Hapus
                    </button>
                </div>

                <!-- Custom Domain Selector (expandable) -->
                <div
                    v-if="isAuthenticated && showDomainOptions && verifiedDomains.length > 0"
                    class="flex flex-wrap items-center gap-2 rounded-xl border border-slate-200 bg-slate-50/70 p-3"
                >
                    <span class="text-xs font-medium text-slate-600">Domain:</span>
                    <select
                        v-model="selectedDomainId"
                        class="rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs text-slate-900 focus:border-primary focus:outline-none"
                    >
                        <option value="">Domain Default ({{ shortHost }})</option>
                        <option
                            v-for="dom in verifiedDomains"
                            :key="dom.id"
                            :value="dom.id"
                        >
                            {{ dom.domain }}
                        </option>
                    </select>
                </div>

                <!-- Limit Reached CTA -->
                <div
                    v-if="isGuestLimitReached"
                    class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-amber-200 bg-amber-50/80 px-4 py-3 text-sm text-amber-900"
                >
                    <span>Daftar gratis untuk membuat tautan tanpa batas dan menyimpan riwayat.</span>
                    <div class="flex items-center gap-2">
                        <button
                            type="button"
                            class="cursor-pointer rounded-lg px-3 py-1.5 text-xs font-semibold text-amber-900 hover:bg-amber-100"
                            @click="emit('go-login')"
                        >
                            Masuk
                        </button>
                        <button
                            type="button"
                            class="cursor-pointer rounded-lg bg-primary px-3.5 py-1.5 text-xs font-semibold text-white hover:bg-primary-hover"
                            @click="emit('go-register')"
                        >
                            Daftar Gratis
                        </button>
                    </div>
                </div>

                <!-- Submit Error / Suggestions -->
                <div
                    v-else-if="formError"
                    role="alert"
                    class="flex flex-wrap items-center gap-2 rounded-xl border border-red-200 bg-red-50 px-4 py-2.5 text-sm text-red-700"
                >
                    <span>{{ formError }}</span>
                    <button
                        v-for="suggestion in formSuggestions"
                        :key="suggestion"
                        type="button"
                        class="cursor-pointer rounded-full border border-red-200 bg-white px-2.5 py-0.5 font-mono text-xs font-medium text-primary hover:bg-indigo-50"
                        @click="applySuggestedAlias(suggestion)"
                    >
                        {{ suggestion }}
                    </button>
                </div>
            </form>

            <!-- Newly Created Result Card -->
            <section
                v-if="lastCreated"
                role="status"
                class="rounded-2xl border border-emerald-200/90 bg-gradient-to-br from-emerald-50 to-white p-4 shadow-sm sm:p-5"
            >
                <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
                    <div class="min-w-0 space-y-1">
                        <a
                            :href="buildShortUrl(lastCreated.code, lastCreated.domain)"
                            target="_blank"
                            rel="noopener noreferrer"
                            class="block break-all font-mono text-lg font-bold text-primary hover:underline"
                            @click="handleShortLinkClick(lastCreated)"
                        >
                            {{ buildShortUrl(lastCreated.code, lastCreated.domain) }}
                        </a>
                        <p class="truncate text-xs text-slate-500">
                            {{ lastCreated.normalizedUrl }}
                        </p>
                        <div class="flex flex-wrap items-center gap-1.5">
                            <p
                                v-if="lastCreated.expiresAt"
                                class="inline-flex items-center gap-1.5 rounded-full border border-amber-200 bg-amber-50 px-2.5 py-0.5 text-[11px] font-medium text-amber-800"
                            >
                                Kedaluwarsa: {{ formatExpirationDate(lastCreated.expiresAt) }}
                            </p>
                            <p
                                v-if="lastCreated.hasPassword"
                                class="inline-flex items-center gap-1 rounded-full border border-indigo-200 bg-indigo-50 px-2.5 py-0.5 text-[11px] font-medium text-indigo-700"
                            >
                                <svg class="h-3 w-3" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <rect x="3" y="11" width="18" height="11" rx="2" ry="2" />
                                    <path d="M7 11V7a5 5 0 0 1 10 0v4" />
                                </svg>
                                Dilindungi password
                            </p>
                            <p
                                v-if="lastCreated.redirectCode && lastCreated.redirectCode !== DEFAULT_REDIRECT_CODE"
                                class="inline-flex items-center rounded-full border border-sky-200 bg-sky-50 px-2.5 py-0.5 font-mono text-[11px] font-medium text-sky-800"
                            >
                                HTTP {{ lastCreated.redirectCode }}
                            </p>
                            <p
                                v-for="tag in lastCreated.tags ?? []"
                                :key="tag.id"
                                class="inline-flex items-center rounded-full border border-violet-200 bg-violet-50 px-2.5 py-0.5 text-[11px] font-medium text-violet-700"
                            >
                                #{{ tag.name }}
                            </p>
                        </div>
                    </div>

                    <div class="flex shrink-0 items-center gap-2">
                        <button
                            type="button"
                            class="cursor-pointer rounded-xl bg-emerald-600 px-4 py-2 text-xs font-semibold text-white transition hover:bg-emerald-700"
                            @click="copyShortUrl(lastCreated.code, `result-${lastCreated.id}`, lastCreated.domain)"
                        >
                            {{ copiedKey === `result-${lastCreated.id}` ? 'Tersalin!' : 'Salin' }}
                        </button>
                        <button
                            type="button"
                            class="cursor-pointer rounded-xl border border-indigo-200 bg-white px-3.5 py-2 text-xs font-semibold text-indigo-700 transition hover:bg-indigo-50"
                            @click="qrTarget = { code: lastCreated.code, linkId: isAuthenticated ? lastCreated.id : undefined, domain: lastCreated.domain }"
                        >
                            QR
                        </button>
                        <button
                            type="button"
                            class="cursor-pointer rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs font-semibold text-slate-700 transition hover:bg-slate-50"
                            @click="openResolveForCode(lastCreated.code)"
                        >
                            {{ lastCreated.hasPassword ? 'Buka Kunci' : 'Cek' }}
                        </button>
                        <a
                            v-if="!lastCreated.hasPassword"
                            :href="buildShortUrl(lastCreated.code, lastCreated.domain)"
                            target="_blank"
                            rel="noopener noreferrer"
                            class="rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs font-semibold text-slate-700 transition hover:bg-slate-50"
                            @click="handleShortLinkClick(lastCreated)"
                        >
                            Buka
                        </a>
                    </div>
                </div>
            </section>

            <!-- Links List (hidden cleanly when Guest has zero links yet) -->
            <section
                v-if="isAuthenticated || links.length > 0"
                class="space-y-4 border-t border-slate-100 pt-6"
            >
                <div class="flex flex-wrap items-center justify-between gap-3">
                    <div class="flex items-center gap-2.5">
                        <h2 class="text-sm font-semibold text-slate-900">
                            {{ isAuthenticated ? 'Tautan Anda' : 'Tautan Terbaru' }}
                        </h2>
                        <span class="rounded-full bg-slate-100 px-2 py-0.5 text-xs font-medium text-slate-600">
                            {{ stats.total }}
                        </span>
                        <span class="rounded-full bg-emerald-50 px-2 py-0.5 text-xs font-medium text-emerald-700">
                            {{ stats.clicks }} klik
                        </span>
                    </div>

                    <div class="flex flex-wrap items-center gap-2">
                        <input
                            v-if="isAuthenticated || links.length > 3"
                            v-model="searchQuery"
                            type="search"
                            placeholder="Cari..."
                            class="w-40 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs text-slate-900 placeholder:text-slate-400 focus:border-primary focus:outline-none sm:w-48"
                        />
                        <select
                            v-if="isAuthenticated"
                            v-model="modeFilter"
                            aria-label="Filter tipe"
                            class="rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs text-slate-600 focus:border-primary focus:outline-none"
                        >
                            <option value="">Semua</option>
                            <option value="auto">Otomatis</option>
                            <option value="custom">Custom</option>
                        </select>
                        <select
                            v-if="isAdmin"
                            v-model="adminScope"
                            aria-label="Cakupan"
                            class="rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs text-slate-600 focus:border-primary focus:outline-none"
                        >
                            <option value="">Milik saya</option>
                            <option value="all">Semua user</option>
                        </select>
                    </div>
                </div>

                <div v-if="listError" role="alert" class="rounded-xl border border-red-200 bg-red-50 px-3.5 py-2 text-xs text-red-700">
                    {{ listError }}
                </div>

                <div v-if="loadingLinks && filteredLinks.length === 0" class="py-6 text-center text-sm text-slate-400">
                    Memuat...
                </div>

                <div v-else-if="filteredLinks.length === 0" class="py-6 text-center text-sm text-slate-400">
                    Belum ada tautan.
                </div>

                <ul v-else class="divide-y divide-slate-100 rounded-2xl border border-slate-200/80 bg-white">
                    <li
                        v-for="item in filteredLinks"
                        :key="item.id"
                        class="space-y-2.5 px-4 py-3.5 transition hover:bg-slate-50/70"
                    >
                        <div class="flex flex-col gap-2.5 sm:flex-row sm:items-center sm:justify-between">
                            <div class="min-w-0 flex-1 space-y-0.5">
                                <div class="flex flex-wrap items-center gap-2">
                                    <span
                                        v-if="isLinkExpired(item.expiresAt)"
                                        class="font-mono text-sm font-semibold text-slate-400 line-through"
                                        :title="`Kedaluwarsa pada ${formatExpirationDate(item.expiresAt)}`"
                                    >
                                        /s/{{ item.code }}
                                    </span>
                                    <button
                                        v-else-if="item.hasPassword"
                                        type="button"
                                        class="cursor-pointer font-mono text-sm font-semibold text-primary hover:underline"
                                        title="Tautan dilindungi password — klik untuk membuka"
                                        @click="openResolveForCode(item.code)"
                                    >
                                        /s/{{ item.code }}
                                    </button>
                                    <a
                                        v-else
                                        :href="buildShortUrl(item.code, item.domain)"
                                        target="_blank"
                                        rel="noopener noreferrer"
                                        class="font-mono text-sm font-semibold text-primary hover:underline"
                                        @click="handleShortLinkClick(item)"
                                    >
                                        {{ item.domain ? `${item.domain}/s/${item.code}` : `/s/${item.code}` }}
                                    </a>
                                    <span
                                        v-if="item.mode === 'custom'"
                                        class="rounded-full bg-indigo-50 px-2 py-0.5 text-[10px] font-semibold text-indigo-700"
                                    >
                                        Custom
                                    </span>
                                    <span
                                        v-if="isAdmin && adminScope === 'all' && !item.userId"
                                        class="rounded-full bg-slate-100 px-2 py-0.5 text-[10px] font-medium text-slate-500"
                                    >
                                        Guest
                                    </span>
                                    <span
                                        v-if="isLinkExpired(item.expiresAt)"
                                        class="inline-flex items-center gap-1 rounded-full border border-red-200 bg-red-50 px-2 py-0.5 text-[10px] font-semibold text-red-700 whitespace-nowrap"
                                        :title="`Kedaluwarsa pada ${formatExpirationDate(item.expiresAt)}`"
                                    >
                                        <span class="h-1.5 w-1.5 rounded-full bg-red-500" aria-hidden="true" />
                                        Kedaluwarsa
                                    </span>
                                    <span
                                        v-else-if="item.expiresAt"
                                        class="rounded-full border border-amber-200 bg-amber-50 px-2 py-0.5 text-[10px] font-medium text-amber-800 whitespace-nowrap"
                                        :title="`Aktif hingga ${formatExpirationDate(item.expiresAt)}`"
                                    >
                                        Exp: {{ formatExpirationDate(item.expiresAt) }}
                                    </span>
                                    <span
                                        v-if="item.hasPassword"
                                        class="inline-flex items-center gap-1 rounded-full border border-indigo-200 bg-indigo-50 px-2 py-0.5 text-[10px] font-semibold text-indigo-700 whitespace-nowrap"
                                        title="Dilindungi password"
                                    >
                                        <svg class="h-2.5 w-2.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                            <rect x="3" y="11" width="18" height="11" rx="2" ry="2" />
                                            <path d="M7 11V7a5 5 0 0 1 10 0v4" />
                                        </svg>
                                        Password
                                    </span>
                                    <span
                                        v-if="item.redirectCode && item.redirectCode !== DEFAULT_REDIRECT_CODE"
                                        class="rounded-full border border-sky-200 bg-sky-50 px-2 py-0.5 font-mono text-[10px] font-semibold text-sky-800 whitespace-nowrap"
                                        :title="`Menggunakan redirect HTTP ${item.redirectCode}`"
                                    >
                                        {{ item.redirectCode }}
                                    </span>
                                    <LinkStatusBadge
                                        v-if="item.lastLinkStatus"
                                        compact
                                        :status="item.lastLinkStatus"
                                        :http-status="item.lastHttpStatus"
                                        :response-time-ms="item.lastResponseTimeMs"
                                        :checked-at="item.lastCheckedAt"
                                        :error="item.lastStatusError"
                                    />
                                    <span
                                        v-for="tag in item.tags ?? []"
                                        :key="tag.id"
                                        class="rounded-full border border-violet-200 bg-violet-50 px-2 py-0.5 text-[10px] font-medium text-violet-700"
                                    >
                                        #{{ tag.name }}
                                    </span>
                                </div>
                                <p class="truncate text-xs text-slate-500" :title="item.normalizedUrl">
                                    {{ truncateUrl(item.normalizedUrl) }}
                                </p>
                                <p
                                    v-if="item.lastAccessedAt"
                                    class="text-[11px] text-slate-400"
                                >
                                    Akses terakhir: {{ formatLastAccessed(item.lastAccessedAt) }}
                                </p>
                            </div>

                            <div class="flex shrink-0 items-center gap-3">
                                <span class="rounded-full bg-slate-100 px-2.5 py-0.5 text-xs font-medium text-slate-600">
                                    {{ item.clicks ?? 0 }} klik
                                </span>

                                <div v-if="confirmDeleteId === item.id" class="flex items-center gap-1.5">
                                    <button
                                        type="button"
                                        class="cursor-pointer rounded-md border border-slate-200 px-2 py-1 text-xs font-medium text-slate-600 hover:bg-slate-100"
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
                                        Hapus
                                    </button>
                                </div>

                                <div v-else class="flex items-center gap-2.5 text-xs font-medium">
                                    <button
                                        v-if="isAuthenticated"
                                        type="button"
                                        class="cursor-pointer text-amber-700 hover:text-amber-900"
                                        @click="
                                            editingExpirationId === item.id
                                                ? closeExpirationEditor()
                                                : openExpirationEditor(item)
                                        "
                                    >
                                        {{ editingExpirationId === item.id ? 'Tutup' : 'Masa aktif' }}
                                    </button>
                                    <button
                                        v-if="isAuthenticated"
                                        type="button"
                                        class="cursor-pointer text-indigo-700 hover:text-indigo-900"
                                        @click="
                                            editingPasswordId === item.id
                                                ? closePasswordEditor()
                                                : openPasswordEditor(item)
                                        "
                                    >
                                        {{ editingPasswordId === item.id ? 'Tutup' : 'Password' }}
                                    </button>
                                    <button
                                        v-if="isAuthenticated"
                                        type="button"
                                        class="cursor-pointer text-sky-700 hover:text-sky-900"
                                        @click="
                                            editingRedirectId === item.id
                                                ? closeRedirectEditor()
                                                : openRedirectEditor(item)
                                        "
                                    >
                                        {{ editingRedirectId === item.id ? 'Tutup' : 'Redirect' }}
                                    </button>
                                    <button
                                        v-if="isAuthenticated"
                                        type="button"
                                        class="cursor-pointer text-emerald-700 hover:text-emerald-900 disabled:cursor-not-allowed disabled:opacity-60"
                                        :disabled="validatingId === item.id"
                                        @click="validateLink(item)"
                                    >
                                        {{ validatingId === item.id ? 'Mengecek...' : 'Validasi' }}
                                    </button>
                                    <button
                                        type="button"
                                        class="cursor-pointer text-indigo-700 hover:text-indigo-900"
                                        @click="qrTarget = { code: item.code, linkId: isAuthenticated ? item.id : undefined, domain: item.domain }"
                                    >
                                        QR
                                    </button>
                                    <button
                                        type="button"
                                        class="cursor-pointer text-slate-500 hover:text-slate-900"
                                        @click="openResolveForCode(item.code)"
                                    >
                                        Cek
                                    </button>
                                    <button
                                        type="button"
                                        class="cursor-pointer text-primary hover:text-primary-hover"
                                        @click="copyShortUrl(item.code, item.id, item.domain)"
                                    >
                                        {{ copiedKey === item.id ? 'Tersalin!' : 'Salin' }}
                                    </button>
                                    <button
                                        type="button"
                                        class="cursor-pointer text-slate-400 hover:text-danger"
                                        @click="
                                            closeExpirationEditor();
                                            closePasswordEditor();
                                            closeRedirectEditor();
                                            confirmDeleteId = item.id
                                        "
                                    >
                                        Hapus
                                    </button>
                                </div>
                            </div>
                        </div>

                        <!-- Inline Expiration Editor -->
                        <div
                            v-if="isAuthenticated && editingExpirationId === item.id"
                            class="space-y-2 rounded-xl border border-slate-200 bg-slate-50 p-3"
                        >
                            <div class="flex flex-wrap items-center gap-2">
                                <input
                                    v-model="editExpirationValue"
                                    type="datetime-local"
                                    aria-label="Ubah waktu kedaluwarsa"
                                    class="rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs text-slate-900 focus:border-primary focus:outline-none focus:ring-2 focus:ring-primary/15"
                                    @input="editExpirationError = ''"
                                />
                                <div class="flex flex-wrap items-center gap-1">
                                    <button
                                        type="button"
                                        class="cursor-pointer rounded-md border border-slate-200 bg-white px-2 py-1 text-[11px] font-medium text-slate-600 hover:bg-slate-100"
                                        @click="setEditExpirationPreset(null)"
                                    >
                                        Permanen
                                    </button>
                                    <button
                                        type="button"
                                        class="cursor-pointer rounded-md border border-slate-200 bg-white px-2 py-1 text-[11px] font-medium text-slate-600 hover:bg-slate-100"
                                        @click="setEditExpirationPreset(60 * 60 * 1000)"
                                    >
                                        +1 jam
                                    </button>
                                    <button
                                        type="button"
                                        class="cursor-pointer rounded-md border border-slate-200 bg-white px-2 py-1 text-[11px] font-medium text-slate-600 hover:bg-slate-100"
                                        @click="setEditExpirationPreset(24 * 60 * 60 * 1000)"
                                    >
                                        +24 jam
                                    </button>
                                    <button
                                        type="button"
                                        class="cursor-pointer rounded-md border border-slate-200 bg-white px-2 py-1 text-[11px] font-medium text-slate-600 hover:bg-slate-100"
                                        @click="setEditExpirationPreset(7 * 24 * 60 * 60 * 1000)"
                                    >
                                        +7 hari
                                    </button>
                                </div>
                                <div class="ml-auto flex items-center gap-1.5">
                                    <button
                                        type="button"
                                        class="cursor-pointer rounded-md border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-600 hover:bg-slate-100"
                                        :disabled="updatingExpirationId === item.id"
                                        @click="closeExpirationEditor"
                                    >
                                        Batal
                                    </button>
                                    <button
                                        type="button"
                                        class="cursor-pointer rounded-md bg-primary px-3 py-1 text-xs font-semibold text-white hover:bg-primary-hover disabled:opacity-60"
                                        :disabled="updatingExpirationId === item.id"
                                        @click="saveExpiration(item)"
                                    >
                                        {{ updatingExpirationId === item.id ? 'Menyimpan...' : 'Simpan' }}
                                    </button>
                                </div>
                            </div>
                            <p v-if="editExpirationError" role="alert" class="text-xs text-danger">
                                {{ editExpirationError }}
                            </p>
                        </div>

                        <!-- Inline Password Editor -->
                        <div
                            v-if="isAuthenticated && editingPasswordId === item.id"
                            class="space-y-2 rounded-xl border border-slate-200 bg-slate-50 p-3"
                        >
                            <div class="flex flex-wrap items-center gap-2">
                                <div class="relative min-w-[180px] flex-1">
                                    <input
                                        v-model="editPasswordValue"
                                        :type="showEditPassword ? 'text' : 'password'"
                                        autocomplete="new-password"
                                        :placeholder="
                                            item.hasPassword
                                                ? 'Password baru (4-72 byte)'
                                                : 'Set password (4-72 byte)'
                                        "
                                        class="w-full rounded-lg border border-slate-200 bg-white py-1.5 pr-9 pl-2.5 text-xs text-slate-900 placeholder:text-slate-400 focus:border-primary focus:outline-none focus:ring-2 focus:ring-primary/15"
                                        @input="editPasswordError = ''"
                                    />
                                    <button
                                        type="button"
                                        class="absolute inset-y-0 right-0 flex cursor-pointer items-center px-2.5 text-slate-400 hover:text-slate-700"
                                        :aria-label="showEditPassword ? 'Sembunyikan password' : 'Tampilkan password'"
                                        @click="showEditPassword = !showEditPassword"
                                    >
                                        <svg v-if="showEditPassword" class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                                            <path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z" />
                                            <circle cx="12" cy="12" r="3" />
                                        </svg>
                                        <svg v-else class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                                            <path d="M17.94 17.94A10.94 10.94 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94" />
                                            <path d="M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19" />
                                            <line x1="1" y1="1" x2="23" y2="23" />
                                        </svg>
                                    </button>
                                </div>
                                <button
                                    v-if="item.hasPassword"
                                    type="button"
                                    class="cursor-pointer rounded-md border border-red-200 bg-white px-2.5 py-1 text-xs font-medium text-red-700 hover:bg-red-50 disabled:opacity-60"
                                    :disabled="updatingPasswordId === item.id"
                                    @click="savePassword(item, true)"
                                >
                                    Hapus password
                                </button>
                                <div class="ml-auto flex items-center gap-1.5">
                                    <button
                                        type="button"
                                        class="cursor-pointer rounded-md border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-600 hover:bg-slate-100"
                                        :disabled="updatingPasswordId === item.id"
                                        @click="closePasswordEditor"
                                    >
                                        Batal
                                    </button>
                                    <button
                                        type="button"
                                        class="cursor-pointer rounded-md bg-primary px-3 py-1 text-xs font-semibold text-white hover:bg-primary-hover disabled:opacity-60"
                                        :disabled="updatingPasswordId === item.id"
                                        @click="savePassword(item, false)"
                                    >
                                        {{ updatingPasswordId === item.id ? 'Menyimpan...' : 'Simpan' }}
                                    </button>
                                </div>
                            </div>
                            <p v-if="editPasswordError" role="alert" class="text-xs text-danger">
                                {{ editPasswordError }}
                            </p>
                        </div>

                        <!-- Inline Redirect Code Editor -->
                        <div
                            v-if="isAuthenticated && editingRedirectId === item.id"
                            class="space-y-2 rounded-xl border border-slate-200 bg-slate-50 p-3"
                        >
                            <div class="flex flex-wrap items-center gap-2">
                                <button
                                    v-for="option in REDIRECT_CODE_OPTIONS"
                                    :key="option.value"
                                    type="button"
                                    class="cursor-pointer rounded-md border px-2.5 py-1 text-xs font-medium transition"
                                    :class="
                                        editRedirectCode === option.value
                                            ? 'border-sky-500 bg-sky-50 text-sky-800'
                                            : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-100'
                                    "
                                    @click="editRedirectCode = option.value"
                                >
                                    {{ option.label }}
                                </button>
                                <div class="ml-auto flex items-center gap-1.5">
                                    <button
                                        type="button"
                                        class="cursor-pointer rounded-md border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-600 hover:bg-slate-100"
                                        :disabled="updatingRedirectId === item.id"
                                        @click="closeRedirectEditor"
                                    >
                                        Batal
                                    </button>
                                    <button
                                        type="button"
                                        class="cursor-pointer rounded-md bg-primary px-3 py-1 text-xs font-semibold text-white hover:bg-primary-hover disabled:opacity-60"
                                        :disabled="updatingRedirectId === item.id"
                                        @click="saveRedirectCode(item)"
                                    >
                                        {{ updatingRedirectId === item.id ? 'Menyimpan...' : 'Simpan' }}
                                    </button>
                                </div>
                            </div>
                            <p v-if="editRedirectError" role="alert" class="text-xs text-danger">
                                {{ editRedirectError }}
                            </p>
                        </div>
                    </li>
                </ul>
            </section>
        </template>

        <QrCodeModal
            v-if="qrTarget"
            :code="qrTarget.code"
            :link-id="qrTarget.linkId"
            :domain="qrTarget.domain"
            @close="qrTarget = null"
        />
    </div>
</template>
