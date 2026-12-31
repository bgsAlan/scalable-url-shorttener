<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import {
    ApiError,
    blockAdminLinkApi,
    getSystemHealthApi,
    getSystemMetricsApi,
    getSystemErrorsApi,
    getSystemOverviewApi,
    getSystemTrafficApi,
    listAbuseReportsApi,
    listAdminLinksApi,
    listAdminUsersApi,
    listAuditLogsApi,
    removeAdminLinkApi,
    resolveAbuseReportApi,
    restoreUserApi,
    reviewAbuseReportApi,
    suspendUserApi,
    unblockAdminLinkApi,
    type AbuseReportItem,
    type AbuseSummary,
    type AdminUserSummary,
    type AuditLogItem,
    type ModeratedLinkItem,
    type ModerationSummary,
    type SystemErrorEvent,
    type SystemHealthResponse,
    type SystemMetricsSnapshot,
    type SystemOverviewResponse,
    type SystemTrafficPoint,
    type User,
} from '../lib/api'

type AdminSubTab = 'overview' | 'users' | 'links' | 'abuse' | 'audit'

const props = defineProps<{
    currentUser: User
}>()

const emit = defineEmits<{
    error: [message: string]
    success: [message: string]
    'clear-status': []
}>()

const subTab = ref<AdminSubTab>('overview')

// System overview & health
const overview = ref<SystemOverviewResponse | null>(null)
const health = ref<SystemHealthResponse | null>(null)
const metrics = ref<SystemMetricsSnapshot | null>(null)
const recentErrors = ref<SystemErrorEvent[]>([])
const trafficRange = ref<'24h' | '7d' | '30d'>('24h')
const trafficPoints = ref<SystemTrafficPoint[]>([])
const loadingSystem = ref(false)

// Users
const users = ref<User[]>([])
const userSummary = ref<AdminUserSummary>({ total: 0, active: 0, suspended: 0, admins: 0 })
const userSearch = ref('')
const userStatus = ref('')
const suspendTarget = ref<string | null>(null)
const suspendReason = ref('')

// Links
const links = ref<ModeratedLinkItem[]>([])
const linkSummary = ref<ModerationSummary>({ total: 0, active: 0, blocked: 0, expired: 0 })
const linkSearch = ref('')
const linkStatus = ref('')
const blockTarget = ref<string | null>(null)
const blockReason = ref('')

// Abuse
const reports = ref<AbuseReportItem[]>([])
const abuseSummary = ref<AbuseSummary>({ total: 0, pending: 0, reviewing: 0, resolved: 0, dismissed: 0 })
const abuseStatus = ref('')
const resolveTarget = ref<string | null>(null)
const resolveNote = ref('')
const resolveBlockLink = ref(true)

// Audit
const auditLogs = ref<AuditLogItem[]>([])
const auditSearch = ref('')
const auditAction = ref('')

const maxTraffic = computed(() => {
    let max = 1
    for (const p of trafficPoints.value) {
        const total = p.clicks + p.apiRequests + p.botClicks
        if (total > max) max = total
    }
    return max
})

function formatTime(iso?: string | null): string {
    if (!iso) return '-'
    const d = new Date(iso)
    if (Number.isNaN(d.getTime())) return '-'
    return d.toLocaleString('id-ID', { dateStyle: 'short', timeStyle: 'short' })
}

function formatUptime(sec: number): string {
    const h = Math.floor(sec / 3600)
    const m = Math.floor((sec % 3600) / 60)
    const s = sec % 60
    if (h > 0) return `${h}j ${m}m`
    if (m > 0) return `${m}m ${s}d`
    return `${s}d`
}

async function loadSystem() {
    loadingSystem.value = true
    try {
        const [ov, hl, tr, mt, er] = await Promise.all([
            getSystemOverviewApi(),
            getSystemHealthApi(),
            getSystemTrafficApi(trafficRange.value),
            getSystemMetricsApi(),
            getSystemErrorsApi(),
        ])
        overview.value = ov
        health.value = hl
        trafficPoints.value = tr.points
        metrics.value = mt
        recentErrors.value = er.errors
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal memuat status sistem.')
    } finally {
        loadingSystem.value = false
    }
}

async function loadUsers() {
    try {
        const res = await listAdminUsersApi({ search: userSearch.value, status: userStatus.value })
        users.value = res.users
        userSummary.value = res.summary
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal memuat daftar pengguna.')
    }
}

async function confirmSuspend(u: User) {
    emit('clear-status')
    try {
        const res = await suspendUserApi(u.id, suspendReason.value)
        suspendTarget.value = null
        suspendReason.value = ''
        emit('success', res.message)
        await loadUsers()
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal menangguhkan pengguna.')
    }
}

async function handleRestore(u: User) {
    emit('clear-status')
    try {
        const res = await restoreUserApi(u.id)
        emit('success', res.message)
        await loadUsers()
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal memulihkan pengguna.')
    }
}

async function loadLinks() {
    try {
        const res = await listAdminLinksApi({ search: linkSearch.value, status: linkStatus.value, pageSize: 50 })
        links.value = res.links
        linkSummary.value = res.summary
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal memuat daftar link.')
    }
}

async function confirmBlock(l: ModeratedLinkItem) {
    emit('clear-status')
    try {
        const res = await blockAdminLinkApi(l.id, blockReason.value)
        blockTarget.value = null
        blockReason.value = ''
        emit('success', res.message)
        await loadLinks()
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal memblokir link.')
    }
}

async function handleUnblock(l: ModeratedLinkItem) {
    emit('clear-status')
    try {
        const res = await unblockAdminLinkApi(l.id)
        emit('success', res.message)
        await loadLinks()
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal membuka blokir link.')
    }
}

async function handleRemoveLink(l: ModeratedLinkItem) {
    emit('clear-status')
    try {
        const res = await removeAdminLinkApi(l.id)
        emit('success', `${res.message} (/s/${l.code})`)
        await loadLinks()
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal menghapus link.')
    }
}

async function loadReports() {
    try {
        const res = await listAbuseReportsApi({ status: abuseStatus.value })
        reports.value = res.reports
        abuseSummary.value = res.summary
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal memuat laporan abuse.')
    }
}

async function handleReview(r: AbuseReportItem) {
    emit('clear-status')
    try {
        const res = await reviewAbuseReportApi(r.id)
        emit('success', res.message)
        await loadReports()
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal meninjau laporan.')
    }
}

async function handleResolve(r: AbuseReportItem, action: 'resolved' | 'dismissed') {
    emit('clear-status')
    try {
        const res = await resolveAbuseReportApi(r.id, {
            action,
            note: resolveNote.value,
            blockLink: action === 'resolved' && resolveBlockLink.value,
        })
        resolveTarget.value = null
        resolveNote.value = ''
        emit('success', res.message)
        await loadReports()
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal menyelesaikan laporan.')
    }
}

async function loadAudit() {
    try {
        const res = await listAuditLogsApi({
            action: auditAction.value,
            search: auditSearch.value,
            limit: 100,
        })
        auditLogs.value = res.logs
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal memuat audit logs.')
    }
}

watch(subTab, (next) => {
    if (next === 'overview') void loadSystem()
    else if (next === 'users') void loadUsers()
    else if (next === 'links') void loadLinks()
    else if (next === 'abuse') void loadReports()
    else if (next === 'audit') void loadAudit()
})

watch(trafficRange, () => void loadSystem())
watch(userStatus, () => void loadUsers())
watch(linkStatus, () => void loadLinks())
watch(abuseStatus, () => void loadReports())

onMounted(() => {
    void loadSystem()
})
</script>

<template>
    <div class="space-y-5">
        <!-- Admin Sub-Tabs -->
        <div class="grid grid-cols-2 gap-1.5 rounded-2xl bg-slate-100/90 p-1.5 sm:grid-cols-5">
            <button
                v-for="tab in [
                    { id: 'overview', label: 'Sistem & Health' },
                    { id: 'users', label: 'Users' },
                    { id: 'links', label: 'Moderasi Link' },
                    { id: 'abuse', label: 'Abuse Reports' },
                    { id: 'audit', label: 'Audit Logs' },
                ]"
                :key="tab.id"
                type="button"
                class="cursor-pointer rounded-xl px-3 py-2 text-xs font-semibold transition"
                :class="subTab === tab.id ? 'bg-white text-indigo-700 shadow-xs ring-1 ring-slate-200/70' : 'text-slate-500 hover:text-slate-800'"
                @click="subTab = tab.id as AdminSubTab"
            >
                {{ tab.label }}
            </button>
        </div>

        <!-- 5.4 System Overview, Traffic & Health Monitoring -->
        <div v-if="subTab === 'overview'" class="space-y-5">
            <div class="flex flex-wrap items-center justify-between gap-2">
                <div class="inline-flex rounded-xl border border-slate-200 bg-slate-100/80 p-1 text-xs font-semibold">
                    <button v-for="r in (['24h', '7d', '30d'] as const)" :key="r" type="button" class="cursor-pointer rounded-lg px-3 py-1 transition" :class="trafficRange === r ? 'bg-white text-indigo-700 shadow-xs' : 'text-slate-500'" @click="trafficRange = r">
                        {{ r }}
                    </button>
                </div>
                <button type="button" class="btn-secondary w-auto px-4 py-1.5 text-xs" :disabled="loadingSystem" @click="loadSystem">
                    {{ loadingSystem ? 'Memuat...' : 'Refresh' }}
                </button>
            </div>

            <div v-if="overview" class="grid grid-cols-2 gap-3 lg:grid-cols-4">
                <div class="kpi-card">
                    <div class="absolute inset-x-0 top-0 h-1 bg-gradient-to-r from-[#5b4cf5] to-[#06b6d4]" />
                    <p class="text-[11px] font-semibold text-slate-500">Total Users</p>
                    <p class="mt-1 font-mono text-2xl font-bold text-slate-900">{{ overview.totalUsers }}</p>
                    <p class="text-[11px] text-rose-600">{{ overview.suspendedUsers }} suspended · {{ overview.adminUsers }} admin</p>
                </div>
                <div class="kpi-card">
                    <div class="absolute inset-x-0 top-0 h-1 bg-gradient-to-r from-cyan-500 to-emerald-500" />
                    <p class="text-[11px] font-semibold text-slate-500">Total Links</p>
                    <p class="mt-1 font-mono text-2xl font-bold text-slate-900">{{ overview.totalLinks }}</p>
                    <p class="text-[11px] text-amber-600">{{ overview.blockedLinks }} diblokir · {{ overview.expiredLinks }} expired</p>
                </div>
                <div class="kpi-card">
                    <div class="absolute inset-x-0 top-0 h-1 bg-gradient-to-r from-violet-500 to-fuchsia-500" />
                    <p class="text-[11px] font-semibold text-slate-500">Klik 24 Jam</p>
                    <p class="mt-1 font-mono text-2xl font-bold text-slate-900">{{ overview.clicks24h }}</p>
                    <p class="text-[11px] text-slate-400">{{ overview.botClicks24h }} bot · {{ overview.totalClicks }} total</p>
                </div>
                <div class="kpi-card">
                    <div class="absolute inset-x-0 top-0 h-1 bg-gradient-to-r from-amber-400 to-rose-500" />
                    <p class="text-[11px] font-semibold text-slate-500">API & Abuse</p>
                    <p class="mt-1 font-mono text-2xl font-bold text-slate-900">{{ overview.apiRequests24h }}</p>
                    <p class="text-[11px] text-rose-600">{{ overview.pendingAbuseCount }} abuse pending · {{ overview.activeApiKeys }} key</p>
                </div>
            </div>

            <!-- Traffic Chart -->
            <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
                <h3 class="text-xs font-bold uppercase tracking-wide text-slate-600">Traffic Monitoring (Klik + API)</h3>
                <p v-if="trafficPoints.length === 0" class="py-8 text-center text-xs text-slate-400">Belum ada data traffic pada rentang ini.</p>
                <div v-else class="mt-4 flex h-32 items-end gap-1.5 overflow-x-auto">
                    <div v-for="pt in trafficPoints" :key="pt.bucket" class="flex min-w-5 flex-1 flex-col items-center gap-1">
                        <div class="flex w-full flex-col justify-end gap-0.5" :style="{ height: '100px' }">
                            <div
                                v-if="pt.apiRequests > 0"
                                class="w-full rounded-t bg-cyan-400"
                                :style="{ height: `${Math.max((pt.apiRequests / maxTraffic) * 100, 4)}%` }"
                                :title="`API: ${pt.apiRequests}`"
                            />
                            <div
                                v-if="pt.clicks > 0"
                                class="w-full rounded-t bg-[#5b4cf5]"
                                :style="{ height: `${Math.max((pt.clicks / maxTraffic) * 100, 4)}%` }"
                                :title="`Clicks: ${pt.clicks}`"
                            />
                        </div>
                        <span class="text-[9px] text-slate-400">{{ pt.bucket.includes('T') ? pt.bucket.slice(11, 16) : pt.bucket.slice(5) }}</span>
                    </div>
                </div>
                <div class="mt-3 flex gap-4 text-[11px] text-slate-500">
                    <span class="inline-flex items-center gap-1.5"><span class="h-2.5 w-2.5 rounded-sm bg-[#5b4cf5]" /> Klik Redirect</span>
                    <span class="inline-flex items-center gap-1.5"><span class="h-2.5 w-2.5 rounded-sm bg-cyan-400" /> Request API</span>
                </div>
            </div>

            <!-- Health Monitoring -->
            <div v-if="health" class="rounded-2xl border border-slate-200/80 bg-white p-4">
                <div class="mb-3 flex items-center justify-between">
                    <h3 class="text-xs font-bold uppercase tracking-wide text-slate-600">Health Monitoring</h3>
                    <span
                        class="rounded-full border px-2.5 py-0.5 text-[10px] font-bold uppercase"
                        :class="health.status === 'healthy' ? 'border-emerald-200 bg-emerald-50 text-emerald-700' : 'border-rose-200 bg-rose-50 text-rose-700'"
                    >
                        {{ health.status }}
                    </span>
                </div>
                <dl class="grid grid-cols-2 gap-3 text-xs sm:grid-cols-4">
                    <div class="rounded-xl bg-slate-50 p-3">
                        <dt class="text-slate-400">Database</dt>
                        <dd class="mt-1 font-mono font-bold text-slate-900">{{ health.databaseStatus.toUpperCase() }} ({{ health.databaseLatencyMs }}ms)</dd>
                    </div>
                    <div class="rounded-xl bg-slate-50 p-3">
                        <dt class="text-slate-400">Uptime</dt>
                        <dd class="mt-1 font-mono font-bold text-slate-900">{{ formatUptime(health.uptimeSeconds) }}</dd>
                    </div>
                    <div class="rounded-xl bg-slate-50 p-3">
                        <dt class="text-slate-400">Memory Heap</dt>
                        <dd class="mt-1 font-mono font-bold text-slate-900">{{ health.memoryAllocMb }} / {{ health.memorySysMb }} MB</dd>
                    </div>
                    <div class="rounded-xl bg-slate-50 p-3">
                        <dt class="text-slate-400">Goroutines / SSE</dt>
                        <dd class="mt-1 font-mono font-bold text-slate-900">{{ health.goroutines }} / {{ health.sseSubscribers }}</dd>
                    </div>
                </dl>
                <p class="mt-2.5 font-mono text-[11px] text-slate-400">
                    {{ health.goVersion }} · {{ health.numCpu }} CPU · DB Pool {{ health.dbOpenConns }}/{{ health.dbMaxConns }} ({{ health.dbIdleConns }} idle)
                </p>
            </div>

            <!-- Live HTTP Metrics & Error Monitoring (6.7) -->
            <div v-if="metrics" class="rounded-2xl border border-slate-200/80 bg-white p-4">
                <div class="mb-3 flex items-center justify-between">
                    <h3 class="text-xs font-bold uppercase tracking-wide text-slate-600">Metrics & Error Monitoring</h3>
                    <span class="font-mono text-[10px] text-slate-400">Prometheus: /metrics</span>
                </div>
                <dl class="grid grid-cols-2 gap-3 text-xs sm:grid-cols-4">
                    <div class="rounded-xl bg-slate-50 p-3">
                        <dt class="text-slate-400">HTTP Requests</dt>
                        <dd class="mt-1 font-mono font-bold text-slate-900">{{ metrics.totalRequests.toLocaleString('id-ID') }} ({{ metrics.inFlight }} active)</dd>
                    </div>
                    <div class="rounded-xl bg-slate-50 p-3">
                        <dt class="text-slate-400">Avg Latency</dt>
                        <dd class="mt-1 font-mono font-bold text-slate-900">{{ metrics.avgLatencyMs }} ms</dd>
                    </div>
                    <div class="rounded-xl bg-slate-50 p-3">
                        <dt class="text-slate-400">Errors (4xx / 5xx)</dt>
                        <dd class="mt-1 font-mono font-bold" :class="metrics.totalErrors5xx > 0 ? 'text-rose-600' : 'text-slate-900'">{{ metrics.total4xx }} / {{ metrics.totalErrors5xx }}</dd>
                    </div>
                    <div class="rounded-xl bg-slate-50 p-3">
                        <dt class="text-slate-400">Worker Queue</dt>
                        <dd class="mt-1 font-mono font-bold text-slate-900">{{ metrics.queueDepth }} q · {{ metrics.queueProcessed }} ok · {{ metrics.queueDropped }} drop</dd>
                    </div>
                </dl>
                <div v-if="recentErrors.length > 0" class="mt-3 rounded-xl border border-rose-100 bg-rose-50/50 p-3">
                    <p class="mb-1.5 text-[11px] font-semibold text-rose-700">Recent 5xx Errors ({{ recentErrors.length }})</p>
                    <ul class="space-y-1 font-mono text-[11px] text-rose-800">
                        <li v-for="(ev, idx) in recentErrors.slice(0, 5)" :key="idx" class="truncate">
                            [{{ ev.status }}] {{ ev.method }} {{ ev.path }} — {{ ev.message }} <span v-if="ev.requestId" class="text-rose-400">(req={{ ev.requestId }})</span>
                        </li>
                    </ul>
                </div>
            </div>
        </div>

        <!-- 5.1 User Administration -->
        <div v-else-if="subTab === 'users'" class="space-y-4">
            <div class="flex flex-wrap items-center gap-2">
                <input v-model="userSearch" type="text" placeholder="Cari nama, username, email..." class="form-input max-w-xs py-2 text-xs" @keyup.enter="loadUsers" />
                <select v-model="userStatus" class="form-input w-auto py-2 text-xs">
                    <option value="">Semua Status ({{ userSummary.total }})</option>
                    <option value="active">Aktif ({{ userSummary.active }})</option>
                    <option value="suspended">Suspended ({{ userSummary.suspended }})</option>
                </select>
                <button type="button" class="btn-secondary w-auto px-4 py-2 text-xs" @click="loadUsers">Cari</button>
            </div>

            <div class="overflow-x-auto rounded-2xl border border-slate-200/80 bg-white">
                <table class="min-w-full divide-y divide-slate-200 text-left text-xs">
                    <thead class="bg-slate-50/70 text-[11px] font-semibold text-slate-500">
                        <tr>
                            <th class="px-4 py-2.5">Pengguna</th>
                            <th class="px-4 py-2.5">Role</th>
                            <th class="px-4 py-2.5">Status</th>
                            <th class="px-4 py-2.5 text-right">Aksi</th>
                        </tr>
                    </thead>
                    <tbody class="divide-y divide-slate-100">
                        <tr v-for="u in users" :key="u.id">
                            <td class="px-4 py-3">
                                <p class="font-semibold text-slate-900">{{ u.firstName }} {{ u.lastName }}</p>
                                <p class="text-[11px] text-slate-500">@{{ u.username }} · {{ u.email }}</p>
                                <p v-if="u.isSuspended && u.suspendedReason" class="mt-0.5 text-[11px] text-rose-600">Alasan: {{ u.suspendedReason }}</p>
                            </td>
                            <td class="px-4 py-3 font-mono uppercase text-[11px] text-slate-600">{{ u.role }}</td>
                            <td class="px-4 py-3">
                                <span class="rounded-full border px-2 py-0.5 text-[10px] font-bold uppercase" :class="u.isSuspended ? 'border-rose-200 bg-rose-50 text-rose-700' : 'border-emerald-200 bg-emerald-50 text-emerald-700'">
                                    {{ u.isSuspended ? 'Suspended' : 'Aktif' }}
                                </span>
                            </td>
                            <td class="px-4 py-3 text-right whitespace-nowrap">
                                <template v-if="u.id !== currentUser.id">
                                    <button v-if="u.isSuspended" type="button" class="cursor-pointer font-semibold text-emerald-600 hover:underline" @click="handleRestore(u)">Restore</button>
                                    <template v-else-if="suspendTarget === u.id">
                                        <div class="inline-flex items-center gap-1.5">
                                            <input v-model="suspendReason" type="text" placeholder="Alasan..." class="w-32 rounded-lg border border-slate-300 px-2 py-1 text-[11px]" />
                                            <button type="button" class="cursor-pointer rounded-lg bg-rose-600 px-2 py-1 text-[11px] font-semibold text-white" @click="confirmSuspend(u)">OK</button>
                                            <button type="button" class="cursor-pointer text-[11px] text-slate-500" @click="suspendTarget = null">Batal</button>
                                        </div>
                                    </template>
                                    <button v-else type="button" class="cursor-pointer font-semibold text-rose-600 hover:underline" @click="suspendTarget = u.id; suspendReason = ''">Suspend</button>
                                </template>
                                <span v-else class="text-slate-400">Anda</span>
                            </td>
                        </tr>
                    </tbody>
                </table>
            </div>
        </div>

        <!-- 5.2 Link Moderation -->
        <div v-else-if="subTab === 'links'" class="space-y-4">
            <div class="flex flex-wrap items-center gap-2">
                <input v-model="linkSearch" type="text" placeholder="Cari code, URL, pemilik..." class="form-input max-w-xs py-2 text-xs" @keyup.enter="loadLinks" />
                <select v-model="linkStatus" class="form-input w-auto py-2 text-xs">
                    <option value="">Semua ({{ linkSummary.total }})</option>
                    <option value="active">Aktif ({{ linkSummary.active }})</option>
                    <option value="blocked">Blocked ({{ linkSummary.blocked }})</option>
                    <option value="expired">Expired ({{ linkSummary.expired }})</option>
                </select>
                <button type="button" class="btn-secondary w-auto px-4 py-2 text-xs" @click="loadLinks">Cari</button>
            </div>

            <div class="overflow-x-auto rounded-2xl border border-slate-200/80 bg-white">
                <table class="min-w-full divide-y divide-slate-200 text-left text-xs">
                    <thead class="bg-slate-50/70 text-[11px] font-semibold text-slate-500">
                        <tr>
                            <th class="px-4 py-2.5">Short Link & Tujuan</th>
                            <th class="px-4 py-2.5">Pemilik</th>
                            <th class="px-4 py-2.5">Status</th>
                            <th class="px-4 py-2.5 text-right">Aksi</th>
                        </tr>
                    </thead>
                    <tbody class="divide-y divide-slate-100">
                        <tr v-for="l in links" :key="l.id">
                            <td class="px-4 py-3 max-w-xs">
                                <p class="font-mono font-semibold text-primary">/s/{{ l.code }}</p>
                                <p class="truncate text-[11px] text-slate-500">{{ l.originalUrl }}</p>
                                <p v-if="l.isBlocked && l.blockedReason" class="text-[11px] text-rose-600">{{ l.blockedReason }}</p>
                            </td>
                            <td class="px-4 py-3 text-[11px] text-slate-600">{{ l.ownerEmail || 'Guest' }}</td>
                            <td class="px-4 py-3 whitespace-nowrap">
                                <span class="rounded-full border px-2 py-0.5 text-[10px] font-bold uppercase" :class="l.isBlocked ? 'border-rose-200 bg-rose-50 text-rose-700' : l.isActive ? 'border-emerald-200 bg-emerald-50 text-emerald-700' : 'border-slate-200 bg-slate-100 text-slate-600'">
                                    {{ l.isBlocked ? 'Blocked' : l.isActive ? 'Aktif' : 'Nonaktif' }}
                                </span>
                            </td>
                            <td class="px-4 py-3 text-right whitespace-nowrap space-x-2">
                                <button v-if="l.isBlocked" type="button" class="cursor-pointer font-semibold text-emerald-600 hover:underline" @click="handleUnblock(l)">Unblock</button>
                                <template v-else-if="blockTarget === l.id">
                                    <input v-model="blockReason" type="text" placeholder="Alasan blokir..." class="w-32 rounded-lg border border-slate-300 px-2 py-1 text-[11px]" />
                                    <button type="button" class="cursor-pointer rounded-lg bg-rose-600 px-2 py-1 text-[11px] font-semibold text-white" @click="confirmBlock(l)">Blokir</button>
                                    <button type="button" class="cursor-pointer text-[11px] text-slate-500" @click="blockTarget = null">Batal</button>
                                </template>
                                <button v-else type="button" class="cursor-pointer font-semibold text-amber-600 hover:underline" @click="blockTarget = l.id; blockReason = ''">Block</button>
                                <button type="button" class="cursor-pointer font-semibold text-rose-600 hover:underline" @click="handleRemoveLink(l)">Hapus</button>
                            </td>
                        </tr>
                    </tbody>
                </table>
            </div>
        </div>

        <!-- 5.3 Abuse Management -->
        <div v-else-if="subTab === 'abuse'" class="space-y-4">
            <div class="flex flex-wrap items-center gap-2">
                <select v-model="abuseStatus" class="form-input w-auto py-2 text-xs">
                    <option value="">Semua ({{ abuseSummary.total }})</option>
                    <option value="pending">Pending ({{ abuseSummary.pending }})</option>
                    <option value="reviewing">Reviewing ({{ abuseSummary.reviewing }})</option>
                    <option value="resolved">Resolved ({{ abuseSummary.resolved }})</option>
                    <option value="dismissed">Dismissed ({{ abuseSummary.dismissed }})</option>
                </select>
                <button type="button" class="btn-secondary w-auto px-4 py-2 text-xs" @click="loadReports">Muat Ulang</button>
            </div>

            <p v-if="reports.length === 0" class="rounded-2xl border border-dashed border-slate-200 py-8 text-center text-xs text-slate-400">Belum ada laporan abuse.</p>
            <div v-for="r in reports" :key="r.id" class="rounded-2xl border border-slate-200/80 bg-white p-4 space-y-2.5">
                <div class="flex flex-wrap items-start justify-between gap-2">
                    <div>
                        <div class="flex flex-wrap items-center gap-2">
                            <span class="font-mono text-sm font-bold text-primary">/s/{{ r.code }}</span>
                            <span class="rounded-full bg-rose-50 px-2 py-0.5 text-[10px] font-bold uppercase text-rose-700">{{ r.reason }}</span>
                            <span class="rounded-full border px-2 py-0.5 text-[10px] font-bold uppercase" :class="r.status === 'pending' ? 'border-amber-200 bg-amber-50 text-amber-700' : r.status === 'reviewing' ? 'border-cyan-200 bg-cyan-50 text-cyan-700' : 'border-emerald-200 bg-emerald-50 text-emerald-700'">
                                {{ r.status }}
                            </span>
                        </div>
                        <p v-if="r.details" class="mt-1 text-xs text-slate-700">{{ r.details }}</p>
                        <p class="mt-1 text-[11px] text-slate-400">Pelapor: {{ r.reporterEmail || 'Anonim' }} · {{ formatTime(r.createdAt) }}</p>
                    </div>
                    <div class="flex items-center gap-2 text-xs">
                        <button v-if="r.status === 'pending'" type="button" class="btn-secondary w-auto px-3 py-1.5 text-xs" @click="handleReview(r)">Review</button>
                        <button v-if="r.status === 'pending' || r.status === 'reviewing'" type="button" class="btn-primary w-auto px-3 py-1.5 text-xs" @click="resolveTarget = r.id; resolveNote = ''">Resolve</button>
                    </div>
                </div>

                <div v-if="resolveTarget === r.id" class="flex flex-wrap items-center gap-2 border-t border-slate-100 pt-3">
                    <input v-model="resolveNote" type="text" placeholder="Catatan resolusi..." class="form-input flex-1 py-1.5 text-xs" />
                    <label class="inline-flex items-center gap-1.5 text-xs text-slate-700">
                        <input v-model="resolveBlockLink" type="checkbox" class="rounded text-rose-600" />
                        Blokir Link
                    </label>
                    <button type="button" class="btn-primary w-auto px-3 py-1.5 text-xs" @click="handleResolve(r, 'resolved')">Tandai Resolved</button>
                    <button type="button" class="btn-secondary w-auto px-3 py-1.5 text-xs" @click="handleResolve(r, 'dismissed')">Tolak</button>
                    <button type="button" class="cursor-pointer text-xs text-slate-500" @click="resolveTarget = null">Batal</button>
                </div>
                <p v-if="r.resolutionNote" class="border-t border-slate-100 pt-2 text-[11px] text-emerald-700">Catatan: {{ r.resolutionNote }}</p>
            </div>
        </div>

        <!-- 5.4 Audit Logs -->
        <div v-else class="space-y-4">
            <div class="flex flex-wrap items-center gap-2">
                <input v-model="auditSearch" type="text" placeholder="Cari aktor, aksi, target..." class="form-input max-w-xs py-2 text-xs" @keyup.enter="loadAudit" />
                <select v-model="auditAction" class="form-input w-auto py-2 text-xs" @change="loadAudit">
                    <option value="">Semua Aksi</option>
                    <option value="user.suspend">user.suspend</option>
                    <option value="user.restore">user.restore</option>
                    <option value="link.block">link.block</option>
                    <option value="link.unblock">link.unblock</option>
                    <option value="link.remove">link.remove</option>
                    <option value="abuse.review">abuse.review</option>
                    <option value="abuse.resolve">abuse.resolve</option>
                </select>
                <button type="button" class="btn-secondary w-auto px-4 py-2 text-xs" @click="loadAudit">Refresh</button>
            </div>

            <div class="overflow-x-auto rounded-2xl border border-slate-200/80 bg-white">
                <table class="min-w-full divide-y divide-slate-200 text-left text-xs">
                    <thead class="bg-slate-50/70 text-[11px] font-semibold text-slate-500">
                        <tr>
                            <th class="px-4 py-2.5">Aksi</th>
                            <th class="px-4 py-2.5">Aktor</th>
                            <th class="px-4 py-2.5">Detail</th>
                            <th class="px-4 py-2.5 text-right">Waktu</th>
                        </tr>
                    </thead>
                    <tbody class="divide-y divide-slate-100">
                        <tr v-if="auditLogs.length === 0">
                            <td colspan="4" class="px-4 py-8 text-center text-slate-400">Belum ada audit log.</td>
                        </tr>
                        <tr v-for="log in auditLogs" :key="log.id">
                            <td class="px-4 py-2.5 whitespace-nowrap">
                                <span class="rounded-lg bg-indigo-50 px-2 py-0.5 font-mono text-[11px] font-bold text-indigo-700">{{ log.action }}</span>
                                <span class="ml-1.5 text-[10px] text-slate-400">{{ log.targetType }}</span>
                            </td>
                            <td class="px-4 py-2.5 text-[11px] text-slate-700">
                                {{ log.actorEmail || log.actorRole }}
                                <span v-if="log.ipAddress" class="block font-mono text-[10px] text-slate-400">{{ log.ipAddress }}</span>
                            </td>
                            <td class="px-4 py-2.5 max-w-xs truncate font-mono text-[10px] text-slate-500">{{ log.details ? JSON.stringify(log.details) : '-' }}</td>
                            <td class="px-4 py-2.5 text-right font-mono text-[11px] text-slate-400 whitespace-nowrap">{{ formatTime(log.createdAt) }}</td>
                        </tr>
                    </tbody>
                </table>
            </div>
        </div>
    </div>
</template>
