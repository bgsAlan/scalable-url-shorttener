<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
    ApiError,
    activateShortUrlApi,
    deactivateShortUrlApi,
    getShortUrlDetailApi,
    validateLinkStatusByIdApi,
    type ShortUrlItem,
} from '../lib/api'
import {
    buildShortUrl,
    formatExpirationDate,
    formatLastAccessed,
    isLinkExpired,
} from '../lib/shortener'
import LinkStatusBadge from './LinkStatusBadge.vue'

const props = defineProps<{
    linkId: string
}>()

const emit = defineEmits<{
    close: []
    edit: [item: ShortUrlItem]
    qr: [item: ShortUrlItem]
    analytics: [item: ShortUrlItem]
    updated: [item: ShortUrlItem]
    error: [message: string]
    success: [message: string]
}>()

const detail = ref<ShortUrlItem | null>(null)
const loading = ref(false)
const errorMessage = ref('')
const validating = ref(false)
const togglingActive = ref(false)
const copiedField = ref<'short' | 'original' | null>(null)

let copiedTimer: ReturnType<typeof setTimeout> | null = null
let fetchSeq = 0

const shortUrl = computed(() =>
    detail.value ? buildShortUrl(detail.value.code, detail.value.domain) : '',
)

const expired = computed(() => {
    if (!detail.value) return false
    if (typeof detail.value.isExpired === 'boolean') return detail.value.isExpired
    return isLinkExpired(detail.value.expiresAt)
})

const inactive = computed(() => detail.value?.isActive === false)

const redirectLabel = computed(() => {
    const code = detail.value?.redirectCode || 302
    switch (code) {
        case 301:
            return '301 Permanen'
        case 307:
            return '307 Sementara'
        default:
            return '302 Standar'
    }
})

function formatDateTime(iso?: string | null): string {
    if (!iso) return '-'
    const date = new Date(iso)
    if (Number.isNaN(date.getTime())) return '-'
    return date.toLocaleString('id-ID', {
        dateStyle: 'medium',
        timeStyle: 'short',
    })
}

async function loadDetail() {
    const seq = ++fetchSeq
    loading.value = true
    errorMessage.value = ''
    try {
        const res = await getShortUrlDetailApi(props.linkId)
        if (seq !== fetchSeq) return
        detail.value = res.url
    } catch (err) {
        if (seq !== fetchSeq) return
        detail.value = null
        errorMessage.value =
            err instanceof ApiError
                ? err.message
                : 'Gagal memuat detail tautan.'
    } finally {
        if (seq === fetchSeq) {
            loading.value = false
        }
    }
}

async function copyText(text: string, field: 'short' | 'original') {
    if (!text) return
    try {
        await navigator.clipboard.writeText(text)
        copiedField.value = field
        if (copiedTimer) clearTimeout(copiedTimer)
        copiedTimer = setTimeout(() => {
            if (copiedField.value === field) copiedField.value = null
        }, 1800)
    } catch {
        emit('error', 'Gagal menyalin ke clipboard.')
    }
}

async function handleValidate() {
    if (!detail.value) return
    validating.value = true
    try {
        const res = await validateLinkStatusByIdApi(detail.value.id)
        const updated: ShortUrlItem = {
            ...detail.value,
            lastLinkStatus: res.status,
            lastHttpStatus: res.httpStatus,
            lastCheckedAt: res.checkedAt,
            lastStatusError: res.error,
            lastResponseTimeMs: res.responseTimeMs,
        }
        detail.value = updated
        emit('updated', updated)
        emit('success', `Status tautan /s/${updated.code} diperbarui (${res.status}).`)
    } catch (err) {
        emit(
            'error',
            err instanceof ApiError
                ? err.message
                : 'Gagal memeriksa status tautan.',
        )
    } finally {
        validating.value = false
    }
}

async function handleToggleActive() {
    if (!detail.value) return
    togglingActive.value = true
    try {
        const res = inactive.value
            ? await activateShortUrlApi(detail.value.id)
            : await deactivateShortUrlApi(detail.value.id)
        detail.value = {
            ...detail.value,
            ...res.url,
            owner: res.url.owner ?? detail.value.owner,
        }
        emit('updated', detail.value)
        emit('success', `${res.message} (/s/${detail.value.code})`)
    } catch (err) {
        emit(
            'error',
            err instanceof ApiError
                ? err.message
                : 'Gagal mengubah status aktif tautan.',
        )
    } finally {
        togglingActive.value = false
    }
}

function handleKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape') {
        emit('close')
    }
}

watch(
    () => props.linkId,
    () => {
        void loadDetail()
    },
)

onMounted(() => {
    window.addEventListener('keydown', handleKeydown)
    void loadDetail()
})

onBeforeUnmount(() => {
    window.removeEventListener('keydown', handleKeydown)
    if (copiedTimer) clearTimeout(copiedTimer)
})
</script>

<template>
    <div
        class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4 backdrop-blur-xs"
        role="dialog"
        aria-modal="true"
        aria-labelledby="link-detail-title"
        @click.self="emit('close')"
    >
        <div class="w-full max-w-2xl overflow-hidden rounded-2xl border border-slate-200 bg-surface shadow-2xl">
            <!-- Header -->
            <div class="flex items-start justify-between gap-3 border-b border-slate-200 px-5 py-4">
                <div class="min-w-0">
                    <h3 id="link-detail-title" class="text-base font-semibold text-slate-900">
                        Detail Tautan
                    </h3>
                    <p v-if="detail" class="mt-0.5 truncate font-mono text-xs text-primary">
                        /s/{{ detail.code }}
                    </p>
                </div>
                <button
                    type="button"
                    class="cursor-pointer rounded-lg p-1.5 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700"
                    aria-label="Tutup detail tautan"
                    @click="emit('close')"
                >
                    <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <path d="M18 6 6 18" />
                        <path d="m6 6 12 12" />
                    </svg>
                </button>
            </div>

            <!-- Body -->
            <div class="max-h-[75vh] space-y-4 overflow-y-auto px-5 py-4">
                <div v-if="loading && !detail" class="py-10 text-center text-sm text-slate-500">
                    Memuat detail tautan...
                </div>

                <div v-else-if="errorMessage" class="space-y-3 py-4 text-center">
                    <div role="alert" class="alert alert-error mb-0 text-left">
                        {{ errorMessage }}
                    </div>
                    <button
                        type="button"
                        class="btn-secondary w-auto px-4 py-2 text-xs"
                        @click="loadDetail"
                    >
                        Coba Lagi
                    </button>
                </div>

                <template v-else-if="detail">
                    <!-- Short URL highlight -->
                    <div class="rounded-xl border border-indigo-200/80 bg-indigo-50/50 p-3.5">
                        <div class="flex flex-wrap items-center justify-between gap-2">
                            <a
                                :href="shortUrl"
                                target="_blank"
                                rel="noopener noreferrer"
                                class="break-all font-mono text-sm font-semibold text-primary hover:underline"
                            >
                                {{ shortUrl }}
                            </a>
                            <div class="flex items-center gap-2">
                                <button
                                    type="button"
                                    class="cursor-pointer rounded-lg border border-indigo-200 bg-surface px-2.5 py-1 text-xs font-medium text-indigo-700 transition hover:bg-indigo-50"
                                    @click="copyText(shortUrl, 'short')"
                                >
                                    {{ copiedField === 'short' ? 'Tersalin' : 'Salin' }}
                                </button>
                                <a
                                    :href="shortUrl"
                                    target="_blank"
                                    rel="noopener noreferrer"
                                    class="rounded-lg bg-primary px-2.5 py-1 text-xs font-medium text-white transition hover:bg-primary-hover"
                                >
                                    Buka
                                </a>
                            </div>
                        </div>

                        <div class="mt-2.5 flex flex-wrap items-center gap-1.5">
                            <span
                                v-if="inactive"
                                class="inline-flex items-center rounded-full border border-slate-300 bg-slate-100 px-2 py-0.5 text-[11px] font-semibold text-slate-700"
                            >
                                Nonaktif
                            </span>
                            <span
                                class="inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-semibold"
                                :class="
                                    expired
                                        ? 'border-red-200 bg-red-50 text-red-700'
                                        : 'border-emerald-200 bg-emerald-50 text-emerald-800'
                                "
                            >
                                {{ expired ? 'Kedaluwarsa' : 'Aktif' }}
                            </span>
                            <span
                                class="rounded-full px-2 py-0.5 text-[11px] font-semibold uppercase"
                                :class="
                                    detail.mode === 'custom'
                                        ? 'bg-indigo-100 text-indigo-700'
                                        : 'bg-slate-200/80 text-slate-700'
                                "
                            >
                                {{ detail.mode }}
                            </span>
                            <span class="rounded-full bg-surface px-2 py-0.5 font-mono text-[11px] font-semibold text-slate-700 ring-1 ring-slate-200">
                                {{ redirectLabel }}
                            </span>
                            <span
                                class="rounded-full border px-2 py-0.5 text-[11px] font-semibold"
                                :class="
                                    detail.hasPassword
                                        ? 'border-amber-200 bg-amber-50 text-amber-800'
                                        : 'border-slate-200 bg-surface text-slate-600'
                                "
                            >
                                {{ detail.hasPassword ? 'Dilindungi Password' : 'Publik' }}
                            </span>
                            <span
                                v-if="detail.domain"
                                class="rounded-full border border-sky-200 bg-sky-50 px-2 py-0.5 font-mono text-[11px] font-semibold text-sky-800"
                            >
                                {{ detail.domain }}
                            </span>
                        </div>
                        <div v-if="detail.tags?.length" class="mt-2 flex flex-wrap items-center gap-1.5">
                            <span
                                v-for="tag in detail.tags"
                                :key="tag.id"
                                class="rounded-full border border-violet-200 bg-violet-50 px-2 py-0.5 text-[11px] font-medium text-violet-700"
                            >
                                #{{ tag.name }}
                            </span>
                        </div>
                    </div>

                    <!-- Destination URL -->
                    <div class="rounded-xl border border-slate-200 p-3.5">
                        <div class="flex items-center justify-between gap-2">
                            <p class="text-[11px] font-semibold uppercase tracking-wide text-slate-500">
                                URL Tujuan
                            </p>
                            <button
                                type="button"
                                class="cursor-pointer text-xs font-medium text-primary hover:underline"
                                @click="copyText(detail.originalUrl, 'original')"
                            >
                                {{ copiedField === 'original' ? 'Tersalin' : 'Salin URL' }}
                            </button>
                        </div>
                        <p class="mt-1.5 break-all text-xs leading-relaxed text-slate-800">
                            {{ detail.originalUrl }}
                        </p>
                        <p
                            v-if="detail.normalizedUrl && detail.normalizedUrl !== detail.originalUrl"
                            class="mt-2 break-all border-t border-slate-100 pt-2 text-[11px] text-slate-500"
                        >
                            Normalized: {{ detail.normalizedUrl }}
                        </p>
                    </div>

                    <!-- Metrics grid -->
                    <div class="grid grid-cols-2 gap-3 sm:grid-cols-3">
                        <div class="rounded-xl border border-slate-200 bg-slate-50/70 p-3">
                            <p class="text-[11px] font-medium text-slate-500">Total Klik</p>
                            <p class="mt-1 font-mono text-lg font-semibold text-slate-900">
                                {{ detail.clicks.toLocaleString('id-ID') }}
                            </p>
                        </div>
                        <div class="rounded-xl border border-slate-200 bg-slate-50/70 p-3">
                            <p class="text-[11px] font-medium text-slate-500">Kedaluwarsa</p>
                            <p
                                class="mt-1 text-xs font-semibold"
                                :class="expired ? 'text-red-700' : 'text-slate-900'"
                            >
                                {{ formatExpirationDate(detail.expiresAt) }}
                            </p>
                        </div>
                        <div class="col-span-2 rounded-xl border border-slate-200 bg-slate-50/70 p-3 sm:col-span-1">
                            <p class="text-[11px] font-medium text-slate-500">Terakhir Diakses</p>
                            <p class="mt-1 text-xs font-semibold text-slate-900">
                                {{ detail.lastAccessedAt ? formatLastAccessed(detail.lastAccessedAt) : 'Belum pernah' }}
                            </p>
                        </div>
                    </div>

                    <!-- Health Check Status -->
                    <div class="rounded-xl border border-slate-200 p-3.5">
                        <div class="flex flex-wrap items-center justify-between gap-2">
                            <p class="text-[11px] font-semibold uppercase tracking-wide text-slate-500">
                                Status Kesehatan Tautan
                            </p>
                            <LinkStatusBadge
                                v-if="detail.lastLinkStatus"
                                :status="detail.lastLinkStatus"
                                :http-status="detail.lastHttpStatus"
                                :response-time-ms="detail.lastResponseTimeMs"
                                :checked-at="detail.lastCheckedAt"
                                :error="detail.lastStatusError"
                            />
                            <span v-else class="text-xs text-slate-400">
                                Belum pernah dicek
                            </span>
                        </div>
                        <div
                            v-if="detail.lastLinkStatus"
                            class="mt-2.5 grid grid-cols-1 gap-2 text-xs text-slate-600 sm:grid-cols-3"
                        >
                            <div>
                                <span class="text-slate-400">HTTP Status:</span>
                                <span class="ml-1 font-mono font-medium text-slate-800">
                                    {{ detail.lastHttpStatus ?? '-' }}
                                </span>
                            </div>
                            <div>
                                <span class="text-slate-400">Response:</span>
                                <span class="ml-1 font-mono font-medium text-slate-800">
                                    {{ typeof detail.lastResponseTimeMs === 'number' ? `${detail.lastResponseTimeMs} ms` : '-' }}
                                </span>
                            </div>
                            <div>
                                <span class="text-slate-400">Dicek:</span>
                                <span class="ml-1 font-medium text-slate-800">
                                    {{ formatDateTime(detail.lastCheckedAt) }}
                                </span>
                            </div>
                        </div>
                        <p
                            v-if="detail.lastStatusError"
                            class="mt-2 rounded-lg border border-red-200 bg-red-50 px-2.5 py-1.5 text-xs text-red-700"
                        >
                            {{ detail.lastStatusError }}
                        </p>
                    </div>

                    <!-- Metadata & Owner -->
                    <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
                        <div class="rounded-xl border border-slate-200 p-3.5 text-xs">
                            <p class="text-[11px] font-semibold uppercase tracking-wide text-slate-500">
                                Pemilik
                            </p>
                            <template v-if="detail.owner">
                                <p class="mt-1.5 font-semibold text-slate-900">
                                    {{ detail.owner.fullName || detail.owner.username }}
                                </p>
                                <p class="text-slate-500">
                                    @{{ detail.owner.username }} · {{ detail.owner.email }}
                                </p>
                            </template>
                            <p v-else class="mt-1.5 text-slate-500">
                                Guest (tanpa akun)
                            </p>
                        </div>

                        <div class="rounded-xl border border-slate-200 p-3.5 text-xs">
                            <p class="text-[11px] font-semibold uppercase tracking-wide text-slate-500">
                                Metadata
                            </p>
                            <dl class="mt-1.5 space-y-1 text-slate-600">
                                <div class="flex justify-between gap-2">
                                    <dt class="text-slate-400">Dibuat</dt>
                                    <dd class="font-medium text-slate-800">{{ formatDateTime(detail.createdAt) }}</dd>
                                </div>
                                <div class="flex justify-between gap-2">
                                    <dt class="text-slate-400">Diperbarui</dt>
                                    <dd class="font-medium text-slate-800">{{ formatDateTime(detail.updatedAt) }}</dd>
                                </div>
                                <div class="flex justify-between gap-2">
                                    <dt class="text-slate-400">Retry collision</dt>
                                    <dd class="font-mono font-medium text-slate-800">{{ detail.collisionRetries }}</dd>
                                </div>
                            </dl>
                        </div>
                    </div>
                </template>
            </div>

            <!-- Footer -->
            <div class="flex flex-wrap items-center justify-between gap-2 border-t border-slate-200 bg-slate-50/70 px-5 py-3">
                <div class="flex flex-wrap items-center gap-2">
                    <button
                        v-if="detail"
                        type="button"
                        class="btn-secondary w-auto px-3 py-1.5 text-xs"
                        :disabled="loading"
                        @click="emit('analytics', detail)"
                    >
                        Analitik
                    </button>
                    <button
                        v-if="detail"
                        type="button"
                        class="btn-secondary w-auto px-3 py-1.5 text-xs"
                        :disabled="loading"
                        @click="emit('qr', detail)"
                    >
                        QR Code
                    </button>
                    <button
                        v-if="detail"
                        type="button"
                        class="btn-secondary w-auto px-3 py-1.5 text-xs"
                        :disabled="loading || togglingActive"
                        @click="emit('edit', detail)"
                    >
                        Edit
                    </button>
                    <button
                        v-if="detail"
                        type="button"
                        class="w-auto cursor-pointer rounded-lg border px-3 py-1.5 text-xs font-medium transition disabled:cursor-not-allowed disabled:opacity-60"
                        :class="
                            inactive
                                ? 'border-emerald-300 bg-emerald-50 text-emerald-800 hover:bg-emerald-100'
                                : 'border-amber-300 bg-amber-50 text-amber-800 hover:bg-amber-100'
                        "
                        :disabled="togglingActive || loading"
                        @click="handleToggleActive"
                    >
                        {{
                            togglingActive
                                ? 'Menyimpan...'
                                : inactive
                                    ? 'Aktifkan'
                                    : 'Nonaktifkan'
                        }}
                    </button>
                    <button
                        v-if="detail"
                        type="button"
                        class="btn-secondary w-auto px-3 py-1.5 text-xs"
                        :disabled="validating || loading"
                        @click="handleValidate"
                    >
                        {{ validating ? 'Mengecek...' : 'Cek Status' }}
                    </button>
                    <button
                        type="button"
                        class="btn-secondary w-auto px-3 py-1.5 text-xs"
                        :disabled="loading"
                        @click="loadDetail"
                    >
                        {{ loading ? 'Memuat...' : 'Muat Ulang' }}
                    </button>
                </div>
                <button
                    type="button"
                    class="btn-primary w-auto px-4 py-1.5 text-xs"
                    @click="emit('close')"
                >
                    Tutup
                </button>
            </div>
        </div>
    </div>
</template>
