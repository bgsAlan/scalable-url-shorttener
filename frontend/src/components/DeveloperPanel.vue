<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import {
    ApiError,
    createApiKeyApi,
    createWebhookApi,
    deleteWebhookApi,
    getApiUsageReportApi,
    getOpenApiSpecApi,
    getOpenApiSpecUrl,
    listApiKeysApi,
    listWebhookDeliveriesApi,
    listWebhooksApi,
    revokeApiKeyApi,
    testWebhookApi,
    updateWebhookApi,
    type ApiKeyItem,
    type ApiUsageReportResponse,
    type User,
    type WebhookDeliveryItem,
    type WebhookItem,
} from '../lib/api'

type DevSubTab = 'keys' | 'usage' | 'webhooks' | 'docs'

const SCOPE_OPTIONS = [
    { value: 'links:read', label: 'links:read' },
    { value: 'links:write', label: 'links:write' },
    { value: 'analytics:read', label: 'analytics:read' },
]

const WEBHOOK_EVENTS = [
    'link.created',
    'link.updated',
    'link.deleted',
    'link.clicked',
]

const props = defineProps<{
    currentUser: User
}>()

const emit = defineEmits<{
    error: [message: string]
    success: [message: string]
    'clear-status': []
}>()

const isAdmin = computed(() => props.currentUser.role === 'admin')
const maxRateLimitPerMin = computed(() => (isAdmin.value ? 10000 : 60))
const maxDailyQuota = computed(() => (isAdmin.value ? 1000000 : 5000))
const subTab = ref<DevSubTab>('keys')

// API Keys state
const keys = ref<ApiKeyItem[]>([])
const keysScope = ref<'' | 'all'>('')
const loadingKeys = ref(false)
const creatingKey = ref(false)
const revokingId = ref<string | null>(null)
const newlyCreatedKey = ref<string>('')
const copiedKey = ref<string | null>(null)
let copiedTimer: ReturnType<typeof setTimeout> | null = null

const keyForm = reactive({
    name: '',
    scopes: ['links:read', 'links:write', 'analytics:read'],
    rateLimitPerMin: 60,
    dailyQuota: 5000,
    expiresAt: '',
})

// Usage state
const usage = ref<ApiUsageReportResponse | null>(null)
const loadingUsage = ref(false)
const usageKeyFilter = ref('')

// Webhooks state
const webhooks = ref<WebhookItem[]>([])
const loadingWebhooks = ref(false)
const creatingWebhook = ref(false)
const testingWebhookId = ref<string | null>(null)
const expandedWebhookId = ref<string | null>(null)
const deliveries = ref<WebhookDeliveryItem[]>([])
const newWebhookSecret = ref<string>('')
const webhookForm = reactive({
    name: '',
    url: '',
    events: ['link.created', 'link.updated', 'link.deleted', 'link.clicked'],
})

// OpenAPI Docs state
const openApiSpec = ref<Record<string, unknown> | null>(null)
const loadingDocs = ref(false)
const openApiUrl = getOpenApiSpecUrl()

const maxUsageTrend = computed(() => {
    const list = usage.value?.trends ?? []
    let max = 1
    for (const p of list) {
        if (p.requests > max) max = p.requests
    }
    return max
})

const specEndpoints = computed(() => {
    const paths = openApiSpec.value?.paths as Record<string, Record<string, { summary?: string; description?: string }>> | undefined
    if (!paths) return []
    const rows: Array<{ method: string; path: string; summary: string; description: string }> = []
    for (const [path, methods] of Object.entries(paths)) {
        for (const [method, info] of Object.entries(methods)) {
            rows.push({
                method: method.toUpperCase(),
                path,
                summary: info.summary ?? '',
                description: info.description ?? '',
            })
        }
    }
    return rows
})

const curlExample = computed(
    () =>
        `curl -X POST "${window.location.origin}/api/v1/links" \\\n  -H "Content-Type: application/json" \\\n  -H "X-API-Key: rk_live_YOUR_API_KEY" \\\n  -d '{"originalUrl":"https://example.com","mode":"auto"}'`,
)

function formatTime(iso?: string | null): string {
    if (!iso) return '-'
    const d = new Date(iso)
    if (Number.isNaN(d.getTime())) return '-'
    return d.toLocaleString('id-ID', { dateStyle: 'short', timeStyle: 'short' })
}

async function copyText(text: string, tag: string) {
    try {
        await navigator.clipboard.writeText(text)
        copiedKey.value = tag
        if (copiedTimer) clearTimeout(copiedTimer)
        copiedTimer = setTimeout(() => {
            if (copiedKey.value === tag) copiedKey.value = null
        }, 1800)
    } catch {
        emit('error', 'Gagal menyalin ke clipboard.')
    }
}

async function loadKeys() {
    loadingKeys.value = true
    try {
        const res = await listApiKeysApi(isAdmin.value ? keysScope.value : '')
        keys.value = res.keys
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal memuat API keys.')
    } finally {
        loadingKeys.value = false
    }
}

async function handleCreateKey() {
    emit('clear-status')
    newlyCreatedKey.value = ''
    if (!keyForm.name.trim()) {
        emit('error', 'Nama API key wajib diisi.')
        return
    }
    creatingKey.value = true
    try {
        const res = await createApiKeyApi({
            name: keyForm.name.trim(),
            scopes: keyForm.scopes,
            rateLimitPerMin: Number(keyForm.rateLimitPerMin) || 60,
            dailyQuota: Number(keyForm.dailyQuota) || 5000,
            expiresAt: keyForm.expiresAt || null,
        })
        newlyCreatedKey.value = res.key
        keyForm.name = ''
        keyForm.expiresAt = ''
        emit('success', res.message)
        await loadKeys()
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal membuat API key.')
    } finally {
        creatingKey.value = false
    }
}

async function handleRevokeKey(item: ApiKeyItem) {
    emit('clear-status')
    revokingId.value = item.id
    try {
        const res = await revokeApiKeyApi(item.id)
        emit('success', `${res.message} (${item.name})`)
        await loadKeys()
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal mencabut API key.')
    } finally {
        revokingId.value = null
    }
}

async function loadUsage() {
    loadingUsage.value = true
    try {
        usage.value = await getApiUsageReportApi({
            keyId: usageKeyFilter.value || undefined,
            scope: isAdmin.value ? keysScope.value : '',
        })
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal memuat usage monitoring.')
    } finally {
        loadingUsage.value = false
    }
}

async function loadWebhooks() {
    loadingWebhooks.value = true
    try {
        const res = await listWebhooksApi()
        webhooks.value = res.webhooks
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal memuat webhooks.')
    } finally {
        loadingWebhooks.value = false
    }
}

async function handleCreateWebhook() {
    emit('clear-status')
    newWebhookSecret.value = ''
    if (!webhookForm.name.trim() || !webhookForm.url.trim()) {
        emit('error', 'Nama dan URL webhook wajib diisi.')
        return
    }
    creatingWebhook.value = true
    try {
        const res = await createWebhookApi({
            name: webhookForm.name.trim(),
            url: webhookForm.url.trim(),
            events: webhookForm.events,
        })
        newWebhookSecret.value = res.webhook.secret ?? ''
        webhookForm.name = ''
        webhookForm.url = ''
        emit('success', res.message)
        await loadWebhooks()
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal membuat webhook.')
    } finally {
        creatingWebhook.value = false
    }
}

async function toggleWebhookActive(item: WebhookItem) {
    emit('clear-status')
    try {
        const res = await updateWebhookApi(item.id, { isActive: !item.isActive })
        emit('success', res.message)
        await loadWebhooks()
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal mengubah status webhook.')
    }
}

async function handleDeleteWebhook(item: WebhookItem) {
    emit('clear-status')
    try {
        const res = await deleteWebhookApi(item.id)
        if (expandedWebhookId.value === item.id) {
            expandedWebhookId.value = null
            deliveries.value = []
        }
        emit('success', res.message)
        await loadWebhooks()
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal menghapus webhook.')
    }
}

async function handleTestWebhook(item: WebhookItem) {
    emit('clear-status')
    testingWebhookId.value = item.id
    try {
        const res = await testWebhookApi(item.id)
        emit('success', res.delivery.success ? `Test webhook sukses (HTTP ${res.delivery.statusCode}).` : `Test webhook gagal: ${res.delivery.errorMessage || 'Error'}`)
        await loadWebhooks()
        if (expandedWebhookId.value === item.id) {
            await loadDeliveries(item.id)
        }
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal mengirim test webhook.')
    } finally {
        testingWebhookId.value = null
    }
}

async function loadDeliveries(webhookId: string) {
    if (expandedWebhookId.value === webhookId) {
        expandedWebhookId.value = null
        deliveries.value = []
        return
    }
    expandedWebhookId.value = webhookId
    try {
        const res = await listWebhookDeliveriesApi(webhookId)
        deliveries.value = res.deliveries
    } catch {
        deliveries.value = []
    }
}

async function loadDocs() {
    if (openApiSpec.value) return
    loadingDocs.value = true
    try {
        openApiSpec.value = await getOpenApiSpecApi()
    } catch {
        emit('error', 'Gagal memuat spesifikasi OpenAPI.')
    } finally {
        loadingDocs.value = false
    }
}

function methodBadgeClass(method: string) {
    switch (method) {
        case 'GET': return 'bg-cyan-50 text-cyan-700 border-cyan-200'
        case 'POST': return 'bg-emerald-50 text-emerald-700 border-emerald-200'
        case 'PUT': return 'bg-amber-50 text-amber-700 border-amber-200'
        case 'DELETE': return 'bg-rose-50 text-rose-700 border-rose-200'
        default: return 'bg-slate-100 text-slate-700 border-slate-200'
    }
}

watch(subTab, (next) => {
    if (next === 'keys') void loadKeys()
    else if (next === 'usage') void loadUsage()
    else if (next === 'webhooks') void loadWebhooks()
    else if (next === 'docs') void loadDocs()
})

watch([usageKeyFilter, keysScope], () => {
    if (subTab.value === 'usage') void loadUsage()
    else if (subTab.value === 'keys') void loadKeys()
})

onMounted(() => {
    void loadKeys()
})

onBeforeUnmount(() => {
    if (copiedTimer) clearTimeout(copiedTimer)
})
</script>

<template>
    <div class="space-y-5">
        <!-- Sub-tab bar -->
        <div class="grid grid-cols-2 gap-1.5 rounded-2xl bg-slate-100/90 p-1.5 sm:grid-cols-4">
            <button
                v-for="tab in [
                    { id: 'keys', label: 'API Keys' },
                    { id: 'usage', label: 'Usage Monitoring' },
                    { id: 'webhooks', label: 'Webhooks' },
                    { id: 'docs', label: 'OpenAPI Docs' },
                ]"
                :key="tab.id"
                type="button"
                class="cursor-pointer rounded-xl px-3 py-2 text-xs font-semibold transition"
                :class="subTab === tab.id ? 'bg-white text-indigo-700 shadow-xs ring-1 ring-slate-200/70' : 'text-slate-500 hover:text-slate-800'"
                @click="subTab = tab.id as DevSubTab"
            >
                {{ tab.label }}
            </button>
        </div>

        <!-- 4.1 API Key Management -->
        <div v-if="subTab === 'keys'" class="space-y-5">
            <div v-if="newlyCreatedKey" class="rounded-2xl border border-emerald-200 bg-emerald-50/80 p-4">
                <p class="text-xs font-bold uppercase tracking-wide text-emerald-800">API Key Baru — Simpan Sekarang!</p>
                <p class="mt-0.5 text-xs text-emerald-700">Key ini hanya ditampilkan satu kali demi keamanan.</p>
                <div class="mt-2.5 flex flex-wrap items-center gap-2">
                    <code class="flex-1 break-all rounded-xl border border-emerald-200 bg-white px-3 py-2 font-mono text-xs font-semibold text-emerald-950">
                        {{ newlyCreatedKey }}
                    </code>
                    <button
                        type="button"
                        class="btn-primary w-auto px-4 py-2 text-xs"
                        @click="copyText(newlyCreatedKey, 'new-key')"
                    >
                        {{ copiedKey === 'new-key' ? 'Tersalin!' : 'Salin Key' }}
                    </button>
                </div>
            </div>

            <form class="rounded-2xl border border-slate-200/80 bg-slate-50/60 p-4 space-y-4" @submit.prevent="handleCreateKey">
                <div class="flex flex-wrap items-center justify-between gap-2">
                    <h3 class="text-xs font-bold uppercase tracking-wide text-slate-600">Generate API Key Baru</h3>
                    <div v-if="isAdmin" class="inline-flex rounded-lg border border-slate-200 bg-white p-0.5 text-[11px] font-semibold">
                        <button type="button" class="cursor-pointer rounded-md px-2.5 py-1" :class="keysScope === '' ? 'bg-indigo-50 text-indigo-700' : 'text-slate-500'" @click="keysScope = ''">Milik Saya</button>
                        <button type="button" class="cursor-pointer rounded-md px-2.5 py-1" :class="keysScope === 'all' ? 'bg-indigo-50 text-indigo-700' : 'text-slate-500'" @click="keysScope = 'all'">Semua</button>
                    </div>
                </div>

                <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
                    <div class="sm:col-span-2 lg:col-span-1">
                        <label class="form-label">Nama Key</label>
                        <input v-model="keyForm.name" type="text" placeholder="Contoh: Production App" class="form-input py-2 text-xs" />
                    </div>
                    <div>
                        <label class="form-label">Rate Limit / Menit</label>
                        <input v-model.number="keyForm.rateLimitPerMin" type="number" min="1" :max="maxRateLimitPerMin" class="form-input py-2 text-xs font-mono" />
                        <p class="mt-1 text-[10px] text-slate-400">Maks. {{ maxRateLimitPerMin.toLocaleString('id-ID') }}/mnt{{ isAdmin ? ' (admin)' : ' · agregat akun' }}</p>
                    </div>
                    <div>
                        <label class="form-label">Kuota Harian</label>
                        <input v-model.number="keyForm.dailyQuota" type="number" min="1" :max="maxDailyQuota" class="form-input py-2 text-xs font-mono" />
                        <p class="mt-1 text-[10px] text-slate-400">Maks. {{ maxDailyQuota.toLocaleString('id-ID') }}/hr{{ isAdmin ? ' (admin)' : ' · agregat akun' }}</p>
                    </div>
                    <div>
                        <label class="form-label">Kedaluwarsa (Opsional)</label>
                        <input v-model="keyForm.expiresAt" type="date" class="form-input py-2 text-xs" />
                    </div>
                </div>

                <div class="flex flex-wrap items-center justify-between gap-3">
                    <div class="flex flex-wrap items-center gap-3 text-xs">
                        <span class="font-semibold text-slate-500">Scopes:</span>
                        <label v-for="sc in SCOPE_OPTIONS" :key="sc.value" class="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-2.5 py-1 font-mono text-[11px] font-medium text-slate-700">
                            <input v-model="keyForm.scopes" type="checkbox" :value="sc.value" class="rounded text-primary" />
                            {{ sc.label }}
                        </label>
                    </div>
                    <button type="submit" class="btn-primary w-auto px-5 py-2 text-xs" :disabled="creatingKey">
                        {{ creatingKey ? 'Membuat...' : '+ Generate API Key' }}
                    </button>
                </div>
            </form>

            <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
                <div class="mb-3 flex items-center justify-between">
                    <h3 class="text-xs font-bold uppercase tracking-wide text-slate-600">Daftar API Keys</h3>
                    <button type="button" class="cursor-pointer text-xs font-semibold text-primary hover:underline" @click="loadKeys">Muat Ulang</button>
                </div>
                <p v-if="loadingKeys" class="py-8 text-center text-xs text-slate-500">Memuat API keys...</p>
                <p v-else-if="keys.length === 0" class="py-8 text-center text-xs text-slate-400">Belum ada API key. Buat satu di atas untuk mulai menggunakan REST API v1.</p>
                <div v-else class="overflow-x-auto">
                    <table class="min-w-full divide-y divide-slate-200 text-left text-xs">
                        <thead class="text-[11px] font-semibold text-slate-500">
                            <tr>
                                <th class="py-2 pr-3">Nama & Prefix</th>
                                <th class="py-2 pr-3">Scopes</th>
                                <th class="py-2 pr-3">Limit</th>
                                <th class="py-2 pr-3 text-right">Requests</th>
                                <th class="py-2 pr-3">Status</th>
                                <th class="py-2 text-right">Aksi</th>
                            </tr>
                        </thead>
                        <tbody class="divide-y divide-slate-100">
                            <tr v-for="k in keys" :key="k.id">
                                <td class="py-3 pr-3">
                                    <p class="font-semibold text-slate-900">{{ k.name }}</p>
                                    <p class="font-mono text-[11px] text-slate-500">{{ k.keyPrefix }}</p>
                                    <p v-if="k.ownerEmail && keysScope === 'all'" class="text-[10px] text-indigo-600">{{ k.ownerEmail }}</p>
                                </td>
                                <td class="py-3 pr-3">
                                    <div class="flex flex-wrap gap-1">
                                        <span v-for="sc in k.scopes" :key="sc" class="rounded-full bg-indigo-50 px-2 py-0.5 font-mono text-[10px] font-medium text-indigo-700">{{ sc }}</span>
                                    </div>
                                </td>
                                <td class="py-3 pr-3 font-mono text-[11px] text-slate-600 whitespace-nowrap">
                                    {{ k.rateLimitPerMin }}/mnt · {{ k.dailyQuota.toLocaleString('id-ID') }}/hr
                                </td>
                                <td class="py-3 pr-3 text-right font-mono font-semibold text-slate-900">
                                    {{ k.requestsCount.toLocaleString('id-ID') }}
                                </td>
                                <td class="py-3 pr-3 whitespace-nowrap">
                                    <span
                                        class="rounded-full border px-2 py-0.5 text-[10px] font-bold uppercase"
                                        :class="k.isActive ? 'border-emerald-200 bg-emerald-50 text-emerald-700' : 'border-rose-200 bg-rose-50 text-rose-700'"
                                    >
                                        {{ k.revokedAt ? 'Revoked' : k.isActive ? 'Aktif' : 'Expired' }}
                                    </span>
                                </td>
                                <td class="py-3 text-right whitespace-nowrap">
                                    <button
                                        v-if="!k.revokedAt"
                                        type="button"
                                        class="cursor-pointer font-semibold text-rose-600 hover:underline disabled:opacity-50"
                                        :disabled="revokingId === k.id"
                                        @click="handleRevokeKey(k)"
                                    >
                                        {{ revokingId === k.id ? '...' : 'Revoke' }}
                                    </button>
                                    <span v-else class="text-slate-400">—</span>
                                </td>
                            </tr>
                        </tbody>
                    </table>
                </div>
            </div>
        </div>

        <!-- 4.3 API Usage Monitoring -->
        <div v-else-if="subTab === 'usage'" class="space-y-5">
            <div class="flex flex-wrap items-center justify-between gap-2">
                <select v-model="usageKeyFilter" class="form-input w-auto py-1.5 text-xs">
                    <option value="">Semua API Key</option>
                    <option v-for="k in keys" :key="k.id" :value="k.id">{{ k.name }} ({{ k.keyPrefix }})</option>
                </select>
                <button type="button" class="btn-secondary w-auto px-4 py-1.5 text-xs" :disabled="loadingUsage" @click="loadUsage">
                    {{ loadingUsage ? 'Memuat...' : 'Muat Ulang' }}
                </button>
            </div>

            <div v-if="usage" class="space-y-5">
                <div class="grid grid-cols-2 gap-3 lg:grid-cols-4">
                    <div class="kpi-card">
                        <div class="absolute inset-x-0 top-0 h-1 bg-gradient-to-r from-[#5b4cf5] to-[#06b6d4]" />
                        <p class="text-[11px] font-semibold text-slate-500">Total Requests</p>
                        <p class="mt-1 font-mono text-2xl font-bold text-slate-900">{{ usage.summary.totalRequests.toLocaleString('id-ID') }}</p>
                    </div>
                    <div class="kpi-card">
                        <div class="absolute inset-x-0 top-0 h-1 bg-gradient-to-r from-cyan-500 to-emerald-500" />
                        <p class="text-[11px] font-semibold text-slate-500">Hari Ini (UTC)</p>
                        <p class="mt-1 font-mono text-2xl font-bold text-slate-900">{{ usage.summary.requestsToday.toLocaleString('id-ID') }}</p>
                    </div>
                    <div class="kpi-card">
                        <div class="absolute inset-x-0 top-0 h-1 bg-gradient-to-r from-amber-400 to-rose-500" />
                        <p class="text-[11px] font-semibold text-slate-500">Rate Limited (429)</p>
                        <p class="mt-1 font-mono text-2xl font-bold text-slate-900">{{ usage.summary.rateLimitedCount.toLocaleString('id-ID') }}</p>
                    </div>
                    <div class="kpi-card">
                        <div class="absolute inset-x-0 top-0 h-1 bg-gradient-to-r from-violet-500 to-fuchsia-500" />
                        <p class="text-[11px] font-semibold text-slate-500">Avg Latency</p>
                        <p class="mt-1 font-mono text-2xl font-bold text-slate-900">{{ usage.summary.avgLatencyMs }} <span class="text-xs font-medium text-slate-400">ms</span></p>
                    </div>
                </div>

                <!-- Trend bars -->
                <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
                    <h3 class="text-xs font-bold uppercase tracking-wide text-slate-600">Tren Request (14 Hari Terakhir)</h3>
                    <p v-if="usage.trends.length === 0" class="py-8 text-center text-xs text-slate-400">Belum ada traffic REST API tercatat.</p>
                    <div v-else class="mt-4 flex h-32 items-end gap-2">
                        <div v-for="pt in usage.trends" :key="pt.day" class="flex flex-1 flex-col items-center gap-1">
                            <span class="font-mono text-[10px] font-semibold text-slate-600">{{ pt.requests }}</span>
                            <div
                                class="w-full rounded-t-lg bg-gradient-to-t from-[#5b4cf5] to-[#06b6d4] transition-all"
                                :style="{ height: `${Math.max((pt.requests / maxUsageTrend) * 100, 6)}%` }"
                                :title="`${pt.day}: ${pt.requests} request, ${pt.errors} error`"
                            />
                            <span class="text-[9px] text-slate-400">{{ pt.day.slice(5) }}</span>
                        </div>
                    </div>
                </div>

                <!-- Per-key quota -->
                <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
                    <h3 class="text-xs font-bold uppercase tracking-wide text-slate-600">Penggunaan Kuota Harian per Key</h3>
                    <p v-if="usage.perKey.length === 0" class="py-4 text-xs text-slate-400">Belum ada key.</p>
                    <ul v-else class="mt-3 space-y-3">
                        <li v-for="pk in usage.perKey" :key="pk.apiKeyId" class="space-y-1">
                            <div class="flex items-center justify-between text-xs">
                                <span class="font-semibold text-slate-800">{{ pk.name }} <span class="font-mono text-[11px] font-normal text-slate-400">({{ pk.keyPrefix }})</span></span>
                                <span class="font-mono text-[11px] text-slate-600">{{ pk.requestsToday }} / {{ pk.dailyQuota }} ({{ pk.quotaUsedPct }}%)</span>
                            </div>
                            <div class="h-2 w-full overflow-hidden rounded-full bg-slate-100">
                                <div
                                    class="h-full rounded-full transition-all"
                                    :class="pk.quotaUsedPct >= 90 ? 'bg-rose-500' : 'bg-gradient-to-r from-[#5b4cf5] to-[#06b6d4]'"
                                    :style="{ width: `${Math.max(pk.quotaUsedPct, 2)}%` }"
                                />
                            </div>
                        </li>
                    </ul>
                </div>

                <!-- Usage history -->
                <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
                    <h3 class="mb-3 text-xs font-bold uppercase tracking-wide text-slate-600">Riwayat Request Terbaru</h3>
                    <p v-if="usage.history.length === 0" class="py-6 text-center text-xs text-slate-400">Belum ada riwayat request.</p>
                    <div v-else class="max-h-72 overflow-auto">
                        <table class="min-w-full divide-y divide-slate-100 text-left text-xs">
                            <thead class="text-[11px] font-semibold text-slate-500">
                                <tr>
                                    <th class="py-2 pr-3">Method & Path</th>
                                    <th class="py-2 pr-3">Key</th>
                                    <th class="py-2 pr-3">Status</th>
                                    <th class="py-2 pr-3 text-right">Latency</th>
                                    <th class="py-2 text-right">Waktu</th>
                                </tr>
                            </thead>
                            <tbody class="divide-y divide-slate-50 font-mono text-[11px]">
                                <tr v-for="log in usage.history" :key="log.id">
                                    <td class="py-2 pr-3">
                                        <span class="mr-1.5 rounded border px-1.5 py-0.5 text-[10px] font-bold" :class="methodBadgeClass(log.method)">{{ log.method }}</span>
                                        <span class="text-slate-700">{{ log.path }}</span>
                                    </td>
                                    <td class="py-2 pr-3 font-sans text-slate-600">{{ log.keyName || log.keyPrefix }}</td>
                                    <td class="py-2 pr-3 font-bold" :class="log.statusCode >= 400 ? 'text-rose-600' : 'text-emerald-600'">{{ log.statusCode }}</td>
                                    <td class="py-2 pr-3 text-right text-slate-500">{{ log.latencyMs }}ms</td>
                                    <td class="py-2 text-right text-slate-400 whitespace-nowrap">{{ formatTime(log.requestedAt) }}</td>
                                </tr>
                            </tbody>
                        </table>
                    </div>
                </div>
            </div>
        </div>

        <!-- 4.4 Webhooks -->
        <div v-else-if="subTab === 'webhooks'" class="space-y-5">
            <div v-if="newWebhookSecret" class="rounded-2xl border border-indigo-200 bg-indigo-50/70 p-4">
                <p class="text-xs font-bold text-indigo-900">Signing Secret Webhook (HMAC-SHA256)</p>
                <div class="mt-2 flex flex-wrap items-center gap-2">
                    <code class="flex-1 break-all rounded-xl border border-indigo-200 bg-white px-3 py-2 font-mono text-xs text-indigo-900">{{ newWebhookSecret }}</code>
                    <button type="button" class="btn-primary w-auto px-4 py-2 text-xs" @click="copyText(newWebhookSecret, 'wh-sec')">
                        {{ copiedKey === 'wh-sec' ? 'Tersalin!' : 'Salin Secret' }}
                    </button>
                </div>
            </div>

            <form class="rounded-2xl border border-slate-200/80 bg-slate-50/60 p-4 space-y-4" @submit.prevent="handleCreateWebhook">
                <h3 class="text-xs font-bold uppercase tracking-wide text-slate-600">Tambah Webhook Endpoint</h3>
                <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
                    <div>
                        <label class="form-label">Nama Webhook</label>
                        <input v-model="webhookForm.name" type="text" placeholder="Contoh: Slack Notifier" class="form-input py-2 text-xs" />
                    </div>
                    <div>
                        <label class="form-label">Endpoint URL (HTTPS publik)</label>
                        <input v-model="webhookForm.url" type="url" placeholder="https://example.com/webhooks/ringkas" class="form-input py-2 text-xs" />
                    </div>
                </div>
                <div class="flex flex-wrap items-center justify-between gap-3">
                    <div class="flex flex-wrap items-center gap-2 text-xs">
                        <label v-for="ev in WEBHOOK_EVENTS" :key="ev" class="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-2.5 py-1 font-mono text-[11px]">
                            <input v-model="webhookForm.events" type="checkbox" :value="ev" class="rounded text-primary" />
                            {{ ev }}
                        </label>
                    </div>
                    <button type="submit" class="btn-primary w-auto px-5 py-2 text-xs" :disabled="creatingWebhook">
                        {{ creatingWebhook ? 'Menyimpan...' : '+ Tambah Webhook' }}
                    </button>
                </div>
            </form>

            <div class="space-y-3">
                <p v-if="loadingWebhooks" class="py-8 text-center text-xs text-slate-500">Memuat webhooks...</p>
                <p v-else-if="webhooks.length === 0" class="rounded-2xl border border-dashed border-slate-200 py-8 text-center text-xs text-slate-400">Belum ada webhook terdaftar.</p>
                <div v-for="wh in webhooks" :key="wh.id" class="rounded-2xl border border-slate-200/80 bg-white p-4">
                    <div class="flex flex-wrap items-start justify-between gap-3">
                        <div class="min-w-0">
                            <div class="flex items-center gap-2">
                                <p class="font-bold text-slate-900 text-sm">{{ wh.name }}</p>
                                <span class="rounded-full border px-2 py-0.5 text-[10px] font-bold uppercase" :class="wh.isActive ? 'border-emerald-200 bg-emerald-50 text-emerald-700' : 'border-slate-200 bg-slate-100 text-slate-500'">
                                    {{ wh.isActive ? 'Aktif' : 'Nonaktif' }}
                                </span>
                            </div>
                            <p class="mt-0.5 break-all font-mono text-xs text-slate-500">{{ wh.url }}</p>
                            <div class="mt-2 flex flex-wrap gap-1">
                                <span v-for="ev in wh.events" :key="ev" class="rounded-full bg-indigo-50 px-2 py-0.5 font-mono text-[10px] font-medium text-indigo-700">{{ ev }}</span>
                            </div>
                        </div>
                        <div class="flex flex-wrap items-center gap-2 text-xs">
                            <button type="button" class="btn-secondary w-auto px-3 py-1.5 text-xs" :disabled="testingWebhookId === wh.id" @click="handleTestWebhook(wh)">
                                {{ testingWebhookId === wh.id ? 'Mengirim...' : 'Test Ping' }}
                            </button>
                            <button type="button" class="btn-secondary w-auto px-3 py-1.5 text-xs" @click="loadDeliveries(wh.id)">
                                Log
                            </button>
                            <button type="button" class="btn-secondary w-auto px-3 py-1.5 text-xs" @click="toggleWebhookActive(wh)">
                                {{ wh.isActive ? 'Nonaktifkan' : 'Aktifkan' }}
                            </button>
                            <button type="button" class="cursor-pointer px-2 font-semibold text-rose-600 hover:underline" @click="handleDeleteWebhook(wh)">Hapus</button>
                        </div>
                    </div>

                    <div v-if="expandedWebhookId === wh.id" class="mt-3 border-t border-slate-100 pt-3">
                        <p class="mb-2 text-[11px] font-bold uppercase text-slate-500">Riwayat Delivery</p>
                        <p v-if="deliveries.length === 0" class="text-xs text-slate-400">Belum ada delivery.</p>
                        <ul v-else class="space-y-1.5 text-xs font-mono">
                            <li v-for="d in deliveries" :key="d.id" class="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-slate-50 px-3 py-1.5">
                                <span class="flex items-center gap-2">
                                    <span class="font-bold" :class="d.success ? 'text-emerald-600' : 'text-rose-600'">{{ d.success ? 'OK' : 'FAIL' }}</span>
                                    <span>{{ d.eventType }}</span>
                                    <span class="text-slate-500">HTTP {{ d.statusCode ?? '-' }}</span>
                                    <span class="text-slate-400">{{ d.responseTimeMs }}ms</span>
                                    <span v-if="d.errorMessage" class="text-rose-500">{{ d.errorMessage }}</span>
                                </span>
                                <span class="text-[10px] text-slate-400">{{ formatTime(d.deliveredAt) }}</span>
                            </li>
                        </ul>
                    </div>
                </div>
            </div>
        </div>

        <!-- 4.4 OpenAPI Documentation -->
        <div v-else class="space-y-5">
            <div class="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-indigo-100 bg-gradient-to-r from-indigo-50/70 to-cyan-50/60 p-4">
                <div>
                    <h3 class="text-sm font-bold text-slate-900">Ringkas Public REST API — OpenAPI 3.0.3</h3>
                    <p class="mt-0.5 text-xs text-slate-600">Gunakan header <code class="rounded bg-white px-1.5 py-0.5 font-mono text-indigo-700">X-API-Key</code> atau <code class="rounded bg-white px-1.5 py-0.5 font-mono text-indigo-700">Authorization: Bearer rk_live_...</code></p>
                </div>
                <a :href="openApiUrl" target="_blank" rel="noopener noreferrer" class="btn-primary w-auto px-4 py-2 text-xs">
                    Buka /api/openapi.json
                </a>
            </div>

            <div class="rounded-2xl border border-slate-200 bg-slate-950 p-4 text-slate-100">
                <div class="mb-2 flex items-center justify-between">
                    <span class="text-[11px] font-bold uppercase tracking-wider text-cyan-400">Contoh cURL — Create Short URL</span>
                    <button type="button" class="cursor-pointer text-[11px] font-semibold text-indigo-300 hover:text-white" @click="copyText(curlExample, 'curl')">
                        {{ copiedKey === 'curl' ? 'Tersalin!' : 'Salin' }}
                    </button>
                </div>
                <pre class="overflow-x-auto font-mono text-xs leading-relaxed">{{ curlExample }}</pre>
            </div>

            <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
                <h3 class="mb-3 text-xs font-bold uppercase tracking-wide text-slate-600">Daftar Endpoint</h3>
                <p v-if="loadingDocs" class="py-6 text-center text-xs text-slate-500">Memuat spesifikasi OpenAPI...</p>
                <ul v-else class="divide-y divide-slate-100">
                    <li v-for="ep in specEndpoints" :key="ep.method + ep.path" class="flex flex-col gap-1 py-3 sm:flex-row sm:items-center sm:justify-between">
                        <div class="flex items-center gap-2.5">
                            <span class="w-16 rounded-lg border py-0.5 text-center font-mono text-[10px] font-bold" :class="methodBadgeClass(ep.method)">{{ ep.method }}</span>
                            <code class="font-mono text-xs font-semibold text-slate-900">{{ ep.path }}</code>
                        </div>
                        <div class="text-xs text-slate-500 sm:text-right">
                            <span class="font-medium text-slate-700">{{ ep.summary }}</span>
                            <span v-if="ep.description" class="ml-2 text-[11px] text-slate-400">{{ ep.description }}</span>
                        </div>
                    </li>
                </ul>
            </div>
        </div>
    </div>
</template>
