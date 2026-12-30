<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
    ApiError,
    activateShortUrlApi,
    deactivateShortUrlApi,
    deleteShortUrlApi,
    listDomainsApi,
    listShortUrlsApi,
    listTagsApi,
    validateLinkStatusByIdApi,
    type CustomDomainItem,
    type LinkHealthFilter,
    type LinkSortBy,
    type LinkSortDir,
    type LinkStateFilter,
    type LinkTag,
    type PaginationMeta,
    type RedirectCode,
    type ShortCodeMode,
    type ShortUrlItem,
    type ShortUrlSummary,
    type User,
} from '../lib/api'
import {
    buildShortUrl,
    formatExpirationDate,
    formatLastAccessed,
    isLinkExpired,
} from '../lib/shortener'
import LinkDetailModal from './LinkDetailModal.vue'
import LinkEditModal from './LinkEditModal.vue'
import LinkStatusBadge from './LinkStatusBadge.vue'
import QrCodeModal from './QrCodeModal.vue'
import TagManagerModal from './TagManagerModal.vue'

const props = defineProps<{
    currentUser: User
}>()

const emit = defineEmits<{
    error: [message: string]
    success: [message: string]
    'clear-status': []
    'go-shortener': []
    'open-analytics': [linkId: string]
}>()

const isAdmin = computed(() => props.currentUser.role === 'admin')

const links = ref<ShortUrlItem[]>([])
const summary = ref<ShortUrlSummary>({
    total: 0,
    active: 0,
    inactive: 0,
    expired: 0,
    protected: 0,
    auto: 0,
    custom: 0,
    clicks: 0,
    filtered: 0,
})
const pagination = ref<PaginationMeta>({
    page: 1,
    pageSize: 20,
    totalItems: 0,
    totalPages: 0,
    hasNext: false,
    hasPrev: false,
})

const loading = ref(false)
const listError = ref('')

// Filters & Sorting
const scope = ref<'' | 'all'>('')
const searchQuery = ref('')
const modeFilter = ref<'' | ShortCodeMode>('')
const statusFilter = ref<LinkStateFilter>('')
const linkStatusFilter = ref<LinkHealthFilter>('')
const redirectCodeFilter = ref<'' | RedirectCode>('')
const tagFilter = ref('')
const domainFilter = ref('')
const availableTags = ref<LinkTag[]>([])
const availableDomains = ref<CustomDomainItem[]>([])
const sortBy = ref<LinkSortBy>('created_at')
const sortDir = ref<LinkSortDir>('desc')
const page = ref(1)
const pageSize = ref(20)

// Row states
const copiedId = ref<string | null>(null)
const selectedDetailId = ref<string | null>(null)
const editingLink = ref<ShortUrlItem | null>(null)
const qrTarget = ref<{ code: string; linkId?: string; domain?: string } | null>(null)
const showTagManager = ref(false)
const validatingId = ref<string | null>(null)
const togglingActiveId = ref<string | null>(null)
const confirmDeleteId = ref<string | null>(null)
const deletingId = ref<string | null>(null)

const showOwnerColumn = computed(() => isAdmin.value && scope.value === 'all')
const activeColumnCount = computed(() => (showOwnerColumn.value ? 7 : 6))

const hasActiveFilters = computed(() =>
    Boolean(
        searchQuery.value.trim() ||
            modeFilter.value ||
            statusFilter.value ||
            linkStatusFilter.value ||
            redirectCodeFilter.value ||
            tagFilter.value ||
            domainFilter.value ||
            sortBy.value !== 'created_at' ||
            sortDir.value !== 'desc',
    ),
)

const rangeText = computed(() => {
    const total = pagination.value.totalItems
    if (total === 0 || links.value.length === 0) {
        return 'Menampilkan 0 tautan'
    }
    const start = (pagination.value.page - 1) * pagination.value.pageSize + 1
    const end = Math.min(start + links.value.length - 1, total)
    return `Menampilkan ${start.toLocaleString('id-ID')}–${end.toLocaleString('id-ID')} dari ${total.toLocaleString('id-ID')} tautan`
})

let searchTimer: ReturnType<typeof setTimeout> | null = null
let copiedTimer: ReturnType<typeof setTimeout> | null = null
let fetchSeq = 0

function extractErrorMessage(err: unknown, fallback: string): string {
    if (err instanceof ApiError) return err.message
    return fallback
}

function linkIsExpired(item: ShortUrlItem): boolean {
    if (typeof item.isExpired === 'boolean') return item.isExpired
    return isLinkExpired(item.expiresAt)
}

function formatCreatedDate(iso: string): string {
    const date = new Date(iso)
    if (Number.isNaN(date.getTime())) return '-'
    return date.toLocaleString('id-ID', {
        dateStyle: 'medium',
        timeStyle: 'short',
    })
}

async function loadLinks() {
    const seq = ++fetchSeq
    loading.value = true
    listError.value = ''

    try {
        const res = await listShortUrlsApi({
            search: searchQuery.value,
            mode: modeFilter.value,
            scope: isAdmin.value ? scope.value : '',
            status: statusFilter.value,
            linkStatus: linkStatusFilter.value,
            redirectCode: redirectCodeFilter.value,
            tag: tagFilter.value,
            domainId: domainFilter.value,
            sortBy: sortBy.value,
            sortDir: sortDir.value,
            page: page.value,
            pageSize: pageSize.value,
        })
        if (seq !== fetchSeq) return

        links.value = res.urls
        summary.value = {
            total: res.summary.total ?? 0,
            active: res.summary.active ?? 0,
            inactive: res.summary.inactive ?? 0,
            expired: res.summary.expired ?? 0,
            protected: res.summary.protected ?? 0,
            auto: res.summary.auto ?? 0,
            custom: res.summary.custom ?? 0,
            clicks: res.summary.clicks ?? 0,
            filtered: res.summary.filtered ?? res.urls.length,
        }
        if (res.pagination) {
            pagination.value = res.pagination
        } else {
            const totalItems = res.summary.filtered ?? res.urls.length
            pagination.value = {
                page: page.value,
                pageSize: pageSize.value,
                totalItems,
                totalPages: totalItems > 0 ? Math.ceil(totalItems / pageSize.value) : 0,
                hasNext: false,
                hasPrev: page.value > 1,
            }
        }
    } catch (err) {
        if (seq !== fetchSeq) return
        listError.value = extractErrorMessage(err, 'Gagal memuat daftar tautan.')
    } finally {
        if (seq === fetchSeq) {
            loading.value = false
        }
    }
}

function resetFilters() {
    searchQuery.value = ''
    modeFilter.value = ''
    statusFilter.value = ''
    linkStatusFilter.value = ''
    redirectCodeFilter.value = ''
    tagFilter.value = ''
    domainFilter.value = ''
    sortBy.value = 'created_at'
    sortDir.value = 'desc'
    page.value = 1
    if (searchTimer) {
        clearTimeout(searchTimer)
        searchTimer = null
    }
    void loadLinks()
}

function setScope(nextScope: '' | 'all') {
    if (scope.value === nextScope) return
    scope.value = nextScope
    page.value = 1
    confirmDeleteId.value = null
    void loadLinks()
}

function toggleSortDir() {
    sortDir.value = sortDir.value === 'desc' ? 'asc' : 'desc'
}

function goToPage(nextPage: number) {
    if (nextPage < 1) return
    if (pagination.value.totalPages > 0 && nextPage > pagination.value.totalPages) return
    if (nextPage === page.value) return
    page.value = nextPage
    confirmDeleteId.value = null
    void loadLinks()
}

async function copyShortUrl(item: ShortUrlItem) {
    const fullUrl = buildShortUrl(item.code, item.domain)
    try {
        await navigator.clipboard.writeText(fullUrl)
        copiedId.value = item.id
        if (copiedTimer) clearTimeout(copiedTimer)
        copiedTimer = setTimeout(() => {
            if (copiedId.value === item.id) copiedId.value = null
        }, 1800)
    } catch {
        emit('error', 'Gagal menyalin tautan ke clipboard.')
    }
}

async function handleValidateStatus(item: ShortUrlItem) {
    emit('clear-status')
    validatingId.value = item.id
    try {
        const res = await validateLinkStatusByIdApi(item.id)
        const idx = links.value.findIndex((row) => row.id === item.id)
        if (idx !== -1) {
            const existing = links.value[idx]
            if (existing) {
                links.value[idx] = {
                    ...existing,
                    lastLinkStatus: res.status,
                    lastHttpStatus: res.httpStatus,
                    lastCheckedAt: res.checkedAt,
                    lastStatusError: res.error,
                    lastResponseTimeMs: res.responseTimeMs,
                }
            }
        }
        emit('success', `Status tautan /s/${item.code} diperbarui (${res.status}).`)
    } catch (err) {
        emit('error', extractErrorMessage(err, 'Gagal memeriksa status tautan.'))
    } finally {
        validatingId.value = null
    }
}

function handleDetailUpdated(updated: ShortUrlItem) {
    const idx = links.value.findIndex((row) => row.id === updated.id)
    if (idx !== -1) {
        links.value[idx] = updated
    }
    void loadLinks()
}

function handleOpenEditFromDetail(item: ShortUrlItem) {
    selectedDetailId.value = null
    editingLink.value = item
}

function handleOpenQrFromDetail(item: ShortUrlItem) {
    selectedDetailId.value = null
    qrTarget.value = { code: item.code, linkId: item.id, domain: item.domain }
}

function handleOpenAnalyticsFromDetail(item: ShortUrlItem) {
    selectedDetailId.value = null
    emit('open-analytics', item.id)
}

function handleTagsChanged(tags: LinkTag[]) {
    availableTags.value = tags
    if (tagFilter.value && !tags.some((t) => t.slug === tagFilter.value)) {
        tagFilter.value = ''
    }
    void loadLinks()
}

async function loadFilterOptions() {
    try {
        const [tagRes, domRes] = await Promise.all([
            listTagsApi(),
            listDomainsApi(),
        ])
        availableTags.value = tagRes.tags
        availableDomains.value = domRes.domains
    } catch {
        // Biarkan daftar filter kosong jika endpoint sementara tidak tersedia
    }
}

function handleLinkEdited(updated: ShortUrlItem) {
    const idx = links.value.findIndex((row) => row.id === updated.id)
    if (idx !== -1) {
        const prev = links.value[idx]
        links.value[idx] = {
            ...updated,
            owner: updated.owner ?? prev?.owner,
        }
    }
    void loadLinks()
}

async function handleToggleActive(item: ShortUrlItem) {
    emit('clear-status')
    togglingActiveId.value = item.id
    try {
        const res =
            item.isActive === false
                ? await activateShortUrlApi(item.id)
                : await deactivateShortUrlApi(item.id)
        emit('success', `${res.message} (/s/${item.code})`)
        await loadLinks()
    } catch (err) {
        emit('error', extractErrorMessage(err, 'Gagal mengubah status aktif tautan.'))
    } finally {
        togglingActiveId.value = null
    }
}

async function handleDelete(item: ShortUrlItem) {
    emit('clear-status')
    deletingId.value = item.id
    try {
        const res = await deleteShortUrlApi(item.id)
        confirmDeleteId.value = null
        emit('success', `${res.message} (/s/${item.code})`)
        if (links.value.length === 1 && page.value > 1) {
            page.value -= 1
        }
        await loadLinks()
    } catch (err) {
        emit('error', extractErrorMessage(err, 'Gagal menghapus tautan.'))
    } finally {
        deletingId.value = null
    }
}

watch(searchQuery, () => {
    if (searchTimer) clearTimeout(searchTimer)
    searchTimer = setTimeout(() => {
        page.value = 1
        void loadLinks()
    }, 250)
})

watch(
    [modeFilter, statusFilter, linkStatusFilter, redirectCodeFilter, tagFilter, domainFilter, sortBy, sortDir, pageSize],
    () => {
        page.value = 1
        void loadLinks()
    },
)

watch(
    () => props.currentUser.role,
    (nextRole) => {
        if (nextRole !== 'admin' && scope.value === 'all') {
            scope.value = ''
        }
        page.value = 1
        void loadLinks()
    },
)

onMounted(() => {
    void loadLinks()
    void loadFilterOptions()
})

onBeforeUnmount(() => {
    if (searchTimer) clearTimeout(searchTimer)
    if (copiedTimer) clearTimeout(copiedTimer)
})
</script>

<template>
    <div class="space-y-5">
        <!-- Header -->
        <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
            <div>
                <h2 class="text-base font-semibold text-slate-900">
                    Manajemen Tautan
                </h2>
                <p class="mt-0.5 text-xs text-slate-500">
                    {{
                        showOwnerColumn
                            ? 'Menampilkan seluruh short URL dari semua pengguna dan guest.'
                            : 'Lihat, cari, filter, urutkan, dan kelola seluruh short URL milik Anda.'
                    }}
                </p>
            </div>
            <div class="flex flex-wrap items-center gap-2">
                <div
                    v-if="isAdmin"
                    class="inline-flex rounded-lg border border-slate-200 bg-slate-100 p-0.5 text-xs font-medium"
                    role="group"
                    aria-label="Cakupan daftar tautan"
                >
                    <button
                        type="button"
                        class="cursor-pointer rounded-md px-3 py-1.5 transition"
                        :class="
                            scope === ''
                                ? 'bg-surface text-slate-900 shadow-xs'
                                : 'text-slate-500 hover:text-slate-800'
                        "
                        @click="setScope('')"
                    >
                        Link Saya
                    </button>
                    <button
                        type="button"
                        class="cursor-pointer rounded-md px-3 py-1.5 transition"
                        :class="
                            scope === 'all'
                                ? 'bg-surface text-slate-900 shadow-xs'
                                : 'text-slate-500 hover:text-slate-800'
                        "
                        @click="setScope('all')"
                    >
                        Semua Pengguna
                    </button>
                </div>

                <button
                    type="button"
                    class="btn-secondary w-auto px-3.5 py-2 text-xs"
                    :disabled="loading"
                    @click="loadLinks"
                >
                    {{ loading ? 'Memuat...' : 'Muat Ulang' }}
                </button>
                <button
                    type="button"
                    class="btn-primary w-auto px-3.5 py-2 text-xs"
                    @click="emit('go-shortener')"
                >
                    + Buat Link
                </button>
            </div>
        </div>

        <!-- Ringkasan KPI -->
        <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
            <div class="rounded-xl border border-slate-200 bg-surface p-3.5">
                <p class="text-[11px] font-medium text-slate-500">Total Link</p>
                <p class="mt-1 text-xl font-semibold text-slate-900">
                    {{ summary.total.toLocaleString('id-ID') }}
                </p>
            </div>
            <div class="rounded-xl border border-emerald-200 bg-emerald-50/60 p-3.5">
                <p class="text-[11px] font-medium text-emerald-700">Aktif</p>
                <p class="mt-1 text-xl font-semibold text-emerald-900">
                    {{ (summary.active ?? 0).toLocaleString('id-ID') }}
                </p>
            </div>
            <div class="rounded-xl border border-slate-300 bg-slate-100/80 p-3.5">
                <p class="text-[11px] font-medium text-slate-600">Nonaktif</p>
                <p class="mt-1 text-xl font-semibold text-slate-900">
                    {{ (summary.inactive ?? 0).toLocaleString('id-ID') }}
                </p>
            </div>
            <div class="rounded-xl border border-red-200 bg-red-50/60 p-3.5">
                <p class="text-[11px] font-medium text-red-700">Kedaluwarsa</p>
                <p class="mt-1 text-xl font-semibold text-red-900">
                    {{ (summary.expired ?? 0).toLocaleString('id-ID') }}
                </p>
            </div>
            <div class="rounded-xl border border-amber-200 bg-amber-50/60 p-3.5">
                <p class="text-[11px] font-medium text-amber-700">Berpassword</p>
                <p class="mt-1 text-xl font-semibold text-amber-900">
                    {{ (summary.protected ?? 0).toLocaleString('id-ID') }}
                </p>
            </div>
            <div class="rounded-xl border border-indigo-200 bg-indigo-50/60 p-3.5">
                <p class="text-[11px] font-medium text-indigo-700">Total Klik</p>
                <p class="mt-1 text-xl font-semibold text-indigo-900">
                    {{ summary.clicks.toLocaleString('id-ID') }}
                </p>
            </div>
        </div>

        <!-- Toolbar Pencarian, Filter, & Sorting -->
        <div class="space-y-2.5 rounded-xl border border-slate-200 bg-slate-50/70 p-3.5">
            <div class="grid grid-cols-1 gap-2.5 md:grid-cols-12">
                <div class="md:col-span-5">
                    <label for="links-search" class="sr-only">Cari tautan</label>
                    <input
                        id="links-search"
                        v-model="searchQuery"
                        type="search"
                        class="form-input bg-surface py-2 text-xs"
                        :placeholder="
                            showOwnerColumn
                                ? 'Cari kode, URL tujuan, username, atau email pemilik...'
                                : 'Cari short code atau URL tujuan...'
                        "
                    />
                </div>
                <div class="md:col-span-2">
                    <label for="links-mode-filter" class="sr-only">Filter mode</label>
                    <select
                        id="links-mode-filter"
                        v-model="modeFilter"
                        class="form-input bg-surface py-2 text-xs"
                    >
                        <option value="">Semua Mode</option>
                        <option value="auto">Auto</option>
                        <option value="custom">Custom</option>
                    </select>
                </div>
                <div class="md:col-span-2">
                    <label for="links-status-filter" class="sr-only">Filter status tautan</label>
                    <select
                        id="links-status-filter"
                        v-model="statusFilter"
                        class="form-input bg-surface py-2 text-xs"
                    >
                        <option value="">Semua Status</option>
                        <option value="active">Aktif</option>
                        <option value="inactive">Nonaktif</option>
                        <option value="expired">Kedaluwarsa</option>
                        <option value="protected">Berpassword</option>
                        <option value="public">Publik</option>
                    </select>
                </div>
                <div class="md:col-span-3 flex items-center gap-2">
                    <label for="links-sort-by" class="sr-only">Urutkan berdasarkan</label>
                    <select
                        id="links-sort-by"
                        v-model="sortBy"
                        class="form-input bg-surface py-2 text-xs"
                    >
                        <option value="created_at">Urut: Dibuat</option>
                        <option value="updated_at">Urut: Diperbarui</option>
                        <option value="clicks">Urut: Klik</option>
                        <option value="code">Urut: Kode</option>
                        <option value="expires_at">Urut: Kedaluwarsa</option>
                        <option value="last_accessed_at">Urut: Terakhir Diakses</option>
                    </select>
                    <button
                        type="button"
                        class="shrink-0 cursor-pointer rounded-lg border border-slate-300 bg-surface px-2.5 py-2 text-xs font-medium text-slate-700 transition hover:bg-slate-100"
                        :title="sortDir === 'desc' ? 'Urutan menurun (DESC)' : 'Urutan menaik (ASC)'"
                        @click="toggleSortDir"
                    >
                        {{ sortDir === 'desc' ? '↓ DESC' : '↑ ASC' }}
                    </button>
                </div>
            </div>

            <div class="flex flex-wrap items-center gap-2.5">
                <div class="min-w-36 flex-1 sm:flex-none">
                    <label for="links-health-filter" class="sr-only">Filter kesehatan link</label>
                    <select
                        id="links-health-filter"
                        v-model="linkStatusFilter"
                        class="form-input bg-surface py-1.5 text-xs"
                    >
                        <option value="">Semua Kesehatan</option>
                        <option value="active">Aktif</option>
                        <option value="redirect">Redirect</option>
                        <option value="broken">Rusak</option>
                        <option value="timeout">Timeout</option>
                        <option value="unreachable">Tak terjangkau</option>
                        <option value="unsafe">Tidak aman</option>
                        <option value="unchecked">Belum dicek</option>
                    </select>
                </div>
                <div class="min-w-36 flex-1 sm:flex-none">
                    <label for="links-redirect-filter" class="sr-only">Filter kode redirect</label>
                    <select
                        id="links-redirect-filter"
                        v-model="redirectCodeFilter"
                        class="form-input bg-surface py-1.5 text-xs"
                    >
                        <option value="">Semua Redirect</option>
                        <option :value="301">301 Permanen</option>
                        <option :value="302">302 Standar</option>
                        <option :value="307">307 Sementara</option>
                    </select>
                </div>
                <div class="min-w-36 flex-1 sm:flex-none">
                    <label for="links-tag-filter" class="sr-only">Filter tag</label>
                    <select
                        id="links-tag-filter"
                        v-model="tagFilter"
                        class="form-input bg-surface py-1.5 text-xs"
                    >
                        <option value="">Semua Tag</option>
                        <option
                            v-for="tag in availableTags"
                            :key="tag.id"
                            :value="tag.slug"
                        >
                            #{{ tag.name }}
                        </option>
                    </select>
                </div>
                <div class="min-w-40 flex-1 sm:flex-none">
                    <label for="links-domain-filter" class="sr-only">Filter domain</label>
                    <select
                        id="links-domain-filter"
                        v-model="domainFilter"
                        class="form-input bg-surface py-1.5 text-xs"
                    >
                        <option value="">Semua Domain</option>
                        <option value="default">Domain Default</option>
                        <option
                            v-for="dom in availableDomains"
                            :key="dom.id"
                            :value="dom.id"
                        >
                            {{ dom.domain }}
                        </option>
                    </select>
                </div>
                <button
                    type="button"
                    class="cursor-pointer rounded-lg border border-slate-300 bg-surface px-2.5 py-1.5 text-xs font-medium text-slate-700 transition hover:bg-slate-100"
                    @click="showTagManager = true"
                >
                    Kelola Tag
                </button>

                <button
                    v-if="hasActiveFilters"
                    type="button"
                    class="ml-auto cursor-pointer text-xs font-medium text-primary hover:underline"
                    @click="resetFilters"
                >
                    Reset Filter
                </button>
            </div>
        </div>

        <div v-if="listError" role="alert" class="alert alert-error mb-0">
            {{ listError }}
        </div>

        <!-- Tabel Daftar Tautan -->
        <div class="overflow-x-auto rounded-xl border border-slate-200">
            <table class="min-w-full divide-y divide-slate-200 text-left text-sm">
                <thead class="bg-slate-50 text-xs font-medium text-slate-500">
                    <tr>
                        <th scope="col" class="px-4 py-3">Short Link</th>
                        <th scope="col" class="px-4 py-3">Tujuan</th>
                        <th v-if="showOwnerColumn" scope="col" class="px-4 py-3">Pemilik</th>
                        <th scope="col" class="px-4 py-3">Status</th>
                        <th scope="col" class="px-4 py-3 text-right">Klik</th>
                        <th scope="col" class="px-4 py-3">Kedaluwarsa</th>
                        <th scope="col" class="px-4 py-3 text-right">Aksi</th>
                    </tr>
                </thead>
                <tbody class="divide-y divide-slate-200 bg-surface">
                    <tr v-if="loading && links.length === 0">
                        <td :colspan="activeColumnCount" class="px-4 py-8 text-center text-sm text-slate-500">
                            Memuat daftar tautan...
                        </td>
                    </tr>
                    <tr v-else-if="links.length === 0">
                        <td :colspan="activeColumnCount" class="px-4 py-8 text-center">
                            <p class="text-sm font-medium text-slate-700">
                                {{
                                    hasActiveFilters
                                        ? 'Tidak ada tautan yang cocok dengan filter.'
                                        : 'Belum ada tautan yang dibuat.'
                                }}
                            </p>
                            <div class="mt-2.5 flex items-center justify-center gap-3 text-xs">
                                <button
                                    v-if="hasActiveFilters"
                                    type="button"
                                    class="btn-link"
                                    @click="resetFilters"
                                >
                                    Reset filter
                                </button>
                                <button
                                    type="button"
                                    class="btn-link"
                                    @click="emit('go-shortener')"
                                >
                                    Buat short URL baru
                                </button>
                            </div>
                        </td>
                    </tr>
                    <tr
                        v-for="item in links"
                        :key="item.id"
                        class="align-top transition hover:bg-slate-50/70"
                    >
                        <td class="px-4 py-3 whitespace-nowrap">
                            <div class="flex items-center gap-1.5">
                                <a
                                    :href="buildShortUrl(item.code, item.domain)"
                                    target="_blank"
                                    rel="noopener noreferrer"
                                    class="font-mono text-xs font-semibold text-primary hover:underline"
                                >
                                    {{ item.domain ? `${item.domain}/s/${item.code}` : `/s/${item.code}` }}
                                </a>
                                <button
                                    type="button"
                                    class="cursor-pointer rounded border border-slate-200 bg-slate-50 px-1.5 py-0.5 text-[10px] font-medium text-slate-600 transition hover:bg-slate-100"
                                    @click="copyShortUrl(item)"
                                >
                                    {{ copiedId === item.id ? 'Tersalin' : 'Salin' }}
                                </button>
                            </div>
                            <div class="mt-1.5 flex flex-wrap items-center gap-1">
                                <span
                                    class="rounded-full px-1.5 py-0.5 text-[10px] font-semibold uppercase"
                                    :class="
                                        item.mode === 'custom'
                                            ? 'bg-indigo-50 text-indigo-700'
                                            : 'bg-slate-100 text-slate-600'
                                    "
                                >
                                    {{ item.mode }}
                                </span>
                                <span
                                    class="rounded-full bg-slate-100 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-slate-600"
                                    title="Kode HTTP redirect"
                                >
                                    {{ item.redirectCode || 302 }}
                                </span>
                                <span
                                    v-if="item.hasPassword"
                                    class="rounded-full border border-amber-200 bg-amber-50 px-1.5 py-0.5 text-[10px] font-semibold text-amber-800"
                                    title="Dilindungi password"
                                >
                                    Terkunci
                                </span>
                            </div>
                        </td>

                        <td class="max-w-xs px-4 py-3">
                            <p
                                class="truncate text-xs font-medium text-slate-800"
                                :title="item.originalUrl"
                            >
                                {{ item.originalUrl }}
                            </p>
                            <p class="mt-1 text-[11px] text-slate-400">
                                Dibuat {{ formatCreatedDate(item.createdAt) }}
                            </p>
                            <div v-if="item.tags?.length" class="mt-1.5 flex flex-wrap gap-1">
                                <button
                                    v-for="tag in item.tags"
                                    :key="tag.id"
                                    type="button"
                                    class="cursor-pointer rounded-full border border-violet-200 bg-violet-50 px-1.5 py-0.5 text-[10px] font-medium text-violet-700 hover:bg-violet-100"
                                    @click="tagFilter = tag.slug"
                                >
                                    #{{ tag.name }}
                                </button>
                            </div>
                        </td>

                        <td v-if="showOwnerColumn" class="px-4 py-3 whitespace-nowrap">
                            <template v-if="item.owner">
                                <p class="text-xs font-medium text-slate-800">
                                    @{{ item.owner.username }}
                                </p>
                                <p class="text-[11px] text-slate-500">
                                    {{ item.owner.email }}
                                </p>
                            </template>
                            <span
                                v-else
                                class="rounded-full bg-slate-100 px-2 py-0.5 text-[10px] font-semibold text-slate-600"
                            >
                                Guest
                            </span>
                        </td>

                        <td class="px-4 py-3 whitespace-nowrap">
                            <div class="flex flex-col items-start gap-1">
                                <span
                                    v-if="item.isActive === false"
                                    class="inline-flex items-center rounded-full border border-slate-300 bg-slate-100 px-2 py-0.5 text-[10px] font-semibold text-slate-700"
                                >
                                    Nonaktif
                                </span>
                                <span
                                    class="inline-flex items-center rounded-full border px-2 py-0.5 text-[10px] font-semibold"
                                    :class="
                                        linkIsExpired(item)
                                            ? 'border-red-200 bg-red-50 text-red-700'
                                            : 'border-emerald-200 bg-emerald-50 text-emerald-800'
                                    "
                                >
                                    {{ linkIsExpired(item) ? 'Kedaluwarsa' : 'Aktif' }}
                                </span>
                                <LinkStatusBadge
                                    v-if="item.lastLinkStatus"
                                    :status="item.lastLinkStatus"
                                    :http-status="item.lastHttpStatus"
                                    :response-time-ms="item.lastResponseTimeMs"
                                    :checked-at="item.lastCheckedAt"
                                    :error="item.lastStatusError"
                                    compact
                                />
                                <span v-else class="text-[11px] text-slate-400">
                                    Belum dicek
                                </span>
                            </div>
                        </td>

                        <td class="px-4 py-3 text-right whitespace-nowrap">
                            <p class="font-mono text-xs font-semibold text-slate-900">
                                {{ item.clicks.toLocaleString('id-ID') }}
                            </p>
                            <p
                                v-if="item.lastAccessedAt"
                                class="mt-0.5 text-[10px] text-slate-400"
                                :title="`Terakhir diakses: ${formatLastAccessed(item.lastAccessedAt)}`"
                            >
                                {{ formatLastAccessed(item.lastAccessedAt) }}
                            </p>
                        </td>

                        <td class="px-4 py-3 text-xs whitespace-nowrap text-slate-600">
                            <span :class="linkIsExpired(item) ? 'font-medium text-red-700' : ''">
                                {{ formatExpirationDate(item.expiresAt) }}
                            </span>
                        </td>

                        <td class="px-4 py-3 text-right whitespace-nowrap">
                            <div
                                v-if="confirmDeleteId === item.id"
                                class="inline-flex items-center gap-1.5"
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
                                    @click="handleDelete(item)"
                                >
                                    {{ deletingId === item.id ? 'Menghapus...' : 'Ya, Hapus' }}
                                </button>
                            </div>
                            <div v-else class="inline-flex flex-wrap items-center justify-end gap-2">
                                <button
                                    type="button"
                                    class="cursor-pointer text-xs font-medium text-primary hover:underline"
                                    @click="selectedDetailId = item.id"
                                >
                                    Detail
                                </button>
                                <button
                                    type="button"
                                    class="cursor-pointer text-xs font-medium text-emerald-700 hover:underline"
                                    @click="emit('open-analytics', item.id)"
                                >
                                    Stat
                                </button>
                                <button
                                    type="button"
                                    class="cursor-pointer text-xs font-medium text-indigo-700 hover:underline"
                                    @click="qrTarget = { code: item.code, linkId: item.id, domain: item.domain }"
                                >
                                    QR
                                </button>
                                <button
                                    type="button"
                                    class="cursor-pointer text-xs font-medium text-slate-700 hover:text-primary hover:underline"
                                    @click="editingLink = item"
                                >
                                    Edit
                                </button>
                                <button
                                    type="button"
                                    class="cursor-pointer text-xs font-medium hover:underline disabled:opacity-50"
                                    :class="
                                        item.isActive === false
                                            ? 'text-emerald-700'
                                            : 'text-amber-700'
                                    "
                                    :disabled="togglingActiveId === item.id"
                                    @click="handleToggleActive(item)"
                                >
                                    {{
                                        togglingActiveId === item.id
                                            ? '...'
                                            : item.isActive === false
                                                ? 'Aktifkan'
                                                : 'Nonaktifkan'
                                    }}
                                </button>
                                <button
                                    type="button"
                                    class="cursor-pointer text-xs font-medium text-slate-700 hover:text-primary hover:underline disabled:opacity-50"
                                    :disabled="validatingId === item.id"
                                    @click="handleValidateStatus(item)"
                                >
                                    {{ validatingId === item.id ? 'Mengecek...' : 'Cek' }}
                                </button>
                                <button
                                    type="button"
                                    class="cursor-pointer text-xs font-medium text-danger hover:underline disabled:opacity-50"
                                    :disabled="validatingId === item.id || togglingActiveId === item.id"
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

        <!-- Pagination Footer -->
        <div class="flex flex-col gap-3 text-xs text-slate-600 sm:flex-row sm:items-center sm:justify-between">
            <div class="flex flex-wrap items-center gap-3">
                <span>{{ rangeText }}</span>
                <label class="inline-flex items-center gap-1.5">
                    <span class="text-slate-500">Per halaman</span>
                    <select
                        v-model.number="pageSize"
                        class="rounded-md border border-slate-300 bg-surface px-2 py-1 text-xs text-slate-700 focus:border-primary focus:ring-2 focus:ring-primary/20 focus:outline-none"
                    >
                        <option :value="10">10</option>
                        <option :value="20">20</option>
                        <option :value="50">50</option>
                    </select>
                </label>
            </div>

            <div class="flex items-center gap-2">
                <button
                    type="button"
                    class="cursor-pointer rounded-lg border border-slate-300 bg-surface px-3 py-1.5 font-medium text-slate-700 transition hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-50"
                    :disabled="loading || !pagination.hasPrev"
                    @click="goToPage(page - 1)"
                >
                    Sebelumnya
                </button>
                <span class="px-1 font-medium text-slate-700">
                    Hal {{ pagination.totalPages > 0 ? pagination.page : 0 }} / {{ pagination.totalPages }}
                </span>
                <button
                    type="button"
                    class="cursor-pointer rounded-lg border border-slate-300 bg-surface px-3 py-1.5 font-medium text-slate-700 transition hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-50"
                    :disabled="loading || !pagination.hasNext"
                    @click="goToPage(page + 1)"
                >
                    Berikutnya
                </button>
            </div>
        </div>
        <!-- Modal Detail Tautan -->
        <LinkDetailModal
            v-if="selectedDetailId"
            :link-id="selectedDetailId"
            @close="selectedDetailId = null"
            @edit="handleOpenEditFromDetail"
            @qr="handleOpenQrFromDetail"
            @analytics="handleOpenAnalyticsFromDetail"
            @updated="handleDetailUpdated"
            @error="(msg) => emit('error', msg)"
            @success="(msg) => emit('success', msg)"
        />

        <!-- Modal Edit Tautan -->
        <LinkEditModal
            v-if="editingLink"
            :link="editingLink"
            @close="editingLink = null"
            @updated="handleLinkEdited"
            @success="(msg) => emit('success', msg)"
        />

        <!-- Modal QR Code -->
        <QrCodeModal
            v-if="qrTarget"
            :code="qrTarget.code"
            :link-id="qrTarget.linkId"
            :domain="qrTarget.domain"
            @close="qrTarget = null"
        />

        <!-- Modal Kelola Tag -->
        <TagManagerModal
            v-if="showTagManager"
            @close="showTagManager = false"
            @changed="handleTagsChanged"
        />
    </div>
</template>
