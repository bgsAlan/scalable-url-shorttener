<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
    getQrCodeByCodeUrl,
    getQrCodeByIdUrl,
    type QrFormat,
} from '../lib/api'
import { buildShortUrl } from '../lib/shortener'

const props = defineProps<{
    code: string
    linkId?: string
    domain?: string
}>()

const emit = defineEmits<{
    close: []
}>()

const format = ref<QrFormat>('png')
const size = ref(256)
const loading = ref(true)
const loadError = ref('')
const copied = ref(false)
let copiedTimer: ReturnType<typeof setTimeout> | null = null

const shortUrl = computed(() => buildShortUrl(props.code, props.domain))

const previewUrl = computed(() => {
    const opts = { format: format.value, size: size.value }
    return props.linkId
        ? getQrCodeByIdUrl(props.linkId, opts)
        : getQrCodeByCodeUrl(props.code, opts)
})

const downloadUrl = computed(() => {
    const opts = { format: format.value, size: size.value, download: true }
    return props.linkId
        ? getQrCodeByIdUrl(props.linkId, opts)
        : getQrCodeByCodeUrl(props.code, opts)
})

watch([format, size, () => props.code, () => props.linkId], () => {
    loading.value = true
    loadError.value = ''
})

async function copyLink() {
    try {
        await navigator.clipboard.writeText(shortUrl.value)
        copied.value = true
        if (copiedTimer) clearTimeout(copiedTimer)
        copiedTimer = setTimeout(() => {
            copied.value = false
        }, 1800)
    } catch {
        loadError.value = 'Gagal menyalin link ke clipboard.'
    }
}

function handleKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape') emit('close')
}

onMounted(() => {
    window.addEventListener('keydown', handleKeydown)
})

onBeforeUnmount(() => {
    window.removeEventListener('keydown', handleKeydown)
    if (copiedTimer) clearTimeout(copiedTimer)
})
</script>

<template>
    <div
        class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4 backdrop-blur-xs"
        role="dialog"
        aria-modal="true"
        aria-labelledby="qr-modal-title"
        @click.self="emit('close')"
    >
        <div class="w-full max-w-md overflow-hidden rounded-2xl border border-slate-200 bg-surface shadow-2xl">
            <div class="flex items-start justify-between gap-3 border-b border-slate-200 px-5 py-4">
                <div class="min-w-0">
                    <h3 id="qr-modal-title" class="text-base font-semibold text-slate-900">
                        QR Code
                    </h3>
                    <p class="mt-0.5 truncate font-mono text-xs text-primary">
                        {{ shortUrl }}
                    </p>
                </div>
                <button
                    type="button"
                    class="cursor-pointer rounded-lg p-1.5 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700"
                    aria-label="Tutup modal QR"
                    @click="emit('close')"
                >
                    <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <path d="M18 6 6 18" />
                        <path d="m6 6 12 12" />
                    </svg>
                </button>
            </div>

            <div class="space-y-4 px-5 py-5">
                <div class="flex min-h-[240px] items-center justify-center rounded-xl border border-slate-200 bg-slate-50/70 p-4">
                    <p v-if="loadError" class="text-center text-xs text-danger">
                        {{ loadError }}
                    </p>
                    <div v-else class="relative flex items-center justify-center">
                        <div
                            v-if="loading"
                            class="absolute inset-0 flex items-center justify-center"
                        >
                            <span class="h-6 w-6 animate-spin rounded-full border-2 border-primary/30 border-t-primary" />
                        </div>
                        <img
                            :key="previewUrl"
                            :src="previewUrl"
                            :alt="`QR code untuk ${shortUrl}`"
                            class="max-h-60 max-w-60 rounded-lg border border-slate-200 bg-white p-2 shadow-xs transition"
                            :class="loading ? 'opacity-20' : 'opacity-100'"
                            @load="loading = false; loadError = ''"
                            @error="loading = false; loadError = 'Gagal memuat QR code. Pastikan link masih aktif dan belum kedaluwarsa.'"
                        />
                    </div>
                </div>

                <div class="grid grid-cols-2 gap-3">
                    <div>
                        <label class="form-label text-xs">Format</label>
                        <div class="inline-flex w-full rounded-lg border border-slate-200 bg-slate-100 p-0.5 text-xs font-medium">
                            <button
                                type="button"
                                class="flex-1 cursor-pointer rounded-md py-1.5 uppercase transition"
                                :class="
                                    format === 'png'
                                        ? 'bg-white text-slate-900 shadow-xs'
                                        : 'text-slate-500 hover:text-slate-800'
                                "
                                @click="format = 'png'"
                            >
                                PNG
                            </button>
                            <button
                                type="button"
                                class="flex-1 cursor-pointer rounded-md py-1.5 uppercase transition"
                                :class="
                                    format === 'svg'
                                        ? 'bg-white text-slate-900 shadow-xs'
                                        : 'text-slate-500 hover:text-slate-800'
                                "
                                @click="format = 'svg'"
                            >
                                SVG
                            </button>
                        </div>
                    </div>

                    <div>
                        <label for="qr-size-select" class="form-label text-xs">Ukuran</label>
                        <select
                            id="qr-size-select"
                            v-model.number="size"
                            class="form-input py-1.5 text-xs"
                        >
                            <option :value="128">128 × 128 px</option>
                            <option :value="256">256 × 256 px</option>
                            <option :value="384">384 × 384 px</option>
                            <option :value="512">512 × 512 px</option>
                            <option :value="1024">1024 × 1024 px</option>
                        </select>
                    </div>
                </div>
            </div>

            <div class="flex flex-wrap items-center justify-between gap-2 border-t border-slate-200 bg-slate-50/70 px-5 py-3">
                <button
                    type="button"
                    class="btn-secondary w-auto px-3 py-1.5 text-xs"
                    @click="copyLink"
                >
                    {{ copied ? 'Tersalin!' : 'Salin Link' }}
                </button>
                <div class="flex items-center gap-2">
                    <a
                        :href="downloadUrl"
                        :download="`qr-${code}.${format}`"
                        class="btn-primary w-auto px-4 py-1.5 text-xs"
                    >
                        Unduh {{ format.toUpperCase() }}
                    </a>
                </div>
            </div>
        </div>
    </div>
</template>
