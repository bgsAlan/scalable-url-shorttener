<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
    ApiError,
    getAnalyticsExportUrl,
    getAnalyticsOverviewApi,
    getAnalyticsStreamUrl,
    getLinkAnalyticsApi,
    type AnalyticsDashboardResponse,
    type AnalyticsQueryParams,
    type AnalyticsRangePreset,
    type BreakdownItem,
    type ClickEventItem,
    type LinkAnalyticsResponse,
    type TimeSeriesPoint,
    type User,
} from '../lib/api'
import AnalyticsBreakdownCard from './AnalyticsBreakdownCard.vue'

type RangeOption = Exclude<AnalyticsRangePreset, 'custom'>

const RANGE_OPTIONS: Array<{ value: RangeOption; label: string }> = [
    { value: '24h', label: '24 Jam' },
    { value: '7d', label: '7 Hari' },
    { value: '30d', label: '30 Hari' },
    { value: '90d', label: '90 Hari' },
    { value: 'all', label: 'Semua' },
]

const props = withDefaults(
    defineProps<{
        currentUser: User
        initialLinkId?: string | null
    }>(),
    {
        initialLinkId: null,
    },
)

const emit = defineEmits<{
    error: [message: string]
    'clear-link': []
}>()

const isAdmin = computed(() => props.currentUser.role === 'admin')

const selectedLinkId = ref<string>(props.initialLinkId ?? '')
const scope = ref<'' | 'all'>('')
const rangePreset = ref<RangeOption>('7d')
const customFrom = ref('')
const customTo = ref('')
const includeBots = ref(false)

const loading = ref(false)
const loadError = ref('')
const dashboard = ref<AnalyticsDashboardResponse | null>(null)
const linkReport = ref<LinkAnalyticsResponse | null>(null)

// Real-time SSE state
const sseState = ref<'connecting' | 'live' | 'offline'>('connecting')
const livePulse = ref(false)
const liveClicksSession = ref(0)
const hoveredIndex = ref<number | null>(null)

let eventSource: EventSource | null = null
let pulseTimer: ReturnType<typeof setTimeout> | null = null
let fetchSeq = 0

const activeReport = computed(() =>
    selectedLinkId.value ? linkReport.value : dashboard.value,
)

const queryParams = computed<AnalyticsQueryParams>(() => {
    const useCustom = Boolean(customFrom.value.trim() || customTo.value.trim())
    return {
        range: useCustom ? '' : rangePreset.value,
        from: customFrom.value.trim() || undefined,
        to: customTo.value.trim() || undefined,
        includeBots: includeBots.value,
        scope: isAdmin.value ? scope.value : '',
    }
})

const exportUrl = computed(() =>
    getAnalyticsExportUrl(queryParams.value, selectedLinkId.value || undefined),
)

const trends = computed<TimeSeriesPoint[]>(() => activeReport.value?.trends ?? [])

const maxTrendValue = computed(() => {
    let max = 1
    for (const pt of trends.value) {
        if (pt.clicks > max) max = pt.clicks
    }
    return max
})

const chartWidth = 720
const chartHeight = 200
const chartPadX = 32
const chartPadY = 20

const chartPoints = computed(() => {
    const list = trends.value
    if (list.length === 0) return []
    const usableW = chartWidth - chartPadX * 2
    const usableH = chartHeight - chartPadY * 2
    return list.map((pt, idx) => {
        const x =
            list.length === 1
                ? chartWidth / 2
                : chartPadX + (idx / (list.length - 1)) * usableW
        const y = chartPadY + usableH - (pt.clicks / maxTrendValue.value) * usableH
        return { x, y, pt, idx }
    })
})

const linePath = computed(() =>
    chartPoints.value
        .map((p, i) => `${i === 0 ? 'M' : 'L'}${p.x.toFixed(1)} ${p.y.toFixed(1)}`)
        .join(' '),
)

const areaPath = computed(() => {
    const pts = chartPoints.value
    if (pts.length === 0) return ''
    const baseY = chartHeight - chartPadY
    const first = pts[0]!
    const last = pts[pts.length - 1]!
    return `${linePath.value} L${last.x.toFixed(1)} ${baseY} L${first.x.toFixed(1)} ${baseY} Z`
})

const hoveredPoint = computed(() => {
    if (hoveredIndex.value === null) return null
    return chartPoints.value[hoveredIndex.value] ?? null
})

function formatBucketLabel(bucket: string): string {
    if (!bucket) return ''
    if (bucket.includes('T')) {
        const d = new Date(bucket)
        if (!Number.isNaN(d.getTime())) {
            return d.toLocaleString('id-ID', {
                day: '2-digit',
                month: 'short',
                hour: '2-digit',
                minute: '2-digit',
            })
        }
    }
    const d = new Date(`${bucket}T00:00:00Z`)
    if (!Number.isNaN(d.getTime())) {
        return d.toLocaleDateString('id-ID', { day: '2-digit', month: 'short' })
    }
    return bucket
}

function formatTime(iso: string): string {
    const d = new Date(iso)
    if (Number.isNaN(d.getTime())) return '-'
    return d.toLocaleString('id-ID', {
        day: '2-digit',
        month: 'short',
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
    })
}

async function loadAnalytics() {
    const seq = ++fetchSeq
    loading.value = true
    loadError.value = ''
    try {
        if (selectedLinkId.value) {
            const res = await getLinkAnalyticsApi(selectedLinkId.value, queryParams.value)
            if (seq !== fetchSeq) return
            linkReport.value = res
        } else {
            const res = await getAnalyticsOverviewApi(queryParams.value)
            if (seq !== fetchSeq) return
            dashboard.value = res
        }
    } catch (err) {
        if (seq !== fetchSeq) return
        loadError.value =
            err instanceof ApiError ? err.message : 'Gagal memuat data analitik.'
        emit('error', loadError.value)
    } finally {
        if (seq === fetchSeq) {
            loading.value = false
        }
    }
}

function bumpBreakdown(list: BreakdownItem[], label: string) {
    const clean = label || 'Unknown'
    const existing = list.find((item) => item.label === clean)
    if (existing) {
        existing.count += 1
    } else {
        list.unshift({ label: clean, count: 1, percentage: 0 })
    }
    const total = list.reduce((sum, item) => sum + item.count, 0)
    if (total > 0) {
        for (const item of list) {
            item.percentage = Math.round((item.count / total) * 1000) / 10
        }
    }
    list.sort((a, b) => b.count - a.count)
}

function applyLiveClick(evt: ClickEventItem) {
    liveClicksSession.value += 1
    livePulse.value = true
    if (pulseTimer) clearTimeout(pulseTimer)
    pulseTimer = setTimeout(() => {
        livePulse.value = false
    }, 900)

    const target = selectedLinkId.value ? linkReport.value : dashboard.value
    if (!target) return

    target.summary.totalClicks += 1
    if (evt.isBot) {
        target.summary.botClicks += 1
    } else {
        target.summary.humanClicks += 1
    }
    if (target.summary.totalClicks > 0) {
        target.summary.botPercentage =
            Math.round((target.summary.botClicks / target.summary.totalClicks) * 10000) / 100
    }

    if (!includeBots.value && evt.isBot) return

    // Update live chart bucket
    const d = new Date(evt.clickedAt)
    const bucketKey =
        target.range.bucket === 'hour'
            ? `${d.toISOString().slice(0, 13)}:00Z`
            : d.toISOString().slice(0, 10)
    const existingBucket = target.trends.find((p) => p.bucket === bucketKey)
    if (existingBucket) {
        existingBucket.clicks += 1
        if (evt.isBot) existingBucket.botClicks += 1
    } else {
        target.trends.push({
            bucket: bucketKey,
            clicks: 1,
            uniqueVisitors: evt.isBot ? 0 : 1,
            botClicks: evt.isBot ? 1 : 0,
        })
    }

    // Update breakdown cards
    bumpBreakdown(target.devices, evt.deviceType)
    bumpBreakdown(target.browsers, evt.browser)
    bumpBreakdown(target.os, evt.os)
    bumpBreakdown(target.countries, evt.country)
    bumpBreakdown(target.trafficSources, evt.trafficSource)
    bumpBreakdown(target.referrers, evt.referrerHost || 'Direct / None')
    if (evt.utmCampaign) bumpBreakdown(target.utmCampaigns, evt.utmCampaign)
    if (evt.utmSource) bumpBreakdown(target.utmSources, evt.utmSource)
    if (evt.utmMedium) bumpBreakdown(target.utmMediums, evt.utmMedium)

    // Prepend live activity feed (keep max 30)
    target.recentActivity.unshift(evt)
    if (target.recentActivity.length > 30) {
        target.recentActivity.pop()
    }

    // Update top link count in overview
    if (!selectedLinkId.value && dashboard.value) {
        const top = dashboard.value.topLinks.find((l) => l.shortUrlId === evt.shortUrlId)
        if (top) {
            top.clicks += 1
            top.lastClickedAt = evt.clickedAt
            dashboard.value.topLinks.sort((a, b) => b.clicks - a.clicks)
        }
    }
}

function connectStream() {
    disconnectStream()
    sseState.value = 'connecting'
    const url = getAnalyticsStreamUrl({
        scope: isAdmin.value ? scope.value : '',
        linkId: selectedLinkId.value || undefined,
    })
    const es = new EventSource(url, { withCredentials: true })
    es.addEventListener('connected', () => {
        sseState.value = 'live'
    })
    es.addEventListener('click', (event) => {
        sseState.value = 'live'
        try {
            const parsed = JSON.parse((event as MessageEvent<string>).data) as {
                event?: ClickEventItem
            }
            if (parsed.event) {
                applyLiveClick(parsed.event)
            }
        } catch {
            // Abaikan payload rusak
        }
    })
    es.onerror = () => {
        sseState.value = 'offline'
    }
    eventSource = es
}

function disconnectStream() {
    if (eventSource) {
        eventSource.close()
        eventSource = null
    }
}

function selectRange(next: RangeOption) {
    customFrom.value = ''
    customTo.value = ''
    rangePreset.value = next
}

function clearCustomDates() {
    customFrom.value = ''
    customTo.value = ''
}

function openLinkAnalytics(id: string) {
    selectedLinkId.value = id
}

function backToOverview() {
    selectedLinkId.value = ''
    linkReport.value = null
    emit('clear-link')
}

function setScope(next: '' | 'all') {
    if (scope.value === next) return
    scope.value = next
}

watch(
    () => props.initialLinkId,
    (next) => {
        if (next && next !== selectedLinkId.value) {
            selectedLinkId.value = next
        }
    },
)

watch([rangePreset, customFrom, customTo, includeBots, scope, selectedLinkId], () => {
    void loadAnalytics()
})

watch([scope, selectedLinkId], () => {
    connectStream()
})

onMounted(() => {
    void loadAnalytics()
    connectStream()
})

onBeforeUnmount(() => {
    disconnectStream()
    if (pulseTimer) clearTimeout(pulseTimer)
})
</script>

<template>
    <div class="space-y-5">
        <!-- Header -->
        <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
            <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-2">
                    <button
                        v-if="selectedLinkId"
                        type="button"
                        class="cursor-pointer rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-600 transition hover:bg-slate-50"
                        @click="backToOverview"
                    >
                        ← Overview
                    </button>
                    <h2 class="text-base font-semibold text-slate-900">
                        {{
                            selectedLinkId && linkReport
                                ? `Analitik /s/${linkReport.code}`
                                : 'Dashboard Analitik'
                        }}
                    </h2>
                    <span
                        class="inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-[11px] font-semibold"
                        :class="
                            sseState === 'live'
                                ? 'border-emerald-200 bg-emerald-50 text-emerald-700'
                                : sseState === 'connecting'
                                  ? 'border-amber-200 bg-amber-50 text-amber-700'
                                  : 'border-slate-200 bg-slate-100 text-slate-600'
                        "
                    >
                        <span
                            class="h-2 w-2 rounded-full"
                            :class="
                                sseState === 'live'
                                    ? 'animate-pulse bg-emerald-500'
                                    : sseState === 'connecting'
                                      ? 'bg-amber-500'
                                      : 'bg-slate-400'
                            "
                        />
                        {{
                            sseState === 'live'
                                ? 'Live'
                                : sseState === 'connecting'
                                  ? 'Menyambung'
                                  : 'Offline'
                        }}
                    </span>
                    <span
                        v-if="liveClicksSession > 0"
                        class="rounded-full px-2 py-0.5 text-[11px] font-semibold transition"
                        :class="
                            livePulse
                                ? 'scale-105 bg-primary text-white'
                                : 'bg-indigo-50 text-indigo-700'
                        "
                    >
                        +{{ liveClicksSession }} live
                    </span>
                </div>
                <p v-if="selectedLinkId && linkReport" class="mt-1 truncate text-xs text-slate-500">
                    {{ linkReport.originalUrl }}
                </p>
                <p v-else class="mt-0.5 text-xs text-slate-500">
                    Pantau klik, pengunjung unik, lokasi, perangkat, referrer, UTM, dan aktivitas secara real-time.
                </p>
            </div>

            <div class="flex flex-wrap items-center gap-2">
                <div
                    v-if="isAdmin && !selectedLinkId"
                    class="inline-flex rounded-xl border border-slate-200 bg-slate-100/90 p-1 text-xs font-semibold"
                >
                    <button
                        type="button"
                        class="cursor-pointer rounded-lg px-3 py-1.5 transition"
                        :class="scope === '' ? 'bg-surface text-indigo-700 shadow-xs' : 'text-slate-500 hover:text-slate-800'"
                        @click="setScope('')"
                    >
                        Link Saya
                    </button>
                    <button
                        type="button"
                        class="cursor-pointer rounded-lg px-3 py-1.5 transition"
                        :class="scope === 'all' ? 'bg-surface text-indigo-700 shadow-xs' : 'text-slate-500 hover:text-slate-800'"
                        @click="setScope('all')"
                    >
                        Semua
                    </button>
                </div>
                <a
                    :href="exportUrl"
                    class="btn-secondary w-auto px-3.5 py-2 text-xs"
                >
                    Export CSV
                </a>
                <button
                    type="button"
                    class="btn-secondary w-auto px-3.5 py-2 text-xs"
                    :disabled="loading"
                    @click="loadAnalytics"
                >
                    {{ loading ? 'Memuat...' : 'Muat Ulang' }}
                </button>
            </div>
        </div>

        <!-- Filters Toolbar -->
        <div class="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-slate-200/80 bg-slate-50/75 p-3">
            <div class="flex flex-wrap items-center gap-1.5">
                <button
                    v-for="opt in RANGE_OPTIONS"
                    :key="opt.value"
                    type="button"
                    class="cursor-pointer rounded-xl border px-3 py-1.5 text-xs font-semibold transition"
                    :class="
                        !customFrom && !customTo && rangePreset === opt.value
                            ? 'border-transparent bg-gradient-to-r from-[#5b4cf5] to-[#0891b2] text-white shadow-sm shadow-indigo-500/20'
                            : 'border-slate-200 bg-white text-slate-600 hover:border-indigo-200 hover:text-indigo-700'
                    "
                    @click="selectRange(opt.value)"
                >
                    {{ opt.label }}
                </button>
            </div>

            <div class="flex flex-wrap items-center gap-2 text-xs">
                <input
                    v-model="customFrom"
                    type="date"
                    aria-label="Dari tanggal"
                    class="rounded-xl border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 focus:border-primary focus:ring-2 focus:ring-primary/15 focus:outline-none"
                />
                <span class="text-slate-400">–</span>
                <input
                    v-model="customTo"
                    type="date"
                    aria-label="Sampai tanggal"
                    class="rounded-xl border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 focus:border-primary focus:ring-2 focus:ring-primary/15 focus:outline-none"
                />
                <button
                    v-if="customFrom || customTo"
                    type="button"
                    class="cursor-pointer font-semibold text-primary hover:underline"
                    @click="clearCustomDates"
                >
                    Reset
                </button>

                <label class="ml-1 inline-flex cursor-pointer items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 transition hover:border-indigo-200">
                    <input v-model="includeBots" type="checkbox" class="rounded border-slate-300 text-primary" />
                    <span>Sertakan Bot</span>
                </label>
            </div>
        </div>

        <div v-if="loadError" role="alert" class="alert alert-error mb-0">
            {{ loadError }}
        </div>

        <div v-if="loading && !activeReport" class="py-12 text-center text-sm text-slate-500">
            Memuat data analitik...
        </div>

        <template v-else-if="activeReport">
            <!-- KPI Summary Cards -->
            <div class="grid grid-cols-2 gap-3 lg:grid-cols-4">
                <div
                    class="kpi-card border-indigo-100"
                    :class="livePulse ? 'ring-2 ring-primary/40' : ''"
                >
                    <div class="absolute inset-x-0 top-0 h-1 bg-gradient-to-r from-[#5b4cf5] to-[#06b6d4]" />
                    <div class="flex items-center justify-between gap-2">
                        <p class="text-[11px] font-semibold text-slate-500">
                            {{ includeBots ? 'Total Klik (Semua)' : 'Klik Manusia' }}
                        </p>
                        <span class="flex h-7 w-7 items-center justify-center rounded-lg bg-indigo-50 text-indigo-600">
                            <svg class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                <path d="m13 2-9 12h7l-1 8 9-12h-7l1-8z" />
                            </svg>
                        </span>
                    </div>
                    <p class="mt-2 font-mono text-2xl font-bold text-slate-900">
                        {{
                            (includeBots
                                ? activeReport.summary.totalClicks
                                : activeReport.summary.humanClicks
                            ).toLocaleString('id-ID')
                        }}
                    </p>
                </div>
                <div class="kpi-card border-cyan-100">
                    <div class="absolute inset-x-0 top-0 h-1 bg-gradient-to-r from-cyan-500 to-emerald-500" />
                    <div class="flex items-center justify-between gap-2">
                        <p class="text-[11px] font-semibold text-slate-500">Unique Visitors</p>
                        <span class="flex h-7 w-7 items-center justify-center rounded-lg bg-cyan-50 text-cyan-600">
                            <svg class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
                                <circle cx="9" cy="7" r="4" />
                                <path d="M22 21v-2a4 4 0 0 0-3-3.87" />
                                <path d="M16 3.13a4 4 0 0 1 0 7.75" />
                            </svg>
                        </span>
                    </div>
                    <p class="mt-2 font-mono text-2xl font-bold text-slate-900">
                        {{ activeReport.summary.uniqueVisitors.toLocaleString('id-ID') }}
                    </p>
                </div>
                <div class="kpi-card border-amber-100">
                    <div class="absolute inset-x-0 top-0 h-1 bg-gradient-to-r from-amber-400 to-orange-500" />
                    <div class="flex items-center justify-between gap-2">
                        <p class="text-[11px] font-semibold text-slate-500">Bot Traffic</p>
                        <span class="flex h-7 w-7 items-center justify-center rounded-lg bg-amber-50 text-amber-600">
                            <svg class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                <rect x="3" y="11" width="18" height="10" rx="2" />
                                <circle cx="12" cy="5" r="2" />
                                <path d="M12 7v4" />
                            </svg>
                        </span>
                    </div>
                    <p class="mt-2 font-mono text-2xl font-bold text-slate-900">
                        {{ activeReport.summary.botClicks.toLocaleString('id-ID') }}
                        <span class="text-xs font-semibold text-amber-600">
                            ({{ activeReport.summary.botPercentage }}%)
                        </span>
                    </p>
                </div>
                <div class="kpi-card border-violet-100">
                    <div class="absolute inset-x-0 top-0 h-1 bg-gradient-to-r from-violet-500 to-fuchsia-500" />
                    <div class="flex items-center justify-between gap-2">
                        <p class="text-[11px] font-semibold text-slate-500">Total Tercatat</p>
                        <span class="flex h-7 w-7 items-center justify-center rounded-lg bg-violet-50 text-violet-600">
                            <svg class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                <path d="M3 3v18h18" />
                                <path d="m19 9-5 5-4-4-3 3" />
                            </svg>
                        </span>
                    </div>
                    <p class="mt-2 font-mono text-2xl font-bold text-slate-900">
                        {{ activeReport.summary.totalClicks.toLocaleString('id-ID') }}
                    </p>
                    <p class="text-[11px] font-medium text-slate-400">
                        {{ activeReport.summary.activeLinks.toLocaleString('id-ID') }} link aktif
                    </p>
                </div>
            </div>

            <!-- Live Traffic Trends Chart (SVG) -->
            <div class="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-2xs sm:p-5">
                <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
                    <div>
                        <h3 class="text-xs font-bold uppercase tracking-wide text-slate-600">
                            Tren Traffic
                        </h3>
                        <p class="text-[11px] text-slate-400">
                            Interval per {{ activeReport.range.bucket === 'hour' ? 'jam' : 'hari' }} (UTC)
                        </p>
                    </div>
                    <div v-if="hoveredPoint" class="rounded-xl bg-slate-900 px-3 py-1 text-[11px] text-white shadow-sm">
                        {{ formatBucketLabel(hoveredPoint.pt.bucket) }}:
                        <strong>{{ hoveredPoint.pt.clicks }}</strong> klik ·
                        {{ hoveredPoint.pt.uniqueVisitors }} unik
                    </div>
                </div>

                <p v-if="trends.length === 0" class="py-10 text-center text-xs text-slate-400">
                    Belum ada klik pada rentang waktu ini.
                </p>

                <div v-else class="w-full overflow-x-auto">
                    <svg
                        :viewBox="`0 0 ${chartWidth} ${chartHeight}`"
                        class="h-48 w-full min-w-[420px]"
                        @mouseleave="hoveredIndex = null"
                    >
                        <defs>
                            <linearGradient id="trendGrad" x1="0" y1="0" x2="0" y2="1">
                                <stop offset="0%" stop-color="#5b4cf5" stop-opacity="0.28" />
                                <stop offset="100%" stop-color="#06b6d4" stop-opacity="0.02" />
                            </linearGradient>
                            <linearGradient id="trendStroke" x1="0" y1="0" x2="1" y2="0">
                                <stop offset="0%" stop-color="#5b4cf5" />
                                <stop offset="100%" stop-color="#06b6d4" />
                            </linearGradient>
                        </defs>

                        <!-- Grid lines -->
                        <line
                            v-for="n in 4"
                            :key="n"
                            :x1="chartPadX"
                            :x2="chartWidth - chartPadX"
                            :y1="chartPadY + ((chartHeight - chartPadY * 2) * (n - 1)) / 3"
                            :y2="chartPadY + ((chartHeight - chartPadY * 2) * (n - 1)) / 3"
                            stroke="#e2e8f0"
                            stroke-dasharray="4 4"
                        />

                        <path :d="areaPath" fill="url(#trendGrad)" />
                        <path
                            :d="linePath"
                            fill="none"
                            stroke="url(#trendStroke)"
                            stroke-width="2.75"
                            stroke-linecap="round"
                            stroke-linejoin="round"
                        />

                        <g v-for="p in chartPoints" :key="p.pt.bucket">
                            <circle
                                :cx="p.x"
                                :cy="p.y"
                                :r="hoveredIndex === p.idx ? 6 : 4"
                                fill="#ffffff"
                                stroke="#5b4cf5"
                                stroke-width="2.5"
                                class="cursor-pointer transition-all"
                                @mouseenter="hoveredIndex = p.idx"
                            />
                        </g>
                    </svg>
                    <div class="mt-1 flex justify-between px-4 text-[10px] text-slate-400">
                        <span>{{ formatBucketLabel(trends[0]?.bucket ?? '') }}</span>
                        <span v-if="trends.length > 1">
                            {{ formatBucketLabel(trends[trends.length - 1]?.bucket ?? '') }}
                        </span>
                    </div>
                </div>
            </div>

            <!-- Top Performing Links (Overview mode) -->
            <div
                v-if="!selectedLinkId && dashboard"
                class="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-2xs sm:p-5"
            >
                <h3 class="text-xs font-bold uppercase tracking-wide text-slate-600">
                    Top Performing Links
                </h3>
                <p v-if="dashboard.topLinks.length === 0" class="mt-4 text-xs text-slate-400">
                    Belum ada data performa link.
                </p>
                <div v-else class="mt-3 overflow-x-auto">
                    <table class="min-w-full divide-y divide-slate-200 text-left text-xs">
                        <thead class="text-[11px] font-medium text-slate-500">
                            <tr>
                                <th class="py-2 pr-3">Short Link</th>
                                <th class="py-2 pr-3">URL Tujuan</th>
                                <th class="py-2 pr-3 text-right">Klik</th>
                                <th class="py-2 pr-3 text-right">Unik</th>
                                <th class="py-2 text-right">Aksi</th>
                            </tr>
                        </thead>
                        <tbody class="divide-y divide-slate-100">
                            <tr v-for="item in dashboard.topLinks" :key="item.shortUrlId">
                                <td class="py-2.5 pr-3 font-mono font-semibold text-primary whitespace-nowrap">
                                    {{ item.domain ? `${item.domain}/s/${item.code}` : `/s/${item.code}` }}
                                </td>
                                <td class="max-w-xs truncate py-2.5 pr-3 text-slate-600">
                                    {{ item.originalUrl }}
                                </td>
                                <td class="py-2.5 pr-3 text-right font-mono font-semibold text-slate-900">
                                    {{ item.clicks.toLocaleString('id-ID') }}
                                </td>
                                <td class="py-2.5 pr-3 text-right font-mono text-slate-600">
                                    {{ item.uniqueVisitors.toLocaleString('id-ID') }}
                                </td>
                                <td class="py-2.5 text-right whitespace-nowrap">
                                    <button
                                        type="button"
                                        class="cursor-pointer font-medium text-primary hover:underline"
                                        @click="openLinkAnalytics(item.shortUrlId)"
                                    >
                                        Detail
                                    </button>
                                </td>
                            </tr>
                        </tbody>
                    </table>
                </div>
            </div>

            <!-- Visitor Analytics -->
            <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
                <AnalyticsBreakdownCard title="Tipe Perangkat" :items="activeReport.devices" bar-class="bg-gradient-to-r from-[#5b4cf5] to-[#7c3aed]" />
                <AnalyticsBreakdownCard title="Browser" :items="activeReport.browsers" bar-class="bg-gradient-to-r from-cyan-500 to-sky-500" />
                <AnalyticsBreakdownCard title="Sistem Operasi" :items="activeReport.os" bar-class="bg-gradient-to-r from-emerald-500 to-teal-500" />
                <AnalyticsBreakdownCard title="Lokasi Geografis (Negara)" :items="activeReport.countries" bar-class="bg-gradient-to-r from-amber-400 to-orange-500" />
            </div>

            <!-- Traffic & Referrer Analytics -->
            <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
                <AnalyticsBreakdownCard title="Traffic Sources" :items="activeReport.trafficSources" bar-class="bg-gradient-to-r from-violet-500 to-fuchsia-500" />
                <AnalyticsBreakdownCard title="Top Referrers" :items="activeReport.referrers" bar-class="bg-gradient-to-r from-cyan-500 to-blue-500" />
            </div>

            <!-- UTM Breakdown -->
            <div class="grid grid-cols-1 gap-4 md:grid-cols-3">
                <AnalyticsBreakdownCard title="UTM Campaigns" :items="activeReport.utmCampaigns" bar-class="bg-gradient-to-r from-rose-500 to-pink-500" empty-text="Belum ada parameter utm_campaign." />
                <AnalyticsBreakdownCard title="UTM Sources" :items="activeReport.utmSources" bar-class="bg-gradient-to-r from-teal-500 to-emerald-500" empty-text="Belum ada parameter utm_source." />
                <AnalyticsBreakdownCard title="UTM Mediums" :items="activeReport.utmMediums" bar-class="bg-gradient-to-r from-indigo-500 to-cyan-500" empty-text="Belum ada parameter utm_medium." />
            </div>

            <!-- Live Activity Feed -->
            <div class="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-2xs sm:p-5">
                <div class="mb-3 flex items-center justify-between gap-2">
                    <h3 class="text-xs font-bold uppercase tracking-wide text-slate-600">
                        Live Activity Feed
                    </h3>
                    <span class="text-[11px] text-slate-400">
                        {{ activeReport.recentActivity.length }} aktivitas terbaru
                    </span>
                </div>

                <p v-if="activeReport.recentActivity.length === 0" class="py-6 text-center text-xs text-slate-400">
                    Belum ada aktivitas klik. Coba buka salah satu short link untuk melihat update real-time!
                </p>

                <ul v-else class="max-h-80 divide-y divide-slate-100 overflow-y-auto">
                    <li
                        v-for="evt in activeReport.recentActivity"
                        :key="evt.id"
                        class="flex flex-col gap-1.5 py-2.5 text-xs sm:flex-row sm:items-center sm:justify-between"
                    >
                        <div class="flex flex-wrap items-center gap-2">
                            <span class="font-mono font-semibold text-primary">/s/{{ evt.code }}</span>
                            <span
                                v-if="evt.isBot"
                                class="rounded-full border border-amber-200 bg-amber-50 px-1.5 py-0.5 text-[10px] font-semibold text-amber-800"
                            >
                                BOT{{ evt.botName ? `: ${evt.botName}` : '' }}
                            </span>
                            <span class="rounded-full bg-slate-100 px-2 py-0.5 text-[10px] font-medium text-slate-700">
                                {{ evt.country }}{{ evt.city && evt.city !== 'Unknown' ? ` · ${evt.city}` : '' }}
                            </span>
                            <span class="text-slate-600">
                                {{ evt.deviceType }} · {{ evt.browser }} · {{ evt.os }}
                            </span>
                            <span class="rounded-full bg-indigo-50 px-2 py-0.5 text-[10px] font-medium text-indigo-700">
                                {{ evt.trafficSource }}
                            </span>
                            <span
                                v-if="evt.utmCampaign"
                                class="rounded-full bg-rose-50 px-2 py-0.5 text-[10px] font-medium text-rose-700"
                            >
                                utm: {{ evt.utmCampaign }}
                            </span>
                        </div>
                        <span class="shrink-0 font-mono text-[11px] text-slate-400">
                            {{ formatTime(evt.clickedAt) }}
                        </span>
                    </li>
                </ul>
            </div>
        </template>
    </div>
</template>
