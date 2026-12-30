<script setup lang="ts">
import { computed, ref } from 'vue'
import {
    ApiError,
    bulkCreateShortUrlsApi,
    type BulkCreateApiResponse,
    type CreateShortUrlApiPayload,
    type CustomDomainItem,
    type RedirectCode,
    type ShortUrlItem,
} from '../lib/api'
import {
    DEFAULT_REDIRECT_CODE,
    REDIRECT_CODE_OPTIONS,
    buildShortUrl,
    parseTagsInput,
    toRfc3339Utc,
    validateExpirationInput,
} from '../lib/shortener'

const MAX_BULK_ITEMS = 50

const props = defineProps<{
    domains: CustomDomainItem[]
}>()

const emit = defineEmits<{
    created: []
    'open-qr': [item: ShortUrlItem]
}>()

const rawLines = ref('')
const redirectCode = ref<RedirectCode>(DEFAULT_REDIRECT_CODE)
const expirationInput = ref('')
const tagsInput = ref('')
const domainId = ref('')

const submitting = ref(false)
const formError = ref('')
const result = ref<BulkCreateApiResponse | null>(null)
const copiedIndex = ref<number | null>(null)
let copiedTimer: ReturnType<typeof setTimeout> | null = null

const verifiedDomains = computed(() =>
    props.domains.filter((d) => d.status === 'verified'),
)

const parsedLines = computed(() => {
    const lines = rawLines.value.split(/\r?\n/)
    const out: Array<{ originalUrl: string; customAlias?: string }> = []
    for (const raw of lines) {
        const line = raw.trim()
        if (!line) continue
        const commaIdx = line.indexOf(',')
        if (commaIdx !== -1) {
            const urlPart = line.slice(0, commaIdx).trim()
            const aliasPart = line.slice(commaIdx + 1).trim()
            out.push({
                originalUrl: urlPart,
                customAlias: aliasPart || undefined,
            })
        } else {
            out.push({ originalUrl: line })
        }
    }
    return out
})

const lineCount = computed(() => parsedLines.value.length)
const overLimit = computed(() => lineCount.value > MAX_BULK_ITEMS)

async function handleSubmit() {
    formError.value = ''
    result.value = null

    if (lineCount.value === 0) {
        formError.value = 'Masukkan minimal 1 URL (satu URL per baris).'
        return
    }
    if (overLimit.value) {
        formError.value = `Maksimal ${MAX_BULK_ITEMS} URL per permintaan bulk.`
        return
    }

    let expiresAt: string | undefined
    if (expirationInput.value.trim()) {
        const check = validateExpirationInput(expirationInput.value)
        if (!check.valid) {
            formError.value = check.error
            return
        }
        expiresAt = check.iso ?? toRfc3339Utc(new Date(expirationInput.value))
    }

    const tags = parseTagsInput(tagsInput.value)
    const items: CreateShortUrlApiPayload[] = parsedLines.value.map((entry) => ({
        originalUrl: entry.originalUrl,
        mode: entry.customAlias ? 'custom' : 'auto',
        customAlias: entry.customAlias,
        redirectCode: redirectCode.value,
        expiresAt,
        domainId: domainId.value || undefined,
        tags: tags.length > 0 ? tags : undefined,
    }))

    submitting.value = true
    try {
        const res = await bulkCreateShortUrlsApi(items)
        result.value = res
        if (res.summary.succeeded > 0) {
            emit('created')
        }
    } catch (err) {
        formError.value =
            err instanceof ApiError
                ? err.message
                : 'Gagal memproses bulk URL shortening.'
    } finally {
        submitting.value = false
    }
}

async function copyUrl(item: ShortUrlItem, index: number) {
    try {
        await navigator.clipboard.writeText(buildShortUrl(item.code, item.domain))
        copiedIndex.value = index
        if (copiedTimer) clearTimeout(copiedTimer)
        copiedTimer = setTimeout(() => {
            if (copiedIndex.value === index) copiedIndex.value = null
        }, 1600)
    } catch {
        formError.value = 'Gagal menyalin link ke clipboard.'
    }
}

function resetForm() {
    rawLines.value = ''
    expirationInput.value = ''
    tagsInput.value = ''
    domainId.value = ''
    redirectCode.value = DEFAULT_REDIRECT_CODE
    formError.value = ''
    result.value = null
}
</script>

<template>
    <div class="space-y-4">
        <form class="space-y-3" novalidate @submit.prevent="handleSubmit">
            <div class="space-y-1.5">
                <div class="flex flex-wrap items-center justify-between gap-2">
                    <label for="bulk-urls-textarea" class="text-xs font-semibold text-slate-700">
                        Daftar URL (1 per baris)
                    </label>
                    <span
                        class="rounded-full px-2 py-0.5 text-[11px] font-medium"
                        :class="
                            overLimit
                                ? 'bg-red-100 text-red-700'
                                : 'bg-slate-100 text-slate-600'
                        "
                    >
                        {{ lineCount }} / {{ MAX_BULK_ITEMS }} URL
                    </span>
                </div>
                <textarea
                    id="bulk-urls-textarea"
                    v-model="rawLines"
                    rows="6"
                    placeholder="https://example.com/halaman-1&#10;https://example.com/promo, promo-ramadan&#10;https://vuejs.org/guide/introduction.html"
                    class="form-input resize-y font-mono text-xs leading-relaxed"
                    :class="overLimit ? 'form-input-error' : ''"
                />
                <p class="text-[11px] text-slate-500">
                    Opsional: tambahkan koma dan alias di belakang URL untuk custom alias (contoh:
                    <code class="rounded bg-slate-100 px-1 py-0.5">https://example.com, alias-saya</code>).
                </p>
            </div>

            <!-- Shared Options -->
            <div class="grid grid-cols-1 gap-3 rounded-xl border border-slate-200 bg-slate-50/70 p-3 sm:grid-cols-2 lg:grid-cols-4">
                <div>
                    <label for="bulk-redirect" class="form-label text-[11px]">Redirect</label>
                    <select
                        id="bulk-redirect"
                        v-model.number="redirectCode"
                        class="form-input bg-white py-1.5 text-xs"
                    >
                        <option
                            v-for="opt in REDIRECT_CODE_OPTIONS"
                            :key="opt.value"
                            :value="opt.value"
                        >
                            {{ opt.label }}
                        </option>
                    </select>
                </div>

                <div>
                    <label for="bulk-expiration" class="form-label text-[11px]">Kedaluwarsa (opsional)</label>
                    <input
                        id="bulk-expiration"
                        v-model="expirationInput"
                        type="datetime-local"
                        class="form-input bg-white py-1.5 text-xs"
                    />
                </div>

                <div>
                    <label for="bulk-tags" class="form-label text-[11px]">Tag (pisah koma)</label>
                    <input
                        id="bulk-tags"
                        v-model="tagsInput"
                        type="text"
                        placeholder="promo, campaign"
                        class="form-input bg-white py-1.5 text-xs"
                    />
                </div>

                <div>
                    <label for="bulk-domain" class="form-label text-[11px]">Custom Domain</label>
                    <select
                        id="bulk-domain"
                        v-model="domainId"
                        class="form-input bg-white py-1.5 text-xs"
                    >
                        <option value="">Domain Default</option>
                        <option
                            v-for="dom in verifiedDomains"
                            :key="dom.id"
                            :value="dom.id"
                        >
                            {{ dom.domain }}
                        </option>
                    </select>
                </div>
            </div>

            <div v-if="formError" role="alert" class="alert alert-error mb-0 py-2.5 text-xs">
                {{ formError }}
            </div>

            <div class="flex flex-wrap items-center justify-end gap-2">
                <button
                    v-if="rawLines || result"
                    type="button"
                    class="btn-secondary w-auto px-4 py-2 text-xs"
                    :disabled="submitting"
                    @click="resetForm"
                >
                    Bersihkan
                </button>
                <button
                    type="submit"
                    class="btn-primary w-auto px-5 py-2 text-xs"
                    :disabled="submitting || lineCount === 0 || overLimit"
                >
                    {{ submitting ? 'Memproses...' : `Perpendek ${lineCount || ''} URL` }}
                </button>
            </div>
        </form>

        <!-- Results -->
        <section v-if="result" class="space-y-3 rounded-2xl border border-slate-200 bg-white p-4">
            <div class="flex flex-wrap items-center justify-between gap-2">
                <p class="text-sm font-semibold text-slate-900">{{ result.message }}</p>
                <div class="flex flex-wrap items-center gap-2 text-xs font-medium">
                    <span class="rounded-full bg-slate-100 px-2.5 py-0.5 text-slate-700">
                        Total: {{ result.summary.total }}
                    </span>
                    <span class="rounded-full bg-emerald-50 px-2.5 py-0.5 text-emerald-700">
                        Berhasil: {{ result.summary.succeeded }}
                    </span>
                    <span
                        v-if="result.summary.failed > 0"
                        class="rounded-full bg-red-50 px-2.5 py-0.5 text-red-700"
                    >
                        Gagal: {{ result.summary.failed }}
                    </span>
                </div>
            </div>

            <div class="max-h-80 overflow-x-auto overflow-y-auto rounded-xl border border-slate-200">
                <table class="min-w-full divide-y divide-slate-200 text-left text-xs">
                    <thead class="bg-slate-50 text-[11px] font-medium text-slate-500">
                        <tr>
                            <th class="px-3 py-2">#</th>
                            <th class="px-3 py-2">Status</th>
                            <th class="px-3 py-2">Hasil / Error</th>
                            <th class="px-3 py-2 text-right">Aksi</th>
                        </tr>
                    </thead>
                    <tbody class="divide-y divide-slate-200">
                        <tr v-for="row in result.results" :key="row.index">
                            <td class="px-3 py-2 font-mono text-slate-500">{{ row.index + 1 }}</td>
                            <td class="px-3 py-2">
                                <span
                                    class="inline-flex rounded-full px-2 py-0.5 text-[10px] font-semibold"
                                    :class="
                                        row.ok
                                            ? 'bg-emerald-50 text-emerald-700'
                                            : 'bg-red-50 text-red-700'
                                    "
                                >
                                    {{ row.ok ? 'Sukses' : 'Gagal' }}
                                </span>
                            </td>
                            <td class="max-w-md px-3 py-2">
                                <template v-if="row.ok && row.url">
                                    <a
                                        :href="buildShortUrl(row.url.code, row.url.domain)"
                                        target="_blank"
                                        rel="noopener noreferrer"
                                        class="font-mono font-semibold text-primary hover:underline"
                                    >
                                        {{ buildShortUrl(row.url.code, row.url.domain) }}
                                    </a>
                                    <p class="truncate text-[11px] text-slate-500">
                                        {{ row.url.originalUrl }}
                                    </p>
                                </template>
                                <template v-else>
                                    <p class="font-medium text-red-700">{{ row.error }}</p>
                                    <p v-if="row.suggestions?.length" class="mt-0.5 text-[11px] text-slate-500">
                                        Saran alias:
                                        <span class="font-mono">{{ row.suggestions.join(', ') }}</span>
                                    </p>
                                </template>
                            </td>
                            <td class="px-3 py-2 text-right whitespace-nowrap">
                                <div v-if="row.ok && row.url" class="inline-flex items-center gap-2">
                                    <button
                                        type="button"
                                        class="cursor-pointer font-medium text-slate-600 hover:text-primary"
                                        @click="copyUrl(row.url, row.index)"
                                    >
                                        {{ copiedIndex === row.index ? 'Tersalin' : 'Salin' }}
                                    </button>
                                    <button
                                        type="button"
                                        class="cursor-pointer font-medium text-primary hover:underline"
                                        @click="emit('open-qr', row.url)"
                                    >
                                        QR
                                    </button>
                                </div>
                                <span v-else class="text-slate-300">-</span>
                            </td>
                        </tr>
                    </tbody>
                </table>
            </div>
        </section>
    </div>
</template>
