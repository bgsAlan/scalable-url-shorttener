<script setup lang="ts">
import type { RoleDefinition } from '../lib/api'
import RoleBadge from './RoleBadge.vue'
import UrlShortenerPanel from './UrlShortenerPanel.vue'

defineProps<{
    roles: RoleDefinition[]
    permissions: string[]
}>()

const emit = defineEmits<{
    'go-login': []
}>()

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
</script>

<template>
    <main class="auth-page">
        <section class="access-card space-y-6">
            <header
                class="flex flex-col gap-4 border-b border-slate-200 pb-5 sm:flex-row sm:items-center sm:justify-between"
            >
                <div class="space-y-1.5">
                    <div class="flex flex-wrap items-center gap-2.5">
                        <h1 class="text-2xl font-semibold tracking-tight text-slate-900">
                            URL Shortener
                        </h1>
                        <RoleBadge role="guest" />
                    </div>
                    <p class="text-sm text-slate-500">
                        Coba fitur perpendek URL sebagai tamu tanpa login. Masuk atau buat
                        akun untuk fitur profil dan manajemen akses.
                    </p>
                </div>

                <button
                    type="button"
                    class="btn-primary sm:w-auto"
                    @click="emit('go-login')"
                >
                    Masuk / Daftar
                </button>
            </header>

            <UrlShortenerPanel @go-login="emit('go-login')" />

            <section
                v-if="permissions.length > 0"
                class="rounded-xl border border-slate-200 bg-slate-50/70 p-4 sm:p-5"
            >
                <h2 class="text-sm font-semibold text-slate-900">
                    Hak Akses Aktif Anda
                </h2>
                <ul class="mt-3 grid grid-cols-1 gap-2 sm:grid-cols-2">
                    <li
                        v-for="perm in permissions"
                        :key="perm"
                        class="flex items-start gap-2 text-sm text-slate-700"
                    >
                        <span
                            class="mt-1 inline-block h-2 w-2 shrink-0 rounded-full bg-emerald-500"
                            aria-hidden="true"
                        />
                        <span>{{ labelPermission(perm) }}</span>
                    </li>
                </ul>
            </section>

            <section v-if="roles.length > 0" class="space-y-3">
                <div>
                    <h2 class="text-base font-semibold text-slate-900">
                        Perbandingan Level Akses
                    </h2>
                    <p class="text-sm text-slate-500">
                        Ringkasan hak akses untuk Guest, User, dan Administrator.
                    </p>
                </div>

                <div class="grid grid-cols-1 gap-4 md:grid-cols-3">
                    <article
                        v-for="item in roles"
                        :key="item.role"
                        class="flex flex-col rounded-xl border p-4"
                        :class="
                            item.role === 'guest'
                                ? 'border-slate-300 bg-slate-50'
                                : 'border-slate-200 bg-surface'
                        "
                    >
                        <div class="flex items-center justify-between gap-2">
                            <RoleBadge :role="item.role" />
                            <span
                                v-if="item.role === 'guest'"
                                class="text-xs font-medium text-slate-500"
                            >
                                Aktif saat ini
                            </span>
                        </div>
                        <p class="mt-2.5 text-xs leading-relaxed text-slate-600">
                            {{ item.description }}
                        </p>
                        <ul class="mt-3 space-y-1.5 border-t border-slate-200/80 pt-3">
                            <li
                                v-for="perm in item.permissions"
                                :key="perm"
                                class="text-xs text-slate-700"
                            >
                                • {{ labelPermission(perm) }}
                            </li>
                        </ul>
                    </article>
                </div>
            </section>
        </section>
    </main>
</template>
