<script setup lang="ts">
import UrlShortenerPanel from './UrlShortenerPanel.vue'

const emit = defineEmits<{
    'go-login': []
    'go-register': []
}>()
</script>

<template>
    <div class="hero-canvas flex flex-col">
        <!-- Navbar -->
        <header class="sticky top-0 z-20 border-b border-slate-200/70 bg-white/75 backdrop-blur-md">
            <div class="mx-auto flex h-16 max-w-5xl items-center justify-between px-4 sm:px-6">
                <a href="/" class="flex items-center gap-2.5">
                    <span class="flex h-9 w-9 items-center justify-center rounded-xl bg-primary text-white shadow-sm shadow-primary/30">
                        <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                            <path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71" />
                            <path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71" />
                        </svg>
                    </span>
                    <span class="text-lg font-bold tracking-tight text-slate-900">Ringkas</span>
                </a>

                <nav class="flex items-center gap-2 sm:gap-3" aria-label="Autentikasi">
                    <button
                        type="button"
                        class="cursor-pointer rounded-xl px-4 py-2 text-sm font-medium text-slate-700 transition hover:bg-slate-100 hover:text-slate-900"
                        @click="emit('go-login')"
                    >
                        Masuk
                    </button>
                    <button
                        type="button"
                        class="cursor-pointer rounded-xl bg-primary px-4 py-2 text-sm font-semibold text-white shadow-sm shadow-primary/25 transition hover:bg-primary-hover"
                        @click="emit('go-register')"
                    >
                        Daftar
                    </button>
                </nav>
            </div>
        </header>

        <!-- Hero & Main Shortener -->
        <main class="mx-auto flex w-full max-w-4xl flex-1 flex-col px-4 pb-16 pt-12 sm:px-6 sm:pt-16">
            <section class="mx-auto mb-8 max-w-2xl text-center sm:mb-10">
                <h1 class="text-4xl font-extrabold tracking-tight text-slate-900 sm:text-5xl">
                    Perpendek tautan dalam
                    <span class="bg-gradient-to-r from-indigo-600 to-sky-500 bg-clip-text text-transparent">
                        sekejap.
                    </span>
                </h1>
                <p class="mt-3 text-base text-slate-600 sm:text-lg">
                    Buat link pendek yang rapi, gunakan alias pilihan, dan cek tujuan sebelum membuka.
                </p>
            </section>

            <section class="card-elevated p-4 sm:p-7">
                <UrlShortenerPanel
                    @go-login="emit('go-login')"
                    @go-register="emit('go-register')"
                />
            </section>
        </main>

        <footer class="border-t border-slate-200/70 bg-white/50 py-5 text-center text-xs text-slate-500">
            Ringkas — URL Shortener cepat & aman.
        </footer>
    </div>
</template>
