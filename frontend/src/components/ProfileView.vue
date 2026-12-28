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
import LinkManagementPanel from './LinkManagementPanel.vue'
import UrlShortenerPanel from './UrlShortenerPanel.vue'

type ProfileTab = 'shortener' | 'links' | 'profile' | 'password' | 'access' | 'account'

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
</script>

<template>
    <div class="hero-canvas flex flex-col">
        <header class="sticky top-0 z-20 border-b border-slate-200/70 bg-white/75 backdrop-blur-md">
            <div class="mx-auto flex h-16 max-w-5xl items-center justify-between gap-4 px-4 sm:px-6">
                <button
                    type="button"
                    class="flex cursor-pointer items-center gap-2.5"
                    @click="switchTab('shortener')"
                >
                    <span class="flex h-9 w-9 items-center justify-center rounded-xl bg-primary text-white shadow-sm shadow-primary/30">
                        <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                            <path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71" />
                            <path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71" />
                        </svg>
                    </span>
                    <span class="text-lg font-bold tracking-tight text-slate-900">Ringkas</span>
                </button>

                <div class="flex items-center gap-3">
                    <button
                        type="button"
                        class="hidden cursor-pointer items-center gap-2 rounded-full border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 transition hover:bg-slate-50 sm:flex"
                        @click="switchTab('profile')"
                    >
                        <span class="flex h-6 w-6 items-center justify-center rounded-full bg-primary/10 text-[11px] font-bold text-primary">
                            {{ initials }}
                        </span>
                        <span class="max-w-32 truncate">{{ fullName }}</span>
                        <RoleBadge :role="user.role" />
                    </button>

                    <button
                        type="button"
                        class="cursor-pointer rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs font-semibold text-slate-700 transition hover:bg-slate-50 disabled:opacity-60"
                        :disabled="isAnyBusy"
                        @click="emit('logout')"
                    >
                        {{ loggingOut ? 'Keluar...' : 'Keluar' }}
                    </button>
                </div>
            </div>
        </header>

        <main class="mx-auto flex w-full flex-1 items-start justify-center px-4 py-8 sm:px-6 sm:py-10">
        <section
            class="card-elevated w-full p-5 sm:p-7"
            :class="
                activeTab === 'links'
                    ? 'max-w-6xl'
                    : activeTab === 'access' || activeTab === 'shortener'
                        ? 'max-w-4xl'
                        : 'max-w-xl'
            "
        >

            <div
                role="tablist"
                aria-label="Menu aplikasi"
                class="profile-tab-group"
            >
                <button
                    type="button"
                    role="tab"
                    :aria-selected="activeTab === 'shortener'"
                    class="tab-btn"
                    :class="
                        activeTab === 'shortener' ? 'tab-btn-active' : 'tab-btn-inactive'
                    "
                    @click="switchTab('shortener')"
                >
                    Shortener
                </button>
                <button
                    type="button"
                    role="tab"
                    :aria-selected="activeTab === 'links'"
                    class="tab-btn"
                    :class="
                        activeTab === 'links' ? 'tab-btn-active' : 'tab-btn-inactive'
                    "
                    @click="switchTab('links')"
                >
                    Links
                </button>
                <button
                    type="button"
                    role="tab"
                    :aria-selected="activeTab === 'profile'"
                    class="tab-btn"
                    :class="
                        activeTab === 'profile' ? 'tab-btn-active' : 'tab-btn-inactive'
                    "
                    @click="switchTab('profile')"
                >
                    Profil
                </button>
                <button
                    type="button"
                    role="tab"
                    :aria-selected="activeTab === 'password'"
                    class="tab-btn"
                    :class="
                        activeTab === 'password' ? 'tab-btn-active' : 'tab-btn-inactive'
                    "
                    @click="switchTab('password')"
                >
                    Password
                </button>
                <button
                    type="button"
                    role="tab"
                    :aria-selected="activeTab === 'access'"
                    class="tab-btn"
                    :class="
                        activeTab === 'access' ? 'tab-btn-active' : 'tab-btn-inactive'
                    "
                    @click="switchTab('access')"
                >
                    Akses
                </button>
                <button
                    type="button"
                    role="tab"
                    :aria-selected="activeTab === 'account'"
                    class="tab-btn"
                    :class="
                        activeTab === 'account' ? 'tab-btn-active' : 'tab-btn-inactive'
                    "
                    @click="switchTab('account')"
                >
                    Akun
                </button>
            </div>

            <div v-if="errorMessage" role="alert" class="alert alert-error">
                {{ errorMessage }}
            </div>

            <div v-if="successMessage" role="status" class="alert alert-success">
                {{ successMessage }}
            </div>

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
            />

            <!-- Tab: Profil (View & Update) -->
            <div v-else-if="activeTab === 'profile'">
                <div v-if="!isEditing" class="space-y-5">
                    <dl class="grid grid-cols-1 gap-4 sm:grid-cols-2">
                        <div class="rounded-xl border border-slate-200 bg-slate-50/70 p-3.5">
                            <dt class="text-xs font-medium text-slate-500">Nama Depan</dt>
                            <dd class="mt-1 text-sm font-medium text-slate-900">
                                {{ user.firstName }}
                            </dd>
                        </div>
                        <div class="rounded-xl border border-slate-200 bg-slate-50/70 p-3.5">
                            <dt class="text-xs font-medium text-slate-500">Nama Belakang</dt>
                            <dd class="mt-1 text-sm font-medium text-slate-900">
                                {{ user.lastName }}
                            </dd>
                        </div>
                        <div class="rounded-xl border border-slate-200 bg-slate-50/70 p-3.5">
                            <dt class="text-xs font-medium text-slate-500">Username</dt>
                            <dd class="mt-1 text-sm font-medium text-slate-900">
                                @{{ user.username }}
                            </dd>
                        </div>
                        <div class="rounded-xl border border-slate-200 bg-slate-50/70 p-3.5">
                            <dt class="text-xs font-medium text-slate-500">Email</dt>
                            <dd class="mt-1 break-all text-sm font-medium text-slate-900">
                                {{ user.email }}
                            </dd>
                        </div>
                        <div class="rounded-xl border border-slate-200 bg-slate-50/70 p-3.5">
                            <dt class="text-xs font-medium text-slate-500">Bergabung Sejak</dt>
                            <dd class="mt-1 text-sm text-slate-700">
                                {{ formatDate(user.createdAt) }}
                            </dd>
                        </div>
                        <div class="rounded-xl border border-slate-200 bg-slate-50/70 p-3.5">
                            <dt class="text-xs font-medium text-slate-500">Terakhir Diperbarui</dt>
                            <dd class="mt-1 text-sm text-slate-700">
                                {{ formatDate(user.updatedAt) }}
                            </dd>
                        </div>
                    </dl>

                    <div class="flex flex-col-reverse gap-3 sm:flex-row sm:justify-end">
                        <button
                            type="button"
                            class="btn-secondary sm:w-auto"
                            :disabled="isAnyBusy"
                            @click="handleRefreshProfile"
                        >
                            {{ loadingRefresh ? 'Memuat...' : 'Muat Ulang' }}
                        </button>
                        <button
                            type="button"
                            class="btn-primary sm:w-auto"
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
                            <label for="profile-first-name" class="form-label">
                                Nama Depan
                            </label>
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
                            <p v-if="fieldErrors.firstName" class="form-error-text">
                                {{ fieldErrors.firstName }}
                            </p>
                        </div>

                        <div>
                            <label for="profile-last-name" class="form-label">
                                Nama Belakang
                            </label>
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
                            <p v-if="fieldErrors.lastName" class="form-error-text">
                                {{ fieldErrors.lastName }}
                            </p>
                        </div>
                    </div>

                    <div>
                        <label for="profile-username" class="form-label">
                            Username
                        </label>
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
                        <p v-if="fieldErrors.username" class="form-error-text">
                            {{ fieldErrors.username }}
                        </p>
                    </div>

                    <div>
                        <label for="profile-email" class="form-label">
                            Email
                        </label>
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
                        <p v-if="fieldErrors.email" class="form-error-text">
                            {{ fieldErrors.email }}
                        </p>
                    </div>

                    <div class="flex flex-col-reverse gap-3 pt-2 sm:flex-row sm:justify-end">
                        <button
                            type="button"
                            class="btn-secondary sm:w-auto"
                            :disabled="loadingProfile"
                            @click="cancelEditing"
                        >
                            Batal
                        </button>
                        <button
                            type="submit"
                            class="btn-primary sm:w-auto"
                            :disabled="loadingProfile"
                        >
                            {{ loadingProfile ? 'Menyimpan...' : 'Simpan Perubahan' }}
                        </button>
                    </div>
                </form>
            </div>

            <!-- Tab: Password (Reset / Ganti Password) -->
            <form
                v-else-if="activeTab === 'password'"
                class="space-y-4"
                novalidate
                @submit.prevent="handleChangePassword"
            >
                <p class="text-sm text-slate-500">
                    Masukkan password saat ini untuk mengganti password akun Anda.
                </p>

                <div>
                    <label for="current-password" class="form-label">
                        Password Saat Ini
                    </label>
                    <PasswordInput
                        id="current-password"
                        v-model="passwordForm.currentPassword"
                        name="currentPassword"
                        autocomplete="current-password"
                        placeholder="Masukkan password saat ini"
                        :invalid="Boolean(fieldErrors.currentPassword)"
                    />
                    <p v-if="fieldErrors.currentPassword" class="form-error-text">
                        {{ fieldErrors.currentPassword }}
                    </p>
                </div>

                <div>
                    <label for="new-password" class="form-label">
                        Password Baru
                    </label>
                    <PasswordInput
                        id="new-password"
                        v-model="passwordForm.newPassword"
                        name="newPassword"
                        autocomplete="new-password"
                        placeholder="Minimal 8 karakter"
                        :minlength="8"
                        :invalid="Boolean(fieldErrors.newPassword)"
                    />
                    <p v-if="fieldErrors.newPassword" class="form-error-text">
                        {{ fieldErrors.newPassword }}
                    </p>
                </div>

                <div>
                    <label for="confirm-new-password" class="form-label">
                        Konfirmasi Password Baru
                    </label>
                    <PasswordInput
                        id="confirm-new-password"
                        v-model="passwordForm.confirmed"
                        name="confirmed"
                        autocomplete="new-password"
                        placeholder="Ulangi password baru"
                        :minlength="8"
                        :invalid="passwordMismatch || Boolean(fieldErrors.confirmed)"
                    />
                    <p
                        v-if="fieldErrors.confirmed || passwordMismatch"
                        class="form-error-text"
                    >
                        {{ fieldErrors.confirmed || 'Konfirmasi password tidak sama.' }}
                    </p>
                </div>

                <div class="pt-2">
                    <button
                        type="submit"
                        class="btn-primary"
                        :disabled="loadingPassword"
                    >
                        {{ loadingPassword ? 'Memperbarui...' : 'Perbarui Password' }}
                    </button>
                </div>
            </form>

            <!-- Tab: Akses (Access Management) -->
            <AccessManagementPanel
                v-else-if="activeTab === 'access'"
                :current-user="user"
                @error="errorMessage = $event"
                @success="successMessage = $event"
                @clear-status="clearStatus"
            />

            <!-- Tab: Akun (Delete Account) -->
            <div v-else class="space-y-4">
                <div class="rounded-xl border border-red-200 bg-red-50/70 p-4 sm:p-5">
                    <h2 class="text-base font-semibold text-red-900">Hapus Akun</h2>
                    <p class="mt-1 text-sm text-red-700">
                        Menghapus akun bersifat permanen. Semua data profil Anda akan dihapus dan
                        tidak dapat dikembalikan.
                    </p>

                    <div v-if="!showDeleteConfirm" class="mt-4">
                        <button
                            type="button"
                            class="btn-danger sm:w-auto"
                            :disabled="isAnyBusy"
                            @click="openDeleteConfirm"
                        >
                            Hapus Akun
                        </button>
                    </div>

                    <form
                        v-else
                        class="mt-4 space-y-4 border-t border-red-200 pt-4"
                        novalidate
                        @submit.prevent="handleDeleteAccount"
                    >
                        <div>
                            <label for="delete-password" class="form-label text-red-900">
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
                            <p v-if="fieldErrors.password" class="form-error-text">
                                {{ fieldErrors.password }}
                            </p>
                        </div>

                        <label class="flex cursor-pointer items-start gap-2.5 text-sm text-red-800">
                            <input
                                v-model="deleteAcknowledged"
                                type="checkbox"
                                class="mt-0.5 h-4 w-4 rounded border-red-300 text-danger focus:ring-danger/30"
                            />
                            <span>
                                Saya memahami bahwa akun <strong>@{{ user.username }}</strong> akan
                                dihapus permanen.
                            </span>
                        </label>

                        <div class="flex flex-col-reverse gap-3 sm:flex-row sm:justify-end">
                            <button
                                type="button"
                                class="btn-secondary sm:w-auto"
                                :disabled="loadingDelete"
                                @click="cancelDeleteConfirm"
                            >
                                Batal
                            </button>
                            <button
                                type="submit"
                                class="btn-danger sm:w-auto"
                                :disabled="loadingDelete"
                            >
                                {{ loadingDelete ? 'Menghapus...' : 'Konfirmasi Hapus Akun' }}
                            </button>
                        </div>
                    </form>
                </div>
            </div>
        </section>
        </main>
    </div>
</template>
