<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import {
    ApiError,
    deleteUserApi,
    getAccessOverviewApi,
    listUsersApi,
    updateUserRoleApi,
    type AccountRole,
    type RoleDefinition,
    type User,
    type UserSummary,
} from '../lib/api'
import RoleBadge from './RoleBadge.vue'

const props = defineProps<{
    currentUser: User
}>()

const emit = defineEmits<{
    'error': [message: string]
    'success': [message: string]
    'clear-status': []
}>()

const roles = ref<RoleDefinition[]>([])
const activePermissions = ref<string[]>([])
const loadingOverview = ref(false)

const users = ref<User[]>([])
const summary = ref<UserSummary>({ total: 0, admins: 0, users: 0 })
const loadingUsers = ref(false)
const searchQuery = ref('')
const roleFilter = ref<'' | AccountRole>('')

const updatingUserId = ref<string | null>(null)
const confirmDeleteId = ref<string | null>(null)
const deletingUserId = ref<string | null>(null)

const isAdmin = computed(() => props.currentUser.role === 'admin')

const permissionLabels: Record<string, string> = {
    'public:read': 'Melihat halaman & informasi publik',
    'auth:access': 'Login dan registrasi akun baru',
    'profile:read': 'Melihat detail profil pribadi',
    'profile:write': 'Mengedit profil, ganti password, & hapus akun sendiri',
    'admin:users:read': 'Melihat daftar & ringkasan semua pengguna',
    'admin:users:manage': 'Mengubah role & menghapus akun pengguna lain',
}

function labelPermission(key: string): string {
    return permissionLabels[key] ?? key
}

function formatDate(value: string): string {
    const date = new Date(value)
    if (Number.isNaN(date.getTime())) return '-'
    return new Intl.DateTimeFormat('id-ID', {
        dateStyle: 'medium',
    }).format(date)
}

function extractErrorMessage(err: unknown, fallback: string): string {
    if (err instanceof ApiError) return err.message
    return fallback
}

async function loadOverview() {
    loadingOverview.value = true
    try {
        const res = await getAccessOverviewApi()
        roles.value = res.roles
        activePermissions.value = res.permissions
    } catch (err) {
        emit('error', extractErrorMessage(err, 'Gagal memuat informasi hak akses.'))
    } finally {
        loadingOverview.value = false
    }
}

async function loadUsers() {
    if (!isAdmin.value) return
    loadingUsers.value = true
    try {
        const res = await listUsersApi({
            search: searchQuery.value,
            role: roleFilter.value,
        })
        users.value = res.users
        summary.value = res.summary
    } catch (err) {
        emit('error', extractErrorMessage(err, 'Gagal memuat daftar pengguna.'))
    } finally {
        loadingUsers.value = false
    }
}

async function handleRoleChange(target: User, event: Event) {
    const select = event.target as HTMLSelectElement
    const nextRole = select.value as AccountRole
    if (nextRole === target.role) return

    emit('clear-status')
    updatingUserId.value = target.id
    try {
        const res = await updateUserRoleApi(target.id, nextRole)
        emit(
            'success',
            `${res.message} (@${res.user.username} → ${res.user.role === 'admin' ? 'Administrator' : 'User'})`,
        )
        await loadUsers()
    } catch (err) {
        select.value = target.role
        emit('error', extractErrorMessage(err, 'Gagal mengubah role pengguna.'))
    } finally {
        updatingUserId.value = null
    }
}

async function handleDeleteUser(target: User) {
    emit('clear-status')
    deletingUserId.value = target.id
    try {
        const res = await deleteUserApi(target.id)
        confirmDeleteId.value = null
        emit('success', `${res.message} (@${target.username})`)
        await loadUsers()
    } catch (err) {
        emit('error', extractErrorMessage(err, 'Gagal menghapus akun pengguna.'))
    } finally {
        deletingUserId.value = null
    }
}

let searchTimer: ReturnType<typeof setTimeout> | null = null
watch(searchQuery, () => {
    if (!isAdmin.value) return
    if (searchTimer) clearTimeout(searchTimer)
    searchTimer = setTimeout(() => {
        void loadUsers()
    }, 250)
})

watch(roleFilter, () => {
    if (!isAdmin.value) return
    void loadUsers()
})

watch(
    () => props.currentUser.role,
    (next) => {
        void loadOverview()
        if (next === 'admin') {
            void loadUsers()
        } else {
            users.value = []
        }
    },
)

onMounted(() => {
    void loadOverview()
    if (isAdmin.value) {
        void loadUsers()
    }
})
</script>

<template>
    <div class="space-y-6">
        <!-- Ringkasan Akses Saat Ini -->
        <section class="rounded-xl border border-slate-200 bg-slate-50/70 p-4 sm:p-5">
            <div class="flex flex-wrap items-center justify-between gap-2">
                <div>
                    <h2 class="text-sm font-semibold text-slate-900">
                        Level Akses Akun Anda
                    </h2>
                    <p class="mt-0.5 text-xs text-slate-500">
                        Hak akses ditentukan oleh role akun Anda di server.
                    </p>
                </div>
                <RoleBadge :role="currentUser.role" />
            </div>

            <div v-if="loadingOverview" class="mt-3 text-xs text-slate-500">
                Memuat hak akses...
            </div>
            <ul
                v-else-if="activePermissions.length > 0"
                class="mt-3 grid grid-cols-1 gap-2 sm:grid-cols-2"
            >
                <li
                    v-for="perm in activePermissions"
                    :key="perm"
                    class="flex items-start gap-2 text-xs text-slate-700"
                >
                    <span
                        class="mt-1 inline-block h-1.5 w-1.5 shrink-0 rounded-full bg-emerald-500"
                        aria-hidden="true"
                    />
                    <span>{{ labelPermission(perm) }}</span>
                </li>
            </ul>
        </section>

        <!-- Panel Manajemen Pengguna (Khusus Administrator) -->
        <section v-if="isAdmin" class="space-y-4">
            <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
                <div>
                    <h2 class="text-base font-semibold text-slate-900">
                        Manajemen Pengguna & Role
                    </h2>
                    <p class="text-xs text-slate-500">
                        Kelola akses User dan Administrator untuk seluruh akun terdaftar.
                    </p>
                </div>
                <button
                    type="button"
                    class="btn-secondary sm:w-auto"
                    :disabled="loadingUsers"
                    @click="loadUsers"
                >
                    {{ loadingUsers ? 'Memuat...' : 'Muat Ulang' }}
                </button>
            </div>

            <div class="grid grid-cols-3 gap-3">
                <div class="rounded-xl border border-slate-200 bg-surface p-3.5 text-center sm:text-left">
                    <p class="text-xs font-medium text-slate-500">Total Akun</p>
                    <p class="mt-1 text-xl font-semibold text-slate-900">{{ summary.total }}</p>
                </div>
                <div class="rounded-xl border border-amber-200 bg-amber-50/60 p-3.5 text-center sm:text-left">
                    <p class="text-xs font-medium text-amber-700">Administrator</p>
                    <p class="mt-1 text-xl font-semibold text-amber-900">{{ summary.admins }}</p>
                </div>
                <div class="rounded-xl border border-indigo-200 bg-indigo-50/60 p-3.5 text-center sm:text-left">
                    <p class="text-xs font-medium text-indigo-700">User</p>
                    <p class="mt-1 text-xl font-semibold text-indigo-900">{{ summary.users }}</p>
                </div>
            </div>

            <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
                <div class="sm:col-span-2">
                    <label for="admin-user-search" class="sr-only">Cari pengguna</label>
                    <input
                        id="admin-user-search"
                        v-model="searchQuery"
                        type="search"
                        placeholder="Cari nama, username, atau email..."
                        class="form-input"
                    />
                </div>
                <div>
                    <label for="admin-role-filter" class="sr-only">Filter role</label>
                    <select
                        id="admin-role-filter"
                        v-model="roleFilter"
                        class="form-input"
                    >
                        <option value="">Semua Role</option>
                        <option value="admin">Administrator</option>
                        <option value="user">User</option>
                    </select>
                </div>
            </div>

            <div class="overflow-x-auto rounded-xl border border-slate-200">
                <table class="min-w-full divide-y divide-slate-200 text-left text-sm">
                    <thead class="bg-slate-50 text-xs font-medium text-slate-500">
                        <tr>
                            <th scope="col" class="px-4 py-3">Pengguna</th>
                            <th scope="col" class="px-4 py-3">Role</th>
                            <th scope="col" class="px-4 py-3">Bergabung</th>
                            <th scope="col" class="px-4 py-3 text-right">Aksi</th>
                        </tr>
                    </thead>
                    <tbody class="divide-y divide-slate-200 bg-surface">
                        <tr v-if="loadingUsers && users.length === 0">
                            <td colspan="4" class="px-4 py-6 text-center text-sm text-slate-500">
                                Memuat daftar pengguna...
                            </td>
                        </tr>
                        <tr v-else-if="users.length === 0">
                            <td colspan="4" class="px-4 py-6 text-center text-sm text-slate-500">
                                Tidak ada pengguna yang cocok dengan filter.
                            </td>
                        </tr>
                        <tr
                            v-for="item in users"
                            :key="item.id"
                            class="hover:bg-slate-50/70"
                        >
                            <td class="px-4 py-3">
                                <div class="font-medium text-slate-900">
                                    {{ item.firstName }} {{ item.lastName }}
                                    <span
                                        v-if="item.id === currentUser.id"
                                        class="ml-1.5 rounded bg-slate-100 px-1.5 py-0.5 text-[11px] font-medium text-slate-600"
                                    >
                                        Anda
                                    </span>
                                </div>
                                <div class="text-xs text-slate-500">
                                    @{{ item.username }} · {{ item.email }}
                                </div>
                            </td>
                            <td class="px-4 py-3">
                                <select
                                    :aria-label="`Ubah role untuk ${item.username}`"
                                    :value="item.role"
                                    :disabled="
                                        item.id === currentUser.id ||
                                        updatingUserId === item.id ||
                                        deletingUserId === item.id
                                    "
                                    class="rounded-lg border border-slate-300 bg-surface px-2.5 py-1.5 text-xs font-medium text-slate-800 focus:border-primary focus:ring-2 focus:ring-primary/20 focus:outline-none disabled:cursor-not-allowed disabled:bg-slate-100 disabled:text-slate-500"
                                    @change="handleRoleChange(item, $event)"
                                >
                                    <option value="user">User</option>
                                    <option value="admin">Administrator</option>
                                </select>
                            </td>
                            <td class="px-4 py-3 text-xs whitespace-nowrap text-slate-600">
                                {{ formatDate(item.createdAt) }}
                            </td>
                            <td class="px-4 py-3 text-right whitespace-nowrap">
                                <span
                                    v-if="item.id === currentUser.id"
                                    class="text-xs text-slate-400"
                                >
                                    Akun aktif
                                </span>
                                <div
                                    v-else-if="confirmDeleteId === item.id"
                                    class="inline-flex items-center gap-2"
                                >
                                    <button
                                        type="button"
                                        class="cursor-pointer rounded-md border border-slate-300 px-2 py-1 text-xs font-medium text-slate-700 hover:bg-slate-100"
                                        :disabled="deletingUserId === item.id"
                                        @click="confirmDeleteId = null"
                                    >
                                        Batal
                                    </button>
                                    <button
                                        type="button"
                                        class="cursor-pointer rounded-md bg-danger px-2 py-1 text-xs font-medium text-white hover:bg-red-700 disabled:opacity-60"
                                        :disabled="deletingUserId === item.id"
                                        @click="handleDeleteUser(item)"
                                    >
                                        {{ deletingUserId === item.id ? 'Menghapus...' : 'Ya, Hapus' }}
                                    </button>
                                </div>
                                <button
                                    v-else
                                    type="button"
                                    class="cursor-pointer text-xs font-medium text-danger hover:underline disabled:opacity-60"
                                    :disabled="updatingUserId === item.id"
                                    @click="confirmDeleteId = item.id"
                                >
                                    Hapus
                                </button>
                            </td>
                        </tr>
                    </tbody>
                </table>
            </div>
        </section>

        <!-- Matriks Perbandingan 3 Role -->
        <section v-if="roles.length > 0" class="space-y-3 border-t border-slate-200 pt-5">
            <div>
                <h2 class="text-sm font-semibold text-slate-900">
                    Matriks Access Management
                </h2>
                <p class="text-xs text-slate-500">
                    Perbandingan izin antara Guest, User, dan Administrator.
                </p>
            </div>

            <div class="grid grid-cols-1 gap-3 md:grid-cols-3">
                <article
                    v-for="item in roles"
                    :key="item.role"
                    class="rounded-xl border p-3.5"
                    :class="
                        item.role === currentUser.role
                            ? 'border-primary/40 bg-indigo-50/40'
                            : 'border-slate-200 bg-surface'
                    "
                >
                    <div class="flex items-center justify-between gap-2">
                        <RoleBadge :role="item.role" />
                        <span
                            v-if="item.role === currentUser.role"
                            class="text-[11px] font-medium text-primary"
                        >
                            Role Anda
                        </span>
                    </div>
                    <p class="mt-2 text-xs leading-relaxed text-slate-600">
                        {{ item.description }}
                    </p>
                    <ul class="mt-2.5 space-y-1 border-t border-slate-200/80 pt-2.5">
                        <li
                            v-for="perm in item.permissions"
                            :key="perm"
                            class="text-[11px] text-slate-700"
                        >
                            • {{ labelPermission(perm) }}
                        </li>
                    </ul>
                </article>
            </div>
        </section>
    </div>
</template>
