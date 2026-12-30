<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import {
    ApiError,
    createDomainApi,
    deleteDomainApi,
    listDomainsApi,
    verifyDomainApi,
    type CustomDomainItem,
    type User,
} from '../lib/api'

const props = defineProps<{
    currentUser: User
}>()

const emit = defineEmits<{
    error: [message: string]
    success: [message: string]
    'clear-status': []
}>()

const isAdmin = computed(() => props.currentUser.role === 'admin')

const domains = ref<CustomDomainItem[]>([])
const loading = ref(false)
const scope = ref<'' | 'all'>('')
const newDomain = ref('')
const creating = ref(false)
const verifyingId = ref<string | null>(null)
const deletingId = ref<string | null>(null)
const confirmDeleteId = ref<string | null>(null)
const copiedKey = ref<string | null>(null)
let copiedTimer: ReturnType<typeof setTimeout> | null = null

async function loadDomains() {
    loading.value = true
    try {
        const res = await listDomainsApi(isAdmin.value ? scope.value : '')
        domains.value = res.domains
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal memuat custom domain.')
    } finally {
        loading.value = false
    }
}

async function handleCreate() {
    emit('clear-status')
    const trimmed = newDomain.value.trim()
    if (!trimmed) {
        emit('error', 'Masukkan nama domain (contoh: go.example.com).')
        return
    }
    creating.value = true
    try {
        const res = await createDomainApi(trimmed)
        newDomain.value = ''
        emit('success', res.message)
        await loadDomains()
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal mendaftarkan domain.')
    } finally {
        creating.value = false
    }
}

async function handleVerify(item: CustomDomainItem) {
    emit('clear-status')
    verifyingId.value = item.id
    try {
        const res = await verifyDomainApi(item.id)
        const idx = domains.value.findIndex((d) => d.id === item.id)
        if (idx !== -1) {
            domains.value[idx] = res.domain
        }
        if (res.verified) {
            emit('success', res.message)
        } else {
            emit('error', res.message)
        }
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal memverifikasi domain.')
    } finally {
        verifyingId.value = null
    }
}

async function handleDelete(item: CustomDomainItem) {
    emit('clear-status')
    deletingId.value = item.id
    try {
        const res = await deleteDomainApi(item.id)
        confirmDeleteId.value = null
        emit('success', `${res.message} (${item.domain})`)
        await loadDomains()
    } catch (err) {
        emit('error', err instanceof ApiError ? err.message : 'Gagal menghapus domain.')
    } finally {
        deletingId.value = null
    }
}

async function copyText(text: string, key: string) {
    try {
        await navigator.clipboard.writeText(text)
        copiedKey.value = key
        if (copiedTimer) clearTimeout(copiedTimer)
        copiedTimer = setTimeout(() => {
            if (copiedKey.value === key) copiedKey.value = null
        }, 1600)
    } catch {
        emit('error', 'Gagal menyalin ke clipboard.')
    }
}

function setScope(next: '' | 'all') {
    if (scope.value === next) return
    scope.value = next
    void loadDomains()
}

function statusBadgeClass(status: CustomDomainItem['status']): string {
    switch (status) {
        case 'verified':
            return 'border-emerald-200 bg-emerald-50 text-emerald-800'
        case 'failed':
            return 'border-red-200 bg-red-50 text-red-700'
        default:
            return 'border-amber-200 bg-amber-50 text-amber-800'
    }
}

function statusLabel(status: CustomDomainItem['status']): string {
    switch (status) {
        case 'verified':
            return 'Terverifikasi'
        case 'failed':
            return 'Gagal'
        default:
            return 'Menunggu Verifikasi'
    }
}

onMounted(() => {
    void loadDomains()
})

onBeforeUnmount(() => {
    if (copiedTimer) clearTimeout(copiedTimer)
})
</script>

<template>
    <div class="space-y-5">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
            <div>
                <h2 class="text-base font-semibold text-slate-900">Custom Domain</h2>
                <p class="mt-0.5 text-xs text-slate-500">
                    Gunakan domain atau subdomain sendiri (mis. <code class="rounded bg-slate-100 px-1 py-0.5">go.tokokamu.com</code>) untuk branding short URL.
                </p>
            </div>
            <div class="flex items-center gap-2">
                <div
                    v-if="isAdmin"
                    class="inline-flex rounded-lg border border-slate-200 bg-slate-100 p-0.5 text-xs font-medium"
                >
                    <button
                        type="button"
                        class="cursor-pointer rounded-md px-3 py-1.5 transition"
                        :class="scope === '' ? 'bg-surface text-slate-900 shadow-xs' : 'text-slate-500 hover:text-slate-800'"
                        @click="setScope('')"
                    >
                        Milik Saya
                    </button>
                    <button
                        type="button"
                        class="cursor-pointer rounded-md px-3 py-1.5 transition"
                        :class="scope === 'all' ? 'bg-surface text-slate-900 shadow-xs' : 'text-slate-500 hover:text-slate-800'"
                        @click="setScope('all')"
                    >
                        Semua
                    </button>
                </div>
                <button
                    type="button"
                    class="btn-secondary w-auto px-3.5 py-2 text-xs"
                    :disabled="loading"
                    @click="loadDomains"
                >
                    {{ loading ? 'Memuat...' : 'Muat Ulang' }}
                </button>
            </div>
        </div>

        <!-- Register Domain Form -->
        <form
            class="flex flex-col gap-2 rounded-xl border border-slate-200 bg-slate-50/70 p-3.5 sm:flex-row sm:items-center"
            @submit.prevent="handleCreate"
        >
            <input
                v-model="newDomain"
                type="text"
                placeholder="go.example.com"
                class="form-input flex-1 bg-white font-mono text-xs"
            />
            <button
                type="submit"
                class="btn-primary w-auto shrink-0 px-4 py-2 text-xs"
                :disabled="creating"
            >
                {{ creating ? 'Mendaftarkan...' : '+ Tambah Domain' }}
            </button>
        </form>

        <!-- Domain List -->
        <div v-if="loading && domains.length === 0" class="py-10 text-center text-sm text-slate-500">
            Memuat daftar domain...
        </div>

        <div
            v-else-if="domains.length === 0"
            class="rounded-xl border border-dashed border-slate-300 bg-slate-50/50 py-10 text-center text-xs text-slate-500"
        >
            Belum ada custom domain yang terdaftar.
        </div>

        <div v-else class="space-y-3">
            <article
                v-for="item in domains"
                :key="item.id"
                class="space-y-3 rounded-xl border border-slate-200 bg-surface p-4"
            >
                <div class="flex flex-wrap items-start justify-between gap-3">
                    <div class="min-w-0 space-y-1">
                        <div class="flex flex-wrap items-center gap-2">
                            <p class="font-mono text-sm font-semibold text-slate-900">
                                {{ item.domain }}
                            </p>
                            <span
                                class="inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-semibold"
                                :class="statusBadgeClass(item.status)"
                            >
                                {{ statusLabel(item.status) }}
                            </span>
                        </div>
                        <p v-if="item.verifiedAt" class="text-[11px] text-emerald-700">
                            Diverifikasi pada {{ new Date(item.verifiedAt).toLocaleString('id-ID', { dateStyle: 'medium', timeStyle: 'short' }) }}
                        </p>
                        <p v-else-if="item.lastError" class="text-[11px] text-red-700">
                            {{ item.lastError }}
                        </p>
                    </div>

                    <div class="flex items-center gap-2">
                        <button
                            v-if="item.status !== 'verified'"
                            type="button"
                            class="btn-primary w-auto px-3 py-1.5 text-xs"
                            :disabled="verifyingId === item.id"
                            @click="handleVerify(item)"
                        >
                            {{ verifyingId === item.id ? 'Mengecek DNS...' : 'Verifikasi DNS' }}
                        </button>

                        <template v-if="confirmDeleteId === item.id">
                            <button
                                type="button"
                                class="cursor-pointer rounded-md border border-slate-300 px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100"
                                :disabled="deletingId === item.id"
                                @click="confirmDeleteId = null"
                            >
                                Batal
                            </button>
                            <button
                                type="button"
                                class="cursor-pointer rounded-md bg-danger px-2.5 py-1.5 text-xs font-medium text-white hover:bg-red-700 disabled:opacity-60"
                                :disabled="deletingId === item.id"
                                @click="handleDelete(item)"
                            >
                                {{ deletingId === item.id ? 'Menghapus...' : 'Ya, Hapus' }}
                            </button>
                        </template>
                        <button
                            v-else
                            type="button"
                            class="cursor-pointer rounded-lg border border-red-200 px-2.5 py-1.5 text-xs font-medium text-danger hover:bg-red-50"
                            @click="confirmDeleteId = item.id"
                        >
                            Hapus
                        </button>
                    </div>
                </div>

                <!-- DNS TXT Instructions -->
                <div
                    v-if="item.status !== 'verified'"
                    class="space-y-2 rounded-lg border border-indigo-100 bg-indigo-50/40 p-3 text-xs"
                >
                    <p class="font-medium text-indigo-900">
                        Tambahkan record DNS <strong>TXT</strong> berikut pada provider domain Anda, lalu klik <strong>Verifikasi DNS</strong>:
                    </p>
                    <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
                        <div class="rounded-md border border-slate-200 bg-white p-2">
                            <div class="flex items-center justify-between gap-2">
                                <span class="text-[10px] font-semibold uppercase text-slate-400">Host / Name</span>
                                <button
                                    type="button"
                                    class="cursor-pointer text-[11px] font-medium text-primary hover:underline"
                                    @click="copyText(item.verificationHost, `${item.id}-host`)"
                                >
                                    {{ copiedKey === `${item.id}-host` ? 'Tersalin' : 'Salin' }}
                                </button>
                            </div>
                            <p class="mt-0.5 break-all font-mono text-[11px] text-slate-800">
                                {{ item.verificationHost }}
                            </p>
                        </div>
                        <div class="rounded-md border border-slate-200 bg-white p-2">
                            <div class="flex items-center justify-between gap-2">
                                <span class="text-[10px] font-semibold uppercase text-slate-400">Value / Content</span>
                                <button
                                    type="button"
                                    class="cursor-pointer text-[11px] font-medium text-primary hover:underline"
                                    @click="copyText(item.verificationValue, `${item.id}-val`)"
                                >
                                    {{ copiedKey === `${item.id}-val` ? 'Tersalin' : 'Salin' }}
                                </button>
                            </div>
                            <p class="mt-0.5 break-all font-mono text-[11px] text-slate-800">
                                {{ item.verificationValue }}
                            </p>
                        </div>
                    </div>
                </div>
            </article>
        </div>
    </div>
</template>
