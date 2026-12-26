<script setup lang="ts">
import { computed, reactive, ref, watch } from "vue";
import PasswordInput from "./PasswordInput.vue";

export interface LoginPayload {
    identifier: string;
    password: string;
}

export interface RegisterPayload {
    firstName: string;
    lastName: string;
    email: string;
    username: string;
    password: string;
    confirmed: string;
}

type AuthMode = "login" | "register";

const props = withDefaults(
    defineProps<{
        initialMode?: AuthMode;
        loading?: boolean;
        serverError?: string;
        serverSuccess?: string;
    }>(),
    {
        initialMode: "login",
        loading: false,
        serverError: "",
        serverSuccess: "",
    },
);

const emit = defineEmits<{
    login: [payload: LoginPayload];
    register: [payload: RegisterPayload];
    "clear-status": [];
    "continue-guest": [];
}>();

const mode = ref<AuthMode>(props.initialMode);
watch(
    () => props.initialMode,
    (next) => {
        mode.value = next;
        errorMessage.value = "";
        successMessage.value = "";
    },
);
const errorMessage = ref("");
const successMessage = ref("");

const activeError = computed(() => errorMessage.value || props.serverError);
const activeSuccess = computed(
    () => successMessage.value || props.serverSuccess,
);

const loginForm = reactive<LoginPayload>({
    identifier: "",
    password: "",
});

const registerForm = reactive<RegisterPayload>({
    firstName: "",
    lastName: "",
    email: "",
    username: "",
    password: "",
    confirmed: "",
});

function switchMode(nextMode: AuthMode) {
    mode.value = nextMode;
    errorMessage.value = "";
    successMessage.value = "";
    emit("clear-status");
}

function handleLogin() {
    errorMessage.value = "";
    successMessage.value = "";
    emit("clear-status");

    const identifier = loginForm.identifier.trim();
    if (!identifier || !loginForm.password) {
        errorMessage.value = "Username/email dan password wajib diisi.";
        return;
    }

    emit("login", {
        identifier,
        password: loginForm.password,
    });
}
const isMatch = computed(() => {
    if (!registerForm.confirmed) return true;
    return registerForm.password === registerForm.confirmed;
});
const errorMessageConfirmed = computed(() => {
    return isMatch.value ? "" : "Konfirmasi password tidak sama.";
});
function handleRegister() {
    errorMessage.value = "";
    successMessage.value = "";
    emit("clear-status");

    const firstName = registerForm.firstName.trim();
    const lastName = registerForm.lastName.trim();
    const email = registerForm.email.trim();
    const username = registerForm.username.trim();

    if (
        !firstName ||
        !lastName ||
        !email ||
        !username ||
        !registerForm.password ||
        !registerForm.confirmed
    ) {
        errorMessage.value = "Semua kolom registrasi wajib diisi.";
        return;
    }

    const emailPattern = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
    if (!emailPattern.test(email)) {
        errorMessage.value = "Format email tidak valid.";
        return;
    }

    if (registerForm.password.length < 8) {
        errorMessage.value = "Password minimal 8 karakter.";
        return;
    }
    if (!isMatch.value) {
        errorMessage.value = "Konfirmasi password tidak sama.";
        return;
    }
    emit("register", {
        firstName,
        lastName,
        email,
        username,
        password: registerForm.password,
        confirmed: registerForm.confirmed,
    });
}
</script>

<template>
    <main class="hero-canvas flex flex-col">
        <header class="mx-auto flex w-full max-w-5xl items-center justify-between px-4 py-5 sm:px-6">
            <button
                type="button"
                class="flex cursor-pointer items-center gap-2.5 text-left"
                @click="emit('continue-guest')"
            >
                <span class="flex h-9 w-9 items-center justify-center rounded-xl bg-primary text-white shadow-sm shadow-primary/30">
                    <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71" />
                        <path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71" />
                    </svg>
                </span>
                <span class="text-lg font-bold tracking-tight text-slate-900">Ringkas</span>
            </button>

            <button
                type="button"
                class="cursor-pointer rounded-lg px-3 py-2 text-sm font-medium text-slate-600 transition hover:bg-white/80 hover:text-slate-900"
                @click="emit('continue-guest')"
            >
                ← Kembali
            </button>
        </header>

        <div class="flex flex-1 items-center justify-center px-4 pb-12 pt-4">
        <section class="auth-card rounded-3xl border-slate-200/80 shadow-xl shadow-slate-200/50">
            <header class="mb-6 text-center">
                <h1 class="auth-title">
                    {{ mode === "login" ? "Masuk ke Akun" : "Buat Akun Baru" }}
                </h1>
                <p class="auth-subtitle">
                    {{
                        mode === "login"
                            ? "Masukkan username atau email beserta password Anda."
                            : "Lengkapi data diri Anda untuk mulai menggunakan layanan."
                    }}
                </p>
            </header>

            <div
                role="tablist"
                aria-label="Pilihan autentikasi"
                class="tab-group"
            >
                <button
                    type="button"
                    role="tab"
                    :aria-selected="mode === 'login'"
                    class="tab-btn"
                    :class="
                        mode === 'login' ? 'tab-btn-active' : 'tab-btn-inactive'
                    "
                    @click="switchMode('login')"
                >
                    Login
                </button>
                <button
                    type="button"
                    role="tab"
                    :aria-selected="mode === 'register'"
                    class="tab-btn"
                    :class="
                        mode === 'register'
                            ? 'tab-btn-active'
                            : 'tab-btn-inactive'
                    "
                    @click="switchMode('register')"
                >
                    Registrasi
                </button>
            </div>

            <div v-if="activeError" role="alert" class="alert alert-error">
                {{ activeError }}
            </div>

            <div
                v-if="activeSuccess"
                role="status"
                class="alert alert-success"
            >
                {{ activeSuccess }}
            </div>

            <form
                v-if="mode === 'login'"
                class="space-y-4"
                novalidate
                @submit.prevent="handleLogin"
            >
                <div>
                    <label for="login-identifier" class="form-label">
                        Username atau Email
                    </label>
                    <input
                        id="login-identifier"
                        v-model="loginForm.identifier"
                        type="text"
                        name="identifier"
                        autocomplete="username"
                        placeholder="username atau email@domain.com"
                        required
                        class="form-input"
                    />
                </div>

                <div>
                    <label for="login-password" class="form-label">
                        Password
                    </label>
                    <PasswordInput
                        id="login-password"
                        v-model="loginForm.password"
                        name="password"
                        autocomplete="current-password"
                    />
                </div>

                <button
                    type="submit"
                    class="btn-primary mt-2 disabled:cursor-not-allowed disabled:opacity-60"
                    :disabled="loading"
                >
                    {{ loading ? "Memproses..." : "Masuk" }}
                </button>

                <p class="pt-2 text-center text-sm text-slate-500">
                    Belum punya akun?
                    <button
                        type="button"
                        class="btn-link"
                        @click="switchMode('register')"
                    >
                        Daftar sekarang
                    </button>
                </p>
            </form>

            <form
                v-else
                class="space-y-4"
                novalidate
                @submit.prevent="handleRegister"
            >
                <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
                    <div>
                        <label for="register-first-name" class="form-label">
                            Nama Depan
                        </label>
                        <input
                            id="register-first-name"
                            v-model="registerForm.firstName"
                            type="text"
                            name="firstName"
                            autocomplete="given-name"
                            placeholder="Budi"
                            required
                            class="form-input"
                        />
                    </div>

                    <div>
                        <label for="register-last-name" class="form-label">
                            Nama Belakang
                        </label>
                        <input
                            id="register-last-name"
                            v-model="registerForm.lastName"
                            type="text"
                            name="lastName"
                            autocomplete="family-name"
                            placeholder="Santoso"
                            required
                            class="form-input"
                        />
                    </div>
                </div>

                <div>
                    <label for="register-email" class="form-label">
                        Email
                    </label>
                    <input
                        id="register-email"
                        v-model="registerForm.email"
                        type="email"
                        name="email"
                        autocomplete="email"
                        placeholder="budi@domain.com"
                        required
                        class="form-input"
                    />
                </div>

                <div>
                    <label for="register-username" class="form-label">
                        Username
                    </label>
                    <input
                        id="register-username"
                        v-model="registerForm.username"
                        type="text"
                        name="username"
                        autocomplete="username"
                        placeholder="budisantoso"
                        required
                        class="form-input"
                    />
                </div>

                <div>
                    <label for="register-password" class="form-label">
                        Password
                    </label>
                    <PasswordInput
                        id="register-password"
                        v-model="registerForm.password"
                        name="password"
                        autocomplete="new-password"
                        placeholder="Minimal 8 karakter"
                        :minlength="8"
                    />
                </div>

                <div>
                    <label for="register-password-confirmed" class="form-label">
                        Konfirmasi Password
                    </label>
                    <PasswordInput
                        id="register-password-confirmed"
                        v-model="registerForm.confirmed"
                        name="confirmed"
                        autocomplete="new-password"
                        placeholder="Ulangi password"
                        :minlength="8"
                        :invalid="!isMatch"
                    />
                    <p v-if="!isMatch" class="form-error-text">
                        {{ errorMessageConfirmed }}
                    </p>
                </div>

                <button
                    type="submit"
                    class="btn-primary mt-2 disabled:cursor-not-allowed disabled:opacity-60"
                    :disabled="loading"
                >
                    {{ loading ? "Mendaftar..." : "Daftar" }}
                </button>

                <p class="pt-2 text-center text-sm text-slate-500">
                    Sudah punya akun?
                    <button
                        type="button"
                        class="btn-link"
                        @click="switchMode('login')"
                    >
                        Masuk di sini
                    </button>
                </p>
            </form>

            <div class="mt-6 border-t border-slate-200/80 pt-4 text-center">
                <button
                    type="button"
                    class="cursor-pointer text-sm font-medium text-slate-500 transition hover:text-slate-800"
                    :disabled="loading"
                    @click="emit('continue-guest')"
                >
                    Lanjutkan tanpa akun
                </button>
            </div>
        </section>
        </div>
    </main>
</template>
