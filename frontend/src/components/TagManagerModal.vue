<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import {
    ApiError,
    createTagApi,
    deleteTagApi,
    listTagsApi,
    type LinkTag,
} from '../lib/api'

const emit = defineEmits<{
    close: []
    changed: [tags: LinkTag[]]
}>()

const tags = ref<LinkTag[]>([])
const loading = ref(false)
const creating = ref(false)
const deletingId = ref<string | null>(null)
const newTagName = ref('')
const errorMessage = ref('')
const successMessage = ref('')

async function loadTags() {
    loading.value = true
    errorMessage.value = ''
    try {
        const res = await listTagsApi()
        tags.value = res.tags
        emit('changed', tags.value)
    } catch (err) {
        errorMessage.value =
            err instanceof ApiError ? err.message : 'Gagal memuat daftar tag.'
    } finally {
        loading.value = false
    }
}

async function handleCreate() {
    errorMessage.value = ''
    successMessage.value = ''
    const trimmed = newTagName.value.trim()
    if (!trimmed) {
        errorMessage.value = 'Nama tag wajib diisi.'
        return
    }
    creating.value = true
    try {
        const res = await createTagApi(trimmed)
        newTagName.value = ''
        successMessage.value = res.message
        await loadTags()
    } catch (err) {
        errorMessage.value =
            err instanceof ApiError ? err.message : 'Gagal membuat tag.'
    } finally {
        creating.value = false
    }
}

async function handleDelete(tag: LinkTag) {
    errorMessage.value = ''
    successMessage.value = ''
    deletingId.value = tag.id
    try {
        const res = await deleteTagApi(tag.id)
        successMessage.value = `${res.message} (${tag.name})`
        await loadTags()
    } catch (err) {
        errorMessage.value =
            err instanceof ApiError ? err.message : 'Gagal menghapus tag.'
    } finally {
        deletingId.value = null
    }
}

function handleKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape') emit('close')
}

onMounted(() => {
    window.addEventListener('keydown', handleKeydown)
    void loadTags()
})

onBeforeUnmount(() => {
    window.removeEventListener('keydown', handleKeydown)
})
</script>

<template>
    <div
        class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4 backdrop-blur-xs"
        role="dialog"
        aria-modal="true"
        aria-labelledby="tag-manager-title"
        @click.self="emit('close')"
    >
        <div class="w-full max-w-lg overflow-hidden rounded-2xl border border-slate-200 bg-surface shadow-2xl">
            <div class="flex items-start justify-between gap-3 border-b border-slate-200 px-5 py-4">
                <div>
                    <h3 id="tag-manager-title" class="text-base font-semibold text-slate-900">
                        Kelola Tag
                    </h3>
                    <p class="mt-0.5 text-xs text-slate-500">
                        Kelompokkan short URL agar mudah dicari dan difilter.
                    </p>
                </div>
                <button
                    type="button"
                    class="cursor-pointer rounded-lg p-1.5 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700"
                    aria-label="Tutup kelola tag"
                    @click="emit('close')"
                >
                    <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <path d="M18 6 6 18" />
                        <path d="m6 6 12 12" />
                    </svg>
                </button>
            </div>

            <div class="space-y-4 px-5 py-4">
                <form class="flex gap-2" @submit.prevent="handleCreate">
                    <input
                        v-model="newTagName"
                        type="text"
                        maxlength="40"
                        placeholder="Nama tag baru (mis. Marketing, Promo 2026)"
                        class="form-input flex-1 py-2 text-xs"
                    />
                    <button
                        type="submit"
                        class="btn-primary w-auto shrink-0 px-4 py-2 text-xs"
                        :disabled="creating"
                    >
                        {{ creating ? 'Menyimpan...' : '+ Tambah' }}
                    </button>
                </form>

                <div v-if="errorMessage" role="alert" class="alert alert-error mb-0 py-2 text-xs">
                    {{ errorMessage }}
                </div>
                <div v-if="successMessage" role="status" class="alert alert-success mb-0 py-2 text-xs">
                    {{ successMessage }}
                </div>

                <div class="max-h-72 overflow-y-auto rounded-xl border border-slate-200">
                    <div v-if="loading && tags.length === 0" class="py-8 text-center text-xs text-slate-500">
                        Memuat tag...
                    </div>
                    <div v-else-if="tags.length === 0" class="py-8 text-center text-xs text-slate-500">
                        Belum ada tag. Tambahkan tag pertama Anda di atas.
                    </div>
                    <ul v-else class="divide-y divide-slate-200">
                        <li
                            v-for="tag in tags"
                            :key="tag.id"
                            class="flex items-center justify-between gap-3 px-4 py-2.5 text-xs"
                        >
                            <div class="min-w-0">
                                <span class="font-semibold text-slate-800">#{{ tag.name }}</span>
                                <span class="ml-2 font-mono text-[11px] text-slate-400">
                                    {{ tag.slug }}
                                </span>
                            </div>
                            <div class="flex shrink-0 items-center gap-3">
                                <span class="rounded-full bg-slate-100 px-2 py-0.5 text-[11px] font-medium text-slate-600">
                                    {{ tag.linkCount ?? 0 }} link
                                </span>
                                <button
                                    type="button"
                                    class="cursor-pointer font-medium text-danger hover:underline disabled:opacity-50"
                                    :disabled="deletingId === tag.id"
                                    @click="handleDelete(tag)"
                                >
                                    {{ deletingId === tag.id ? '...' : 'Hapus' }}
                                </button>
                            </div>
                        </li>
                    </ul>
                </div>
            </div>

            <div class="flex justify-end border-t border-slate-200 bg-slate-50/70 px-5 py-3">
                <button
                    type="button"
                    class="btn-primary w-auto px-4 py-1.5 text-xs"
                    @click="emit('close')"
                >
                    Selesai
                </button>
            </div>
        </div>
    </div>
</template>
