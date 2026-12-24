<script setup lang="ts">
import { onMounted, ref } from 'vue'
import AuthForm, {
    type LoginPayload,
    type RegisterPayload,
} from './components/AuthForm.vue'
import ProfileView from './components/ProfileView.vue'
import {
    ApiError,
    loginApi,
    logoutApi,
    meApi,
    registerApi,
    type User,
} from './lib/api'

const currentUser = ref<User | null>(null)
const checkingSession = ref(true)
const loading = ref(false)
const serverError = ref('')
const serverSuccess = ref('')

function clearStatus() {
    serverError.value = ''
    serverSuccess.value = ''
}

onMounted(async () => {
    try {
        const res = await meApi()
        currentUser.value = res.user
    } catch {
        currentUser.value = null
    } finally {
        checkingSession.value = false
    }
})

async function onLogin(payload: LoginPayload) {
    clearStatus()
    loading.value = true
    try {
        const res = await loginApi(payload)
        currentUser.value = res.user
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
        clearStatus()
        loading.value = false
    }
}

function onProfileUpdated(user: User) {
    currentUser.value = user
}

function onAccountDeleted(message: string) {
    currentUser.value = null
    clearStatus()
    serverSuccess.value = message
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

    <AuthForm
        v-else
        :loading="loading"
        :server-error="serverError"
        :server-success="serverSuccess"
        @login="onLogin"
        @register="onRegister"
        @clear-status="clearStatus"
    />
</template>
