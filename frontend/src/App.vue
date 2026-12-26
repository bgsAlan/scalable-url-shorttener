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
    type User,
} from './lib/api'

type AuthScreen = null | 'login' | 'register'

const currentUser = ref<User | null>(null)
const authScreen = ref<AuthScreen>(null)
const checkingSession = ref(true)
const loading = ref(false)
const serverError = ref('')
const serverSuccess = ref('')

function clearStatus() {
    serverError.value = ''
    serverSuccess.value = ''
}

async function loadSession() {
    try {
        const res = await getAccessOverviewApi()
        if (res.authenticated && res.user) {
            currentUser.value = res.user
            authScreen.value = null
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
    void loadSession()
})

async function onLogin(payload: LoginPayload) {
    clearStatus()
    loading.value = true
    try {
        const res = await loginApi(payload)
        currentUser.value = res.user
        authScreen.value = null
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
        authScreen.value = null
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
        authScreen.value = null
        clearStatus()
        loading.value = false
        await loadSession()
    }
}

function openAuth(mode: 'login' | 'register') {
    clearStatus()
    authScreen.value = mode
}

function closeAuth() {
    clearStatus()
    authScreen.value = null
}

function onProfileUpdated(user: User) {
    currentUser.value = user
}

function onAccountDeleted(message: string) {
    currentUser.value = null
    authScreen.value = 'login'
    clearStatus()
    serverSuccess.value = message
    void loadSession()
}
</script>

<template>
    <main v-if="checkingSession" class="hero-canvas flex items-center justify-center px-4">
        <div class="flex items-center gap-2.5 text-sm text-slate-500">
            <span class="h-4 w-4 animate-spin rounded-full border-2 border-primary/30 border-t-primary" />
            <span>Memuat...</span>
        </div>
    </main>

    <ProfileView
        v-else-if="currentUser"
        :user="currentUser"
        :logging-out="loading"
        @updated="onProfileUpdated"
        @deleted="onAccountDeleted"
        @logout="onLogout"
    />

    <AuthForm
        v-else-if="authScreen"
        :initial-mode="authScreen"
        :loading="loading"
        :server-error="serverError"
        :server-success="serverSuccess"
        @login="onLogin"
        @register="onRegister"
        @clear-status="clearStatus"
        @continue-guest="closeAuth"
    />

    <GuestView
        v-else
        @go-login="openAuth('login')"
        @go-register="openAuth('register')"
    />
</template>
