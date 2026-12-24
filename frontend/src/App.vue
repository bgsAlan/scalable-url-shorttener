<script setup lang="ts">
import { onMounted, ref } from 'vue'
import AuthForm, {
    type LoginPayload,
    type RegisterPayload,
} from './components/AuthForm.vue'
import GuestView from './components/GuestView.vue'
import ProfileView from './components/ProfileView.vue'
import {
    ApiError,
    getAccessOverviewApi,
    loginApi,
    logoutApi,
    registerApi,
    type RoleDefinition,
    type User,
} from './lib/api'

const currentUser = ref<User | null>(null)
const guestMode = ref(false)
const guestRoles = ref<RoleDefinition[]>([])
const guestPermissions = ref<string[]>([])
const checkingSession = ref(true)
const loading = ref(false)
const serverError = ref('')
const serverSuccess = ref('')

function clearStatus() {
    serverError.value = ''
    serverSuccess.value = ''
}

async function loadAccessOverview() {
    try {
        const res = await getAccessOverviewApi()
        guestRoles.value = res.roles
        guestPermissions.value = res.permissions
        if (res.authenticated && res.user) {
            currentUser.value = res.user
            guestMode.value = false
        } else {
            currentUser.value = null
        }
    } catch {
        currentUser.value = null
    } finally {
        checkingSession.value = false
    }
}

onMounted(() => {
    void loadAccessOverview()
})

async function onLogin(payload: LoginPayload) {
    clearStatus()
    loading.value = true
    try {
        const res = await loginApi(payload)
        currentUser.value = res.user
        guestMode.value = false
        serverSuccess.value = res.message
    } catch (err) {
        serverError.value =
            err instanceof ApiError
                ? err.message
                : 'Gagal terhubung ke server.'
    } finally {
        loading.value = false
    }
}

async function onRegister(payload: RegisterPayload) {
    clearStatus()
    loading.value = true
    try {
        const res = await registerApi(payload)
        currentUser.value = res.user
        guestMode.value = false
        serverSuccess.value = res.message
    } catch (err) {
        serverError.value =
            err instanceof ApiError
                ? err.message
                : 'Gagal terhubung ke server.'
    } finally {
        loading.value = false
    }
}

async function onLogout() {
    loading.value = true
    try {
        await logoutApi()
    } catch {
        // Tetap hapus sesi lokal agar pengguna bisa login ulang
    } finally {
        currentUser.value = null
        guestMode.value = false
        clearStatus()
        loading.value = false
        await loadAccessOverview()
    }
}

function onContinueGuest() {
    clearStatus()
    guestMode.value = true
    if (guestRoles.value.length === 0) {
        void loadAccessOverview()
    }
}

function onGoLoginFromGuest() {
    clearStatus()
    guestMode.value = false
}

function onProfileUpdated(user: User) {
    currentUser.value = user
}

function onAccountDeleted(message: string) {
    currentUser.value = null
    guestMode.value = false
    clearStatus()
    serverSuccess.value = message
    void loadAccessOverview()
}
</script>

<template>
    <main v-if="checkingSession" class="auth-page">
        <p class="text-sm text-slate-500">Memeriksa sesi...</p>
    </main>

    <ProfileView
        v-else-if="currentUser"
        :user="currentUser"
        :logging-out="loading"
        @updated="onProfileUpdated"
        @deleted="onAccountDeleted"
        @logout="onLogout"
    />

    <GuestView
        v-else-if="guestMode"
        :roles="guestRoles"
        :permissions="guestPermissions"
        @go-login="onGoLoginFromGuest"
    />

    <AuthForm
        v-else
        :loading="loading"
        :server-error="serverError"
        :server-success="serverSuccess"
        @login="onLogin"
        @register="onRegister"
        @clear-status="clearStatus"
        @continue-guest="onContinueGuest"
    />
</template>
