<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import {
    ApiError,
    changePasswordApi,
    deleteAccountApi,
    getProfileApi,
    updateProfileApi,
    type User,
} from '../lib/api'
import PasswordInput from './PasswordInput.vue'
import RoleBadge from './RoleBadge.vue'
import AccessManagementPanel from './AccessManagementPanel.vue'
import AdminPanel from './AdminPanel.vue'
import AnalyticsPanel from './AnalyticsPanel.vue'
import DeveloperPanel from './DeveloperPanel.vue'
import DomainsPanel from './DomainsPanel.vue'
import LinkManagementPanel from './LinkManagementPanel.vue'
import UrlShortenerPanel from './UrlShortenerPanel.vue'

type ProfileTab =
    | 'shortener'
    | 'links'
    | 'analytics'
    | 'domains'
    | 'developer'
    | 'admin'
    | 'profile'
    | 'password'
    | 'access'
    | 'account'

interface NavItem {
    id: ProfileTab
    label: string
    description: string
    group: 'workspace' | 'settings'
    adminOnly?: boolean
    danger?: boolean
}

const NAV_ITEMS: NavItem[] = [
    {
        id: 'shortener',
        label: 'Shortener',
        description: 'Buat link pendek & QR',
        group: 'workspace',
    },
    {
        id: 'links',
        label: 'Links',
        description: 'Kelola semua tautan',
        group: 'workspace',
    },
    {
        id: 'analytics',
        label: 'Analytics',
        description: 'Statistik & live feed',
        group: 'workspace',
    },
    {
        id: 'domains',
        label: 'Domain',
        description: 'Custom domain sendiri',
        group: 'workspace',
    },
    {
        id: 'developer',
        label: 'Developer',
        description: 'API key, usage & webhook',
        group: 'workspace',
    },
    {
        id: 'admin',
        label: 'Admin',
        description: 'Moderasi, abuse & sistem',
        group: 'workspace',
        adminOnly: true,
    },
    {
        id: 'profile',
        label: 'Profil',
        description: 'Data diri & identitas',
        group: 'settings',
    },
    {
        id: 'password',
        label: 'Password',
        description: 'Keamanan kata sandi',
        group: 'settings',
    },
    {
        id: 'access',
        label: 'Akses',
        description: 'Peran & izin pengguna',
        group: 'settings',
    },
    {
        id: 'account',
        label: 'Akun',
        description: 'Hapus akun permanen',
        group: 'settings',
        danger: true,
    },
]

const visibleNav = computed(() =>
    NAV_ITEMS.filter((item) => !item.adminOnly || props.user.role === 'admin'),
)
const workspaceNav = computed(() => visibleNav.value.filter((item) => item.group === 'workspace'))
const settingsNav = computed(() => visibleNav.value.filter((item) => item.group === 'settings'))

const props = withDefaults(
    defineProps<{
        user: User
        loggingOut?: boolean
    }>(),
    {
        loggingOut: false,
    },
)

const emit = defineEmits<{
    updated: [user: User]
    deleted: [message: string]
    logout: []
}>()

const activeTab = ref<ProfileTab>('shortener')
const analyticsLinkId = ref<string | null>(null)
const isEditing = ref(false)
const showDeleteConfirm = ref(false)
const deleteAcknowledged = ref(false)

const loadingRefresh = ref(false)
const loadingProfile = ref(false)
const loadingPassword = ref(false)
const loadingDelete = ref(false)

const errorMessage = ref('')
const successMessage = ref('')
const fieldErrors = ref<Record<string, string>>({})

const profileForm = reactive({
    firstName: props.user.firstName,
    lastName: props.user.lastName,
    email: props.user.email,
    username: props.user.username,
})

const passwordForm = reactive({
    currentPassword: '',
    newPassword: '',
    confirmed: '',
})

const deleteForm = reactive({
    password: '',
})

watch(
    () => props.user,
    (next) => {
        if (!isEditing.value) {
            syncProfileForm(next)
        }
    },
)

const activeNavItem = computed(
    () => NAV_ITEMS.find((item) => item.id === activeTab.value) ?? NAV_ITEMS[0]!,
)

function syncProfileForm(user: User) {
    profileForm.firstName = user.firstName
    profileForm.lastName = user.lastName
    profileForm.email = user.email
    profileForm.username = user.username
}

function clearStatus() {
    errorMessage.value = ''
    successMessage.value = ''
    fieldErrors.value = {}
}

function switchTab(nextTab: ProfileTab) {
    activeTab.value = nextTab
    if (nextTab !== 'analytics') {
        analyticsLinkId.value = null
    }
    clearStatus()
    if (nextTab !== 'profile' && isEditing.value) {
        isEditing.value = false
        syncProfileForm(props.user)
    }
    if (nextTab !== 'account') {
        showDeleteConfirm.value = false
        deleteAcknowledged.value = false
        deleteForm.password = ''
    }
}

function openLinkAnalytics(linkId: string) {
    clearStatus()
    analyticsLinkId.value = linkId
    activeTab.value = 'analytics'
}

const initials = computed(() => {
    const first = props.user.firstName.trim().charAt(0)
    const last = props.user.lastName.trim().charAt(0)
    return `${first}${last}`.toUpperCase() || props.user.username.charAt(0).toUpperCase()
})

const fullName = computed(() => `${props.user.firstName} ${props.user.lastName}`.trim())

const passwordMismatch = computed(() => {
    if (!passwordForm.confirmed) return false
    return passwordForm.newPassword !== passwordForm.confirmed
})

const isAnyBusy = computed(
    () =>
        props.loggingOut ||
        loadingRefresh.value ||
        loadingProfile.value ||
        loadingPassword.value ||
        loadingDelete.value,
)

function formatDate(value: string): string {
    const date = new Date(value)
    if (Number.isNaN(date.getTime())) return '-'
    return new Intl.DateTimeFormat('id-ID', {
        dateStyle: 'long',
        timeStyle: 'short',
    }).format(date)
}

function handleApiError(err: unknown, fallback: string) {
    if (err instanceof ApiError) {
        errorMessage.value = err.message
        fieldErrors.value = err.fields ?? {}
        return
    }
    errorMessage.value = fallback
}

async function handleRefreshProfile() {
    clearStatus()
    loadingRefresh.value = true
    try {
        const res = await getProfileApi()
        emit('updated', res.user)
        syncProfileForm(res.user)
        successMessage.value = 'Data profil diperbarui.'
    } catch (err) {
        handleApiError(err, 'Gagal memuat ulang profil.')
    } finally {
        loadingRefresh.value = false
    }
}

function startEditing() {
    clearStatus()
    syncProfileForm(props.user)
    isEditing.value = true
}

function cancelEditing() {
    clearStatus()
    syncProfileForm(props.user)
    isEditing.value = false
}

async function handleUpdateProfile() {
    clearStatus()

    const firstName = profileForm.firstName.trim()
    const lastName = profileForm.lastName.trim()
    const email = profileForm.email.trim().toLowerCase()
    const username = profileForm.username.trim().toLowerCase()

    const errors: Record<string, string> = {}
    if (!firstName) {
        errors.firstName = 'Nama depan wajib diisi.'
    } else if (firstName.length > 100) {
        errors.firstName = 'Nama depan maksimal 100 karakter.'
    }

    if (!lastName) {
        errors.lastName = 'Nama belakang wajib diisi.'
    } else if (lastName.length > 100) {
        errors.lastName = 'Nama belakang maksimal 100 karakter.'
    }

    const emailPattern = /^[^\s@]+@[^\s@]+\.[^\s@]+$/
    if (!email) {
        errors.email = 'Email wajib diisi.'
    } else if (!emailPattern.test(email)) {
        errors.email = 'Format email tidak valid.'
    }

    const usernamePattern = /^[a-z0-9._-]{3,30}$/
    if (!username) {
        errors.username = 'Username wajib diisi.'
    } else if (!usernamePattern.test(username)) {
        errors.username =
            'Username harus 3-30 karakter (huruf kecil, angka, titik, underscore, atau strip).'
    }

    if (Object.keys(errors).length > 0) {
        fieldErrors.value = errors
        errorMessage.value =
            Object.keys(errors).length > 1
                ? 'Periksa kembali data profil Anda.'
                : Object.values(errors)[0] ?? 'Data profil tidak valid.'
        return
    }

    loadingProfile.value = true
    try {
        const res = await updateProfileApi({
            firstName,
            lastName,
            email,
            username,
        })
        emit('updated', res.user)
        syncProfileForm(res.user)
        isEditing.value = false
        successMessage.value = res.message || 'Profil berhasil diperbarui.'
    } catch (err) {
        handleApiError(err, 'Gagal memperbarui profil.')
    } finally {
        loadingProfile.value = false
    }
}

async function handleChangePassword() {
    clearStatus()

    const errors: Record<string, string> = {}
    if (!passwordForm.currentPassword) {
        errors.currentPassword = 'Password saat ini wajib diisi.'
    }

    if (!passwordForm.newPassword) {
        errors.newPassword = 'Password baru wajib diisi.'
    } else if (passwordForm.newPassword.length < 8) {
        errors.newPassword = 'Password baru minimal 8 karakter.'
    } else if (passwordForm.newPassword === passwordForm.currentPassword) {
        errors.newPassword = 'Password baru harus berbeda dari password saat ini.'
    }

    if (!passwordForm.confirmed) {
        errors.confirmed = 'Konfirmasi password baru wajib diisi.'
    } else if (passwordForm.newPassword !== passwordForm.confirmed) {
        errors.confirmed = 'Konfirmasi password tidak sama.'
    }

    if (Object.keys(errors).length > 0) {
        fieldErrors.value = errors
        errorMessage.value =
            Object.keys(errors).length > 1
                ? 'Periksa kembali input password Anda.'
                : Object.values(errors)[0] ?? 'Data password tidak valid.'
        return
    }

    loadingPassword.value = true
    try {
        const res = await changePasswordApi({
            currentPassword: passwordForm.currentPassword,
            newPassword: passwordForm.newPassword,
            confirmed: passwordForm.confirmed,
        })
        passwordForm.currentPassword = ''
        passwordForm.newPassword = ''
        passwordForm.confirmed = ''
        successMessage.value = res.message || 'Password berhasil diperbarui.'
    } catch (err) {
        handleApiError(err, 'Gagal memperbarui password.')
    } finally {
        loadingPassword.value = false
    }
}

function openDeleteConfirm() {
    clearStatus()
    showDeleteConfirm.value = true
}

function cancelDeleteConfirm() {
    clearStatus()
    showDeleteConfirm.value = false
    deleteAcknowledged.value = false
    deleteForm.password = ''
}

async function handleDeleteAccount() {
    clearStatus()

    const errors: Record<string, string> = {}
    if (!deleteForm.password) {
        errors.password = 'Password wajib diisi untuk menghapus akun.'
    }
    if (!deleteAcknowledged.value) {
        errorMessage.value = 'Centang konfirmasi penghapusan akun terlebih dahulu.'
    }

    if (Object.keys(errors).length > 0 || !deleteAcknowledged.value) {
        fieldErrors.value = errors
        if (!errorMessage.value && errors.password) {
            errorMessage.value = errors.password
        }
        return
    }

    loadingDelete.value = true
    try {
        const res = await deleteAccountApi({
            password: deleteForm.password,
        })
        emit('deleted', res.message || 'Akun berhasil dihapus.')
    } catch (err) {
        handleApiError(err, 'Gagal menghapus akun.')
    } finally {
        loadingDelete.value = false
    }
}

function navButtonClass(item: NavItem) {
    const active = activeTab.value === item.id
    if (item.danger) {
        return active
            ? 'nav-item nav-item-danger-active'
            : 'nav-item text-rose-600/80 hover:bg-rose-50/70 hover:text-rose-700'
    }
    return active ? 'nav-item nav-item-active' : 'nav-item nav-item-inactive'
}

function navIconClass(item: NavItem) {
    const active = activeTab.value === item.id
    if (item.danger) {
        return active
            ? 'nav-icon-box nav-icon-danger-active'
            : 'nav-icon-box nav-icon-danger-inactive'
    }
    return active
        ? 'nav-icon-box nav-icon-active'
        : 'nav-icon-box nav-icon-inactive'
}
</script>

<template>
    <div class="hero-canvas flex flex-col">
        <!-- Sticky Glass Header (always aligned with workspace max-w-7xl) -->
        <header class="glass-header">
            <div class="mx-auto flex h-16 max-w-7xl items-center justify-between gap-4 px-4 sm:px-6 lg:px-8">
                <div class="flex min-w-0 items-center gap-3">
                    <button
                        type="button"
                        class="flex cursor-pointer items-center gap-2.5"
                        @click="switchTab('shortener')"
                    >
                        <span class="brand-mark flex h-9 w-9 shrink-0 items-center justify-center rounded-xl text-white">
                            <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                <path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71" />
                                <path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71" />
                            </svg>
                        </span>
                        <span class="text-lg font-extrabold tracking-tight text-slate-900">Ringkas</span>
                    </button>

                    <span class="hidden text-slate-300 sm:inline">/</span>
                    <span class="hidden truncate rounded-full border border-slate-200/80 bg-white/80 px-2.5 py-0.5 text-xs font-semibold text-slate-600 sm:inline-flex">
                        {{ activeNavItem.label }}
                    </span>
                </div>

                <div class="flex items-center gap-2.5">
                    <button
                        v-if="activeTab !== 'shortener'"
                        type="button"
                        class="hidden cursor-pointer items-center gap-1.5 rounded-xl bg-gradient-to-r from-[#5b4cf5] to-[#0891b2] px-3.5 py-2 text-xs font-semibold text-white shadow-sm shadow-indigo-500/25 transition hover:shadow-md hover:shadow-indigo-500/30 md:inline-flex"
                        @click="switchTab('shortener')"
                    >
                        <svg class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                            <path d="M12 5v14" />
                            <path d="M5 12h14" />
                        </svg>
                        Buat Link
                    </button>

                    <button
                        type="button"
                        class="hidden cursor-pointer items-center gap-2 rounded-full border border-slate-200/90 bg-white/90 py-1 pl-1.5 pr-2.5 text-xs font-semibold text-slate-700 shadow-2xs transition hover:border-indigo-200 hover:bg-indigo-50/40 sm:flex"
                        @click="switchTab('profile')"
                    >
                        <span class="brand-mark flex h-7 w-7 items-center justify-center rounded-full text-[11px] font-bold text-white shadow-none">
                            {{ initials }}
                        </span>
                        <span class="max-w-32 truncate">{{ fullName }}</span>
                        <RoleBadge :role="user.role" />
                    </button>

                    <button
                        type="button"
                        class="inline-flex cursor-pointer items-center gap-1.5 rounded-xl border border-slate-200/90 bg-white/90 px-3 py-2 text-xs font-semibold text-slate-600 shadow-2xs transition hover:border-rose-200 hover:bg-rose-50 hover:text-rose-700 disabled:opacity-60"
                        :disabled="isAnyBusy"
                        @click="emit('logout')"
                    >
                        <svg class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                            <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
                            <polyline points="16 17 21 12 16 7" />
                            <line x1="21" y1="12" x2="9" y2="12" />
                        </svg>
                        <span>{{ loggingOut ? 'Keluar...' : 'Keluar' }}</span>
                    </button>
                </div>
            </div>
        </header>

        <!-- Fixed-Width Workspace Shell (consistent card size on every tab) -->
        <main class="mx-auto w-full max-w-7xl flex-1 px-4 py-6 sm:px-6 sm:py-8 lg:px-8">
            <!-- Mobile Scrollable Pill Navigation -->
            <nav
                role="tablist"
                aria-label="Menu aplikasi mobile"
                class="no-scrollbar mb-4 flex gap-2 overflow-x-auto pb-1 lg:hidden"
            >
                <button
                    v-for="item in visibleNav"
                    :key="item.id"
                    type="button"
                    role="tab"
                    :aria-selected="activeTab === item.id"
                    class="mobile-nav-pill"
                    :class="
                        activeTab === item.id
                            ? item.danger
                                ? 'border-transparent bg-rose-600 text-white shadow-md shadow-rose-500/25'
                                : 'mobile-nav-pill-active'
                            : item.danger
                              ? 'border-rose-200/80 bg-rose-50/70 text-rose-600 hover:bg-rose-100/70'
                              : 'mobile-nav-pill-inactive'
                    "
                    @click="switchTab(item.id)"
                >
                    <svg v-if="item.id === 'shortener'" class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71" />
                        <path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71" />
                    </svg>
                    <svg v-else-if="item.id === 'links'" class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <line x1="8" y1="6" x2="21" y2="6" />
                        <line x1="8" y1="12" x2="21" y2="12" />
                        <line x1="8" y1="18" x2="21" y2="18" />
                        <line x1="3" y1="6" x2="3.01" y2="6" />
                        <line x1="3" y1="12" x2="3.01" y2="12" />
                        <line x1="3" y1="18" x2="3.01" y2="18" />
                    </svg>
                    <svg v-else-if="item.id === 'analytics'" class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <path d="M3 3v18h18" />
                        <path d="m19 9-5 5-4-4-3 3" />
                    </svg>
                    <svg v-else-if="item.id === 'domains'" class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <circle cx="12" cy="12" r="10" />
                        <line x1="2" y1="12" x2="22" y2="12" />
                        <path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z" />
                    </svg>
                    <svg v-else-if="item.id === 'developer'" class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <polyline points="16 18 22 12 16 6" />
                        <polyline points="8 6 2 12 8 18" />
                    </svg>
                    <svg v-else-if="item.id === 'admin'" class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <path d="M12 2l7 4v6c0 5-3.5 9-7 10-3.5-1-7-5-7-10V6l7-4z" />
                        <path d="m9 12 2 2 4-4" />
                    </svg>
                    <svg v-else-if="item.id === 'profile'" class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <path d="M20 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2" />
                        <circle cx="12" cy="7" r="4" />
                    </svg>
                    <svg v-else-if="item.id === 'password'" class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <rect x="3" y="11" width="18" height="11" rx="2" ry="2" />
                        <path d="M7 11V7a5 5 0 0 1 10 0v4" />
                    </svg>
                    <svg v-else-if="item.id === 'access'" class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" />
                    </svg>
                    <svg v-else class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <polyline points="3 6 5 6 21 6" />
                        <path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6" />
                        <path d="M10 11v6" />
                        <path d="M14 11v6" />
                    </svg>
                    <span>{{ item.label }}</span>
                </button>
            </nav>

            <!-- Desktop 2-Column Layout: Fixed Sidebar + Uniform Main Card -->
            <div class="grid grid-cols-1 items-start gap-5 lg:grid-cols-[256px_minmax(0,1fr)] lg:gap-6">
                <!-- Sidebar Navigation -->
                <aside class="sidebar-card sticky top-22 hidden lg:block">
                    <!-- User Mini Profile Card -->
                    <div class="mb-3 overflow-hidden rounded-2xl bg-gradient-to-br from-[#5b4cf5] via-[#6d3cf5] to-[#0891b2] p-4 text-white shadow-md shadow-indigo-500/20">
                        <div class="flex items-center gap-3">
                            <span class="flex h-11 w-11 shrink-0 items-center justify-center rounded-2xl bg-white/20 text-sm font-bold text-white ring-1 ring-white/30 backdrop-blur-xs">
                                {{ initials }}
                            </span>
                            <div class="min-w-0">
                                <p class="truncate text-sm font-bold leading-tight">{{ fullName }}</p>
                                <p class="mt-0.5 truncate text-xs text-indigo-100">@{{ user.username }}</p>
                            </div>
                        </div>
                        <div class="mt-3 flex items-center justify-between border-t border-white/15 pt-2.5 text-[11px]">
                            <span class="text-indigo-100">Role akun</span>
                            <span class="rounded-full bg-white/20 px-2 py-0.5 font-bold uppercase tracking-wider text-white">
                                {{ user.role === 'admin' ? 'Admin' : 'Member' }}
                            </span>
                        </div>
                    </div>

                    <div role="tablist" aria-label="Menu aplikasi" aria-orientation="vertical" class="space-y-1">
                        <p class="nav-section-label">Workspace</p>
                        <button
                            v-for="item in workspaceNav"
                            :key="item.id"
                            type="button"
                            role="tab"
                            :aria-selected="activeTab === item.id"
                            class="group"
                            :class="navButtonClass(item)"
                            @click="switchTab(item.id)"
                        >
                            <span :class="navIconClass(item)">
                                <svg v-if="item.id === 'shortener'" class="h-4 w-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71" />
                                    <path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71" />
                                </svg>
                                <svg v-else-if="item.id === 'links'" class="h-4 w-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <line x1="8" y1="6" x2="21" y2="6" />
                                    <line x1="8" y1="12" x2="21" y2="12" />
                                    <line x1="8" y1="18" x2="21" y2="18" />
                                    <line x1="3" y1="6" x2="3.01" y2="6" />
                                    <line x1="3" y1="12" x2="3.01" y2="12" />
                                    <line x1="3" y1="18" x2="3.01" y2="18" />
                                </svg>
                                <svg v-else-if="item.id === 'analytics'" class="h-4 w-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <path d="M3 3v18h18" />
                                    <path d="m19 9-5 5-4-4-3 3" />
                                </svg>
                                <svg v-else-if="item.id === 'developer'" class="h-4 w-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <polyline points="16 18 22 12 16 6" />
                                    <polyline points="8 6 2 12 8 18" />
                                </svg>
                                <svg v-else-if="item.id === 'admin'" class="h-4 w-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <path d="M12 2l7 4v6c0 5-3.5 9-7 10-3.5-1-7-5-7-10V6l7-4z" />
                                    <path d="m9 12 2 2 4-4" />
                                </svg>
                                <svg v-else class="h-4 w-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <circle cx="12" cy="12" r="10" />
                                    <line x1="2" y1="12" x2="22" y2="12" />
                                    <path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z" />
                                </svg>
                            </span>
                            <span class="min-w-0 flex-1">
                                <span class="block text-[13px] font-semibold leading-tight">{{ item.label }}</span>
                                <span class="mt-0.5 block truncate text-[11px] font-normal text-slate-400">{{ item.description }}</span>
                            </span>
                        </button>

                        <div class="my-2 border-t border-slate-100" />
                        <p class="nav-section-label">Pengaturan</p>
                        <button
                            v-for="item in settingsNav"
                            :key="item.id"
                            type="button"
                            role="tab"
                            :aria-selected="activeTab === item.id"
                            class="group"
                            :class="navButtonClass(item)"
                            @click="switchTab(item.id)"
                        >
                            <span :class="navIconClass(item)">
                                <svg v-if="item.id === 'profile'" class="h-4 w-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <path d="M20 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2" />
                                    <circle cx="12" cy="7" r="4" />
                                </svg>
                                <svg v-else-if="item.id === 'password'" class="h-4 w-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <rect x="3" y="11" width="18" height="11" rx="2" ry="2" />
                                    <path d="M7 11V7a5 5 0 0 1 10 0v4" />
                                </svg>
                                <svg v-else-if="item.id === 'access'" class="h-4 w-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" />
                                </svg>
                                <svg v-else class="h-4 w-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <polyline points="3 6 5 6 21 6" />
                                    <path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6" />
                                    <path d="M10 11v6" />
                                    <path d="M14 11v6" />
                                </svg>
                            </span>
                            <span class="min-w-0 flex-1">
                                <span class="block text-[13px] font-semibold leading-tight">{{ item.label }}</span>
                                <span
                                    class="mt-0.5 block truncate text-[11px] font-normal"
                                    :class="item.danger ? 'text-rose-400' : 'text-slate-400'"
                                >
                                    {{ item.description }}
                                </span>
                            </span>
                        </button>
                    </div>
                </aside>

                <!-- Main Content Card (EXACT SAME width & min-height on EVERY tab!) -->
                <section class="card-elevated min-h-[640px] w-full min-w-0 overflow-hidden p-5 sm:p-7">
                    <!-- Uniform Panel Header Bar -->
                    <div class="mb-6 flex items-center justify-between gap-4 border-b border-slate-100 pb-4">
                        <div class="flex min-w-0 items-center gap-3.5">
                            <span
                                class="flex h-11 w-11 shrink-0 items-center justify-center rounded-2xl text-white shadow-md"
                                :class="
                                    activeNavItem.danger
                                        ? 'bg-gradient-to-br from-rose-500 to-rose-700 shadow-rose-500/25'
                                        : 'brand-mark shadow-indigo-500/25'
                                "
                            >
                                <svg v-if="activeTab === 'shortener'" class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71" />
                                    <path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71" />
                                </svg>
                                <svg v-else-if="activeTab === 'links'" class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <line x1="8" y1="6" x2="21" y2="6" />
                                    <line x1="8" y1="12" x2="21" y2="12" />
                                    <line x1="8" y1="18" x2="21" y2="18" />
                                    <line x1="3" y1="6" x2="3.01" y2="6" />
                                    <line x1="3" y1="12" x2="3.01" y2="12" />
                                    <line x1="3" y1="18" x2="3.01" y2="18" />
                                </svg>
                                <svg v-else-if="activeTab === 'analytics'" class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <path d="M3 3v18h18" />
                                    <path d="m19 9-5 5-4-4-3 3" />
                                </svg>
                                <svg v-else-if="activeTab === 'domains'" class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <circle cx="12" cy="12" r="10" />
                                    <line x1="2" y1="12" x2="22" y2="12" />
                                    <path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z" />
                                </svg>
                                <svg v-else-if="activeTab === 'developer'" class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <polyline points="16 18 22 12 16 6" />
                                    <polyline points="8 6 2 12 8 18" />
                                </svg>
                                <svg v-else-if="activeTab === 'admin'" class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <path d="M12 2l7 4v6c0 5-3.5 9-7 10-3.5-1-7-5-7-10V6l7-4z" />
                                    <path d="m9 12 2 2 4-4" />
                                </svg>
                                <svg v-else-if="activeTab === 'profile'" class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <path d="M20 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2" />
                                    <circle cx="12" cy="7" r="4" />
                                </svg>
                                <svg v-else-if="activeTab === 'password'" class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <rect x="3" y="11" width="18" height="11" rx="2" ry="2" />
                                    <path d="M7 11V7a5 5 0 0 1 10 0v4" />
                                </svg>
                                <svg v-else-if="activeTab === 'access'" class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" />
                                </svg>
                                <svg v-else class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                    <polyline points="3 6 5 6 21 6" />
                                    <path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6" />
                                    <path d="M10 11v6" />
                                    <path d="M14 11v6" />
                                </svg>
                            </span>
                            <div class="min-w-0">
                                <h1 class="truncate text-lg font-bold tracking-tight text-slate-900">
                                    {{ activeNavItem.label }}
                                </h1>
                                <p class="truncate text-xs text-slate-500">
                                    {{ activeNavItem.description }}
                                </p>
                            </div>
                        </div>

                        <span
                            class="hidden rounded-full border px-3 py-1 text-[11px] font-semibold sm:inline-flex"
                            :class="
                                activeNavItem.danger
                                    ? 'border-rose-200 bg-rose-50 text-rose-700'
                                    : 'border-indigo-100 bg-indigo-50/70 text-indigo-700'
                            "
                        >
                            {{ activeNavItem.group === 'workspace' ? 'Workspace' : 'Pengaturan' }}
                        </span>
                    </div>

                    <div v-if="errorMessage" role="alert" class="alert alert-error">
                        {{ errorMessage }}
                    </div>

                    <div v-if="successMessage" role="status" class="alert alert-success">
                        {{ successMessage }}
                    </div>

                    <Transition name="panel-fade" mode="out-in">
                        <div :key="activeTab">
                            <!-- Tab: Shortener -->
                            <UrlShortenerPanel
                                v-if="activeTab === 'shortener'"
                                :current-user="user"
                            />

                            <!-- Tab: View All Links -->
                            <LinkManagementPanel
                                v-else-if="activeTab === 'links'"
                                :current-user="user"
                                @error="(msg) => { clearStatus(); errorMessage = msg }"
                                @success="(msg) => { clearStatus(); successMessage = msg }"
                                @clear-status="clearStatus"
                                @go-shortener="switchTab('shortener')"
                                @open-analytics="openLinkAnalytics"
                            />

                            <!-- Tab: Analytics -->
                            <AnalyticsPanel
                                v-else-if="activeTab === 'analytics'"
                                :current-user="user"
                                :initial-link-id="analyticsLinkId"
                                @error="(msg) => { clearStatus(); errorMessage = msg }"
                                @clear-link="analyticsLinkId = null"
                            />

                            <!-- Tab: Custom Domains -->
                            <DomainsPanel
                                v-else-if="activeTab === 'domains'"
                                :current-user="user"
                                @error="(msg) => { clearStatus(); errorMessage = msg }"
                                @success="(msg) => { clearStatus(); successMessage = msg }"
                                @clear-status="clearStatus"
                            />

                            <!-- Tab: Developer API -->
                            <DeveloperPanel
                                v-else-if="activeTab === 'developer'"
                                :current-user="user"
                                @error="(msg) => { clearStatus(); errorMessage = msg }"
                                @success="(msg) => { clearStatus(); successMessage = msg }"
                                @clear-status="clearStatus"
                            />

                            <!-- Tab: Administration -->
                            <AdminPanel
                                v-else-if="activeTab === 'admin' && user.role === 'admin'"
                                :current-user="user"
                                @error="(msg) => { clearStatus(); errorMessage = msg }"
                                @success="(msg) => { clearStatus(); successMessage = msg }"
                                @clear-status="clearStatus"
                            />

                            <!-- Tab: Profil (Balanced 2-column layout inside fixed card) -->
                            <div v-else-if="activeTab === 'profile'" class="grid grid-cols-1 gap-6 lg:grid-cols-[280px_minmax(0,1fr)]">
                                <div class="rounded-2xl border border-indigo-100/80 bg-gradient-to-br from-indigo-50/80 via-white to-cyan-50/60 p-5 text-center">
                                    <div class="brand-mark mx-auto flex h-20 w-20 items-center justify-center rounded-3xl text-2xl font-extrabold text-white">
                                        {{ initials }}
                                    </div>
                                    <h2 class="mt-4 text-base font-bold text-slate-900">{{ fullName }}</h2>
                                    <p class="mt-0.5 text-xs font-medium text-slate-500">@{{ user.username }}</p>
                                    <div class="mt-3 flex justify-center">
                                        <RoleBadge :role="user.role" />
                                    </div>
                                    <div class="mt-5 space-y-2 border-t border-indigo-100/80 pt-4 text-left text-xs text-slate-600">
                                        <div>
                                            <p class="text-[10px] font-bold uppercase tracking-wider text-slate-400">Bergabung Sejak</p>
                                            <p class="mt-0.5 font-medium text-slate-800">{{ formatDate(user.createdAt) }}</p>
                                        </div>
                                        <div>
                                            <p class="text-[10px] font-bold uppercase tracking-wider text-slate-400">Terakhir Diperbarui</p>
                                            <p class="mt-0.5 font-medium text-slate-800">{{ formatDate(user.updatedAt) }}</p>
                                        </div>
                                    </div>
                                </div>

                                <div v-if="!isEditing" class="flex flex-col justify-between space-y-5">
                                    <dl class="grid grid-cols-1 gap-3.5 sm:grid-cols-2">
                                        <div class="rounded-2xl border border-slate-200/80 bg-slate-50/60 p-4">
                                            <dt class="text-[11px] font-semibold uppercase tracking-wide text-slate-400">Nama Depan</dt>
                                            <dd class="mt-1.5 text-sm font-semibold text-slate-900">{{ user.firstName }}</dd>
                                        </div>
                                        <div class="rounded-2xl border border-slate-200/80 bg-slate-50/60 p-4">
                                            <dt class="text-[11px] font-semibold uppercase tracking-wide text-slate-400">Nama Belakang</dt>
                                            <dd class="mt-1.5 text-sm font-semibold text-slate-900">{{ user.lastName }}</dd>
                                        </div>
                                        <div class="rounded-2xl border border-slate-200/80 bg-slate-50/60 p-4">
                                            <dt class="text-[11px] font-semibold uppercase tracking-wide text-slate-400">Username</dt>
                                            <dd class="mt-1.5 font-mono text-sm font-semibold text-indigo-700">@{{ user.username }}</dd>
                                        </div>
                                        <div class="rounded-2xl border border-slate-200/80 bg-slate-50/60 p-4">
                                            <dt class="text-[11px] font-semibold uppercase tracking-wide text-slate-400">Email</dt>
                                            <dd class="mt-1.5 break-all text-sm font-semibold text-slate-900">{{ user.email }}</dd>
                                        </div>
                                    </dl>

                                    <div class="flex flex-col-reverse gap-3 border-t border-slate-100 pt-4 sm:flex-row sm:justify-end">
                                        <button
                                            type="button"
                                            class="btn-secondary sm:w-auto sm:px-5"
                                            :disabled="isAnyBusy"
                                            @click="handleRefreshProfile"
                                        >
                                            {{ loadingRefresh ? 'Memuat...' : 'Muat Ulang' }}
                                        </button>
                                        <button
                                            type="button"
                                            class="btn-primary sm:w-auto sm:px-6"
                                            :disabled="isAnyBusy"
                                            @click="startEditing"
                                        >
                                            Edit Profil
                                        </button>
                                    </div>
                                </div>

                                <form v-else class="space-y-4" novalidate @submit.prevent="handleUpdateProfile">
                                    <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
                                        <div>
                                            <label for="profile-first-name" class="form-label">Nama Depan</label>
                                            <input
                                                id="profile-first-name"
                                                v-model="profileForm.firstName"
                                                type="text"
                                                name="firstName"
                                                autocomplete="given-name"
                                                required
                                                class="form-input"
                                                :class="{ 'form-input-error': Boolean(fieldErrors.firstName) }"
                                                :aria-invalid="Boolean(fieldErrors.firstName)"
                                            />
                                            <p v-if="fieldErrors.firstName" class="form-error-text">{{ fieldErrors.firstName }}</p>
                                        </div>

                                        <div>
                                            <label for="profile-last-name" class="form-label">Nama Belakang</label>
                                            <input
                                                id="profile-last-name"
                                                v-model="profileForm.lastName"
                                                type="text"
                                                name="lastName"
                                                autocomplete="family-name"
                                                required
                                                class="form-input"
                                                :class="{ 'form-input-error': Boolean(fieldErrors.lastName) }"
                                                :aria-invalid="Boolean(fieldErrors.lastName)"
                                            />
                                            <p v-if="fieldErrors.lastName" class="form-error-text">{{ fieldErrors.lastName }}</p>
                                        </div>
                                    </div>

                                    <div>
                                        <label for="profile-username" class="form-label">Username</label>
                                        <input
                                            id="profile-username"
                                            v-model="profileForm.username"
                                            type="text"
                                            name="username"
                                            autocomplete="username"
                                            required
                                            class="form-input"
                                            :class="{ 'form-input-error': Boolean(fieldErrors.username) }"
                                            :aria-invalid="Boolean(fieldErrors.username)"
                                        />
                                        <p v-if="fieldErrors.username" class="form-error-text">{{ fieldErrors.username }}</p>
                                    </div>

                                    <div>
                                        <label for="profile-email" class="form-label">Email</label>
                                        <input
                                            id="profile-email"
                                            v-model="profileForm.email"
                                            type="email"
                                            name="email"
                                            autocomplete="email"
                                            required
                                            class="form-input"
                                            :class="{ 'form-input-error': Boolean(fieldErrors.email) }"
                                            :aria-invalid="Boolean(fieldErrors.email)"
                                        />
                                        <p v-if="fieldErrors.email" class="form-error-text">{{ fieldErrors.email }}</p>
                                    </div>

                                    <div class="flex flex-col-reverse gap-3 border-t border-slate-100 pt-4 sm:flex-row sm:justify-end">
                                        <button
                                            type="button"
                                            class="btn-secondary sm:w-auto sm:px-5"
                                            :disabled="loadingProfile"
                                            @click="cancelEditing"
                                        >
                                            Batal
                                        </button>
                                        <button
                                            type="submit"
                                            class="btn-primary sm:w-auto sm:px-6"
                                            :disabled="loadingProfile"
                                        >
                                            {{ loadingProfile ? 'Menyimpan...' : 'Simpan Perubahan' }}
                                        </button>
                                    </div>
                                </form>
                            </div>

                            <!-- Tab: Password (Balanced 2-column layout inside fixed card) -->
                            <div v-else-if="activeTab === 'password'" class="grid grid-cols-1 gap-6 lg:grid-cols-[280px_minmax(0,1fr)]">
                                <div class="rounded-2xl border border-cyan-100 bg-gradient-to-br from-cyan-50/70 via-white to-indigo-50/70 p-5">
                                    <div class="flex h-11 w-11 items-center justify-center rounded-2xl bg-gradient-to-br from-cyan-500 to-indigo-600 text-white shadow-sm">
                                        <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                            <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" />
                                            <path d="m9 12 2 2 4-4" />
                                        </svg>
                                    </div>
                                    <h2 class="mt-4 text-sm font-bold text-slate-900">Tips Keamanan Password</h2>
                                    <ul class="mt-3 space-y-2.5 text-xs leading-relaxed text-slate-600">
                                        <li class="flex items-start gap-2">
                                            <span class="mt-1 h-1.5 w-1.5 shrink-0 rounded-full bg-cyan-500" />
                                            <span>Gunakan minimal 8 karakter dengan kombinasi huruf besar, kecil, angka, dan simbol.</span>
                                        </li>
                                        <li class="flex items-start gap-2">
                                            <span class="mt-1 h-1.5 w-1.5 shrink-0 rounded-full bg-indigo-500" />
                                            <span>Hindari memakai password yang sama dengan layanan lain.</span>
                                        </li>
                                        <li class="flex items-start gap-2">
                                            <span class="mt-1 h-1.5 w-1.5 shrink-0 rounded-full bg-violet-500" />
                                            <span>Perbarui kata sandi secara berkala untuk menjaga keamanan link Anda.</span>
                                        </li>
                                    </ul>
                                </div>

                                <form
                                    class="space-y-4 rounded-2xl border border-slate-200/80 bg-slate-50/40 p-5"
                                    novalidate
                                    @submit.prevent="handleChangePassword"
                                >
                                    <div>
                                        <label for="current-password" class="form-label">Password Saat Ini</label>
                                        <PasswordInput
                                            id="current-password"
                                            v-model="passwordForm.currentPassword"
                                            name="currentPassword"
                                            autocomplete="current-password"
                                            placeholder="Masukkan password saat ini"
                                            :invalid="Boolean(fieldErrors.currentPassword)"
                                        />
                                        <p v-if="fieldErrors.currentPassword" class="form-error-text">{{ fieldErrors.currentPassword }}</p>
                                    </div>

                                    <div>
                                        <label for="new-password" class="form-label">Password Baru</label>
                                        <PasswordInput
                                            id="new-password"
                                            v-model="passwordForm.newPassword"
                                            name="newPassword"
                                            autocomplete="new-password"
                                            placeholder="Minimal 8 karakter"
                                            :minlength="8"
                                            :invalid="Boolean(fieldErrors.newPassword)"
                                        />
                                        <p v-if="fieldErrors.newPassword" class="form-error-text">{{ fieldErrors.newPassword }}</p>
                                    </div>

                                    <div>
                                        <label for="confirm-new-password" class="form-label">Konfirmasi Password Baru</label>
                                        <PasswordInput
                                            id="confirm-new-password"
                                            v-model="passwordForm.confirmed"
                                            name="confirmed"
                                            autocomplete="new-password"
                                            placeholder="Ulangi password baru"
                                            :minlength="8"
                                            :invalid="passwordMismatch || Boolean(fieldErrors.confirmed)"
                                        />
                                        <p v-if="fieldErrors.confirmed || passwordMismatch" class="form-error-text">
                                            {{ fieldErrors.confirmed || 'Konfirmasi password tidak sama.' }}
                                        </p>
                                    </div>

                                    <div class="flex justify-end border-t border-slate-200/70 pt-4">
                                        <button
                                            type="submit"
                                            class="btn-primary sm:w-auto sm:px-6"
                                            :disabled="loadingPassword"
                                        >
                                            {{ loadingPassword ? 'Memperbarui...' : 'Perbarui Password' }}
                                        </button>
                                    </div>
                                </form>
                            </div>

                            <!-- Tab: Akses (Access Management) -->
                            <AccessManagementPanel
                                v-else-if="activeTab === 'access'"
                                :current-user="user"
                                @error="errorMessage = $event"
                                @success="successMessage = $event"
                                @clear-status="clearStatus"
                            />

                            <!-- Tab: Akun (Delete Account - Balanced 2-column layout) -->
                            <div v-else class="grid grid-cols-1 gap-6 lg:grid-cols-[280px_minmax(0,1fr)]">
                                <div class="rounded-2xl border border-rose-200/80 bg-gradient-to-br from-rose-50 via-white to-amber-50/40 p-5">
                                    <div class="flex h-11 w-11 items-center justify-center rounded-2xl bg-rose-600 text-white shadow-sm shadow-rose-500/25">
                                        <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                            <path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3Z" />
                                            <path d="M12 9v4" />
                                            <path d="M12 17h.01" />
                                        </svg>
                                    </div>
                                    <h2 class="mt-4 text-sm font-bold text-rose-900">Zona Berbahaya</h2>
                                    <p class="mt-2 text-xs leading-relaxed text-rose-700/90">
                                        Tindakan penghapusan akun bersifat permanen dan tidak dapat dibatalkan. Pastikan Anda sudah mengekspor data analitik penting sebelum melanjutkan.
                                    </p>
                                </div>

                                <div class="rounded-2xl border border-rose-200 bg-rose-50/50 p-5 sm:p-6">
                                    <h2 class="text-base font-bold text-rose-900">Hapus Akun Permanen</h2>
                                    <p class="mt-1 text-sm text-rose-700">
                                        Semua data profil untuk <strong>@{{ user.username }}</strong> akan dihapus secara permanen dari sistem.
                                    </p>

                                    <div v-if="!showDeleteConfirm" class="mt-5">
                                        <button
                                            type="button"
                                            class="btn-danger sm:w-auto sm:px-6"
                                            :disabled="isAnyBusy"
                                            @click="openDeleteConfirm"
                                        >
                                            Hapus Akun
                                        </button>
                                    </div>

                                    <form
                                        v-else
                                        class="mt-5 space-y-4 border-t border-rose-200 pt-5"
                                        novalidate
                                        @submit.prevent="handleDeleteAccount"
                                    >
                                        <div>
                                            <label for="delete-password" class="form-label text-rose-900">
                                                Konfirmasi Password
                                            </label>
                                            <PasswordInput
                                                id="delete-password"
                                                v-model="deleteForm.password"
                                                name="password"
                                                autocomplete="current-password"
                                                placeholder="Masukkan password Anda"
                                                :invalid="Boolean(fieldErrors.password)"
                                            />
                                            <p v-if="fieldErrors.password" class="form-error-text">{{ fieldErrors.password }}</p>
                                        </div>

                                        <label class="flex cursor-pointer items-start gap-2.5 text-sm text-rose-800">
                                            <input
                                                v-model="deleteAcknowledged"
                                                type="checkbox"
                                                class="mt-0.5 h-4 w-4 rounded border-rose-300 text-danger focus:ring-danger/30"
                                            />
                                            <span>
                                                Saya memahami bahwa akun <strong>@{{ user.username }}</strong> akan dihapus permanen.
                                            </span>
                                        </label>

                                        <div class="flex flex-col-reverse gap-3 sm:flex-row sm:justify-end">
                                            <button
                                                type="button"
                                                class="btn-secondary sm:w-auto sm:px-5"
                                                :disabled="loadingDelete"
                                                @click="cancelDeleteConfirm"
                                            >
                                                Batal
                                            </button>
                                            <button
                                                type="submit"
                                                class="btn-danger sm:w-auto sm:px-6"
                                                :disabled="loadingDelete"
                                            >
                                                {{ loadingDelete ? 'Menghapus...' : 'Konfirmasi Hapus Akun' }}
                                            </button>
                                        </div>
                                    </form>
                                </div>
                            </div>
                        </div>
                    </Transition>
                </section>
            </div>
        </main>
    </div>
</template>
