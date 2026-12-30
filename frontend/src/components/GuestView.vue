<script setup lang="ts">
import { ref } from 'vue'
import AbuseReportModal from './AbuseReportModal.vue'
import UrlShortenerPanel from './UrlShortenerPanel.vue'

const emit = defineEmits<{
    'go-login': []
    'go-register': []
}>()

const showAbuseModal = ref(false)
</script>

<template>
    <div class="hero-canvas flex flex-col">
        <!-- Navbar -->
        <header class="glass-header">
            <div class="mx-auto flex h-16 max-w-6xl items-center justify-between px-4 sm:px-6">
                <a href="/" class="flex items-center gap-2.5">
                    <span class="brand-mark flex h-9 w-9 items-center justify-center rounded-xl text-white">
                        <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                            <path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71" />
                            <path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71" />
                        </svg>
                    </span>
                    <span class="text-lg font-extrabold tracking-tight text-slate-900">Ringkas</span>
                </a>

                <nav class="flex items-center gap-2 sm:gap-3" aria-label="Autentikasi">
                    <button
                        type="button"
                        class="cursor-pointer rounded-xl px-4 py-2 text-sm font-semibold text-slate-600 transition hover:bg-slate-100 hover:text-slate-900"
                        @click="emit('go-login')"
                    >
                        Masuk
                    </button>
                    <button
                        type="button"
                        class="btn-primary w-auto px-4 py-2 text-sm"
                        @click="emit('go-register')"
                    >
                        Daftar Gratis
                    </button>
                </nav>
            </div>
        </header>

        <!-- Hero & Main Shortener -->
        <main class="mx-auto flex w-full max-w-5xl flex-1 flex-col px-4 pb-16 pt-12 sm:px-6 sm:pt-16">
            <section class="mx-auto mb-8 max-w-2xl text-center sm:mb-10">
                <div class="mb-4 inline-flex items-center gap-2 rounded-full border border-indigo-200/80 bg-white/80 px-3.5 py-1 text-xs font-semibold text-indigo-700 shadow-2xs backdrop-blur-xs">
                    <span class="h-2 w-2 rounded-full bg-cyan-500" />
                    Cepat, aman & dilengkapi analitik real-time
                </div>
                <h1 class="text-4xl font-extrabold tracking-tight text-slate-900 sm:text-5xl sm:leading-[1.12]">
                    Perpendek tautan dalam
                    <span class="brand-text-gradient">
                        sekejap.
                    </span>
                </h1>
                <p class="mt-3.5 text-base text-slate-600 sm:text-lg">
                    Buat link pendek yang rapi, gunakan alias pilihan, dan pantau performa klik dari satu dashboard modern.
                </p>
            </section>

            <section class="card-elevated p-5 sm:p-8">
                <UrlShortenerPanel
                    @go-login="emit('go-login')"
                    @go-register="emit('go-register')"
                />
            </section>
        </main>

        <footer class="border-t border-slate-200/60 bg-white/50 py-5 text-center text-xs font-medium text-slate-500">
            <span>Ringkas — URL Shortener modern, cepat & aman.</span>
            <span class="mx-2 text-slate-300">·</span>
            <button
                type="button"
                class="cursor-pointer font-semibold text-rose-600 hover:underline"
                @click="showAbuseModal = true"
            >
                Laporkan Abuse
            </button>
        </footer>

        <AbuseReportModal v-if="showAbuseModal" @close="showAbuseModal = false" />
    </div>
</template>
