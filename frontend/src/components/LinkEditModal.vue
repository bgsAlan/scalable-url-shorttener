<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
    ApiError,
    listDomainsApi,
    updateShortUrlApi,
    type CustomDomainItem,
    type RedirectCode,
    type ShortUrlItem,
    type UpdateShortUrlPayload,
} from '../lib/api'
import {
    DEFAULT_REDIRECT_CODE,
    MAX_ALIAS_LENGTH,
    REDIRECT_CODE_OPTIONS,
    parseTagsInput,
    toDatetimeLocalValue,
    validateAliasFormat,
    validateExpirationInput,
    validateLinkPasswordInput,
    validateOriginalUrl,
} from '../lib/shortener'

type PasswordMode = 'keep' | 'set' | 'remove'

const props = defineProps<{
    link: ShortUrlItem
}>()

const emit = defineEmits<{
    close: []
    updated: [item: ShortUrlItem]
    success: [message: string]
}>()

const originalUrl = ref(props.link.originalUrl)
const customAlias = ref(props.link.code)
const redirectCode = ref<RedirectCode>(props.link.redirectCode || DEFAULT_REDIRECT_CODE)
const expirationInput = ref(toDatetimeLocalValue(props.link.expiresAt))
const clearExpiration = ref(false)
const tagsInput = ref((props.link.tags ?? []).map((t) => t.name).join(', '))
const domainId = ref(props.link.domainId ?? '')
const domains = ref<CustomDomainItem[]>([])

const verifiedDomains = computed(() =>
    domains.value.filter((d) => d.status === 'verified'),
)

const passwordMode = ref<PasswordMode>('keep')
const newPassword = ref('')
const showNewPassword = ref(false)

const submitting = ref(false)
const formError = ref('')
const fieldErrors = ref<Record<string, string>>({})
const aliasSuggestions = ref<string[]>([])

const initialExpirationLocal = computed(() => toDatetimeLocalValue(props.link.expiresAt))

const hasChanges = computed(() => {
    const urlChanged = originalUrl.value.trim() !== props.link.originalUrl
    const aliasChanged = customAlias.value.trim() !== props.link.code
    const redirectChanged =
        redirectCode.value !== (props.link.redirectCode || DEFAULT_REDIRECT_CODE)
    const expChanged =
        clearExpiration.value
            ? Boolean(props.link.expiresAt)
            : expirationInput.value.trim() !== initialExpirationLocal.value
    const pwChanged = passwordMode.value === 'set' || passwordMode.value === 'remove'
    const initialTags = (props.link.tags ?? []).map((t) => t.name).join(', ')
    const tagsChanged = tagsInput.value.trim() !== initialTags.trim()
    const domainChanged = domainId.value !== (props.link.domainId ?? '')
    return urlChanged || aliasChanged || redirectChanged || expChanged || pwChanged || tagsChanged || domainChanged
})

function resetFromProp(item: ShortUrlItem) {
    originalUrl.value = item.originalUrl
    customAlias.value = item.code
    redirectCode.value = item.redirectCode || DEFAULT_REDIRECT_CODE
    expirationInput.value = toDatetimeLocalValue(item.expiresAt)
    clearExpiration.value = false
    tagsInput.value = (item.tags ?? []).map((t) => t.name).join(', ')
    domainId.value = item.domainId ?? ''
    passwordMode.value = 'keep'
    newPassword.value = ''
    showNewPassword.value = false
    formError.value = ''
    fieldErrors.value = {}
    aliasSuggestions.value = []
}

function clearFeedback() {
    formError.value = ''
    fieldErrors.value = {}
    aliasSuggestions.value = []
}

function markPermanent() {
    clearFeedback()
    expirationInput.value = ''
    clearExpiration.value = true
}

function applySuggestion(alias: string) {
    customAlias.value = alias
    clearFeedback()
}

async function handleSubmit() {
    clearFeedback()

    const payload: UpdateShortUrlPayload = {}
    const errors: Record<string, string> = {}

    const trimmedUrl = originalUrl.value.trim()
    if (trimmedUrl !== props.link.originalUrl) {
        const urlCheck = validateOriginalUrl(trimmedUrl)
        if (!urlCheck.valid) {
            errors.originalUrl = urlCheck.error
        } else {
            payload.originalUrl = trimmedUrl
        }
    }

    const trimmedAlias = customAlias.value.trim()
    if (trimmedAlias !== props.link.code) {
        if (!trimmedAlias) {
            errors.customAlias = 'Custom alias tidak boleh kosong.'
        } else {
            const aliasCheck = validateAliasFormat(trimmedAlias)
            if (!aliasCheck.valid) {
                errors.customAlias = aliasCheck.error
            } else {
                payload.customAlias = aliasCheck.normalizedAlias
            }
        }
    }

    const initialRedirect = props.link.redirectCode || DEFAULT_REDIRECT_CODE
    if (redirectCode.value !== initialRedirect) {
        payload.redirectCode = redirectCode.value
    }

    if (clearExpiration.value) {
        if (props.link.expiresAt) {
            payload.expiresAt = null
        }
    } else if (expirationInput.value.trim() !== initialExpirationLocal.value) {
        if (!expirationInput.value.trim()) {
            payload.expiresAt = null
        } else {
            const expCheck = validateExpirationInput(expirationInput.value)
            if (!expCheck.valid) {
                errors.expiresAt = expCheck.error
            } else {
                payload.expiresAt = expCheck.iso
            }
        }
    }

    if (passwordMode.value === 'remove') {
        payload.password = null
    } else if (passwordMode.value === 'set') {
        if (!newPassword.value.trim()) {
            errors.password = 'Masukkan password baru minimal 4 karakter.'
        } else {
            const pwCheck = validateLinkPasswordInput(newPassword.value)
            if (!pwCheck.valid) {
                errors.password = pwCheck.error
            } else {
                payload.password = pwCheck.value
            }
        }
    }

    const initialTags = (props.link.tags ?? []).map((t) => t.name).join(', ')
    if (tagsInput.value.trim() !== initialTags.trim()) {
        payload.tags = parseTagsInput(tagsInput.value)
    }

    if (domainId.value !== (props.link.domainId ?? '')) {
        payload.domainId = domainId.value || null
    }

    if (Object.keys(errors).length > 0) {
        fieldErrors.value = errors
        formError.value =
            Object.values(errors)[0] ?? 'Periksa kembali input perubahan Anda.'
        return
    }

    if (Object.keys(payload).length === 0) {
        formError.value = 'Tidak ada perubahan untuk disimpan.'
        return
    }

    submitting.value = true
    try {
        const res = await updateShortUrlApi(props.link.id, payload)
        emit('updated', res.url)
        emit('success', `${res.message} (/s/${res.url.code})`)
        emit('close')
    } catch (err) {
        if (err instanceof ApiError) {
            formError.value = err.message
            fieldErrors.value = err.fields ?? {}
            if (err.suggestions && err.suggestions.length > 0) {
                aliasSuggestions.value = err.suggestions
            }
        } else {
            formError.value = 'Gagal memperbarui short URL.'
        }
    } finally {
        submitting.value = false
    }
}

function handleKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape' && !submitting.value) {
        emit('close')
    }
}

watch(
    () => props.link,
    (next) => resetFromProp(next),
)

watch(expirationInput, (val) => {
    if (val.trim()) clearExpiration.value = false
})

onMounted(() => {
    window.addEventListener('keydown', handleKeydown)
    void listDomainsApi()
        .then((res) => {
            domains.value = res.domains
        })
        .catch(() => {
            domains.value = []
        })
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
        aria-labelledby="link-edit-title"
        @click.self="!submitting && emit('close')"
    >
        <form
            novalidate
            class="w-full max-w-xl overflow-hidden rounded-2xl border border-slate-200 bg-surface shadow-2xl"
            @submit.prevent="handleSubmit"
        >
            <!-- Header -->
            <div class="flex items-start justify-between gap-3 border-b border-slate-200 px-5 py-4">
                <div class="min-w-0">
                    <h3 id="link-edit-title" class="text-base font-semibold text-slate-900">
                        Edit Tautan
                    </h3>
                    <p class="mt-0.5 truncate font-mono text-xs text-primary">
                        /s/{{ link.code }}
                    </p>
                </div>
                <button
                    type="button"
                    class="cursor-pointer rounded-lg p-1.5 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700 disabled:opacity-50"
                    aria-label="Tutup form edit tautan"
                    :disabled="submitting"
                    @click="emit('close')"
                >
                    <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <path d="M18 6 6 18" />
                        <path d="m6 6 12 12" />
                    </svg>
                </button>
            </div>

            <!-- Body -->
            <div class="max-h-[72vh] space-y-4 overflow-y-auto px-5 py-4">
                <div v-if="formError" role="alert" class="alert alert-error mb-0">
                    {{ formError }}
                </div>

                <!-- Original URL -->
                <div>
                    <label for="edit-original-url" class="form-label text-xs">
                        URL Tujuan
                    </label>
                    <input
                        id="edit-original-url"
                        v-model="originalUrl"
                        type="url"
                        placeholder="https://contoh.com/halaman"
                        class="form-input text-xs"
                        :class="fieldErrors.originalUrl ? 'form-input-error' : ''"
                        @input="clearFeedback"
                    />
                    <p v-if="fieldErrors.originalUrl" class="form-error-text">
                        {{ fieldErrors.originalUrl }}
                    </p>
                </div>

                <!-- Custom Alias & Redirect Code -->
                <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
                    <div>
                        <label for="edit-custom-alias" class="form-label text-xs">
                            Short Code / Alias
                        </label>
                        <input
                            id="edit-custom-alias"
                            v-model="customAlias"
                            type="text"
                            :maxlength="MAX_ALIAS_LENGTH"
                            placeholder="promo-2026"
                            class="form-input font-mono text-xs"
                            :class="fieldErrors.customAlias ? 'form-input-error' : ''"
                            @input="clearFeedback"
                        />
                        <p v-if="fieldErrors.customAlias" class="form-error-text">
                            {{ fieldErrors.customAlias }}
                        </p>
                    </div>

                    <div>
                        <label for="edit-redirect-code" class="form-label text-xs">
                            Kode HTTP Redirect
                        </label>
                        <select
                            id="edit-redirect-code"
                            v-model.number="redirectCode"
                            class="form-input text-xs"
                            @change="clearFeedback"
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
                </div>

                <!-- Alias suggestions on 409 collision -->
                <div
                    v-if="aliasSuggestions.length > 0"
                    class="rounded-lg border border-amber-200 bg-amber-50/70 p-2.5 text-xs"
                >
                    <p class="font-medium text-amber-800">Alias alternatif yang tersedia:</p>
                    <div class="mt-1.5 flex flex-wrap gap-1.5">
                        <button
                            v-for="suggestion in aliasSuggestions"
                            :key="suggestion"
                            type="button"
                            class="cursor-pointer rounded-md border border-amber-300 bg-surface px-2 py-0.5 font-mono text-[11px] font-medium text-amber-900 hover:bg-amber-100"
                            @click="applySuggestion(suggestion)"
                        >
                            {{ suggestion }}
                        </button>
                    </div>
                </div>

                <!-- Expiration -->
                <div>
                    <div class="mb-1.5 flex items-center justify-between gap-2">
                        <label for="edit-expiration" class="text-xs font-medium text-slate-700">
                            Waktu Kedaluwarsa
                        </label>
                        <button
                            v-if="link.expiresAt || expirationInput"
                            type="button"
                            class="cursor-pointer text-[11px] font-medium text-primary hover:underline"
                            @click="markPermanent"
                        >
                            Jadikan Permanen
                        </button>
                    </div>
                    <input
                        id="edit-expiration"
                        v-model="expirationInput"
                        type="datetime-local"
                        class="form-input text-xs"
                        :class="fieldErrors.expiresAt ? 'form-input-error' : ''"
                        @input="clearFeedback"
                    />
                    <p v-if="clearExpiration" class="mt-1 text-[11px] text-emerald-700">
                        Akan disimpan sebagai tautan permanen (tanpa kedaluwarsa).
                    </p>
                    <p v-if="fieldErrors.expiresAt" class="form-error-text">
                        {{ fieldErrors.expiresAt }}
                    </p>
                </div>

                <!-- Password Mode -->
                <div class="space-y-2 rounded-xl border border-slate-200 bg-slate-50/70 p-3">
                    <p class="text-xs font-medium text-slate-700">
                        Keamanan Password
                        <span class="ml-1 font-normal text-slate-500">
                            ({{ link.hasPassword ? 'saat ini dilindungi' : 'saat ini publik' }})
                        </span>
                    </p>
                    <div class="flex flex-wrap gap-2 text-xs">
                        <button
                            type="button"
                            class="cursor-pointer rounded-lg border px-2.5 py-1 font-medium transition"
                            :class="
                                passwordMode === 'keep'
                                    ? 'border-primary bg-primary/10 text-primary'
                                    : 'border-slate-200 bg-surface text-slate-600 hover:bg-slate-100'
                            "
                            @click="passwordMode = 'keep'; clearFeedback()"
                        >
                            Biarkan
                        </button>
                        <button
                            type="button"
                            class="cursor-pointer rounded-lg border px-2.5 py-1 font-medium transition"
                            :class="
                                passwordMode === 'set'
                                    ? 'border-primary bg-primary/10 text-primary'
                                    : 'border-slate-200 bg-surface text-slate-600 hover:bg-slate-100'
                            "
                            @click="passwordMode = 'set'; clearFeedback()"
                        >
                            {{ link.hasPassword ? 'Ganti Password' : 'Tambah Password' }}
                        </button>
                        <button
                            v-if="link.hasPassword"
                            type="button"
                            class="cursor-pointer rounded-lg border px-2.5 py-1 font-medium transition"
                            :class="
                                passwordMode === 'remove'
                                    ? 'border-red-300 bg-red-50 text-red-700'
                                    : 'border-slate-200 bg-surface text-slate-600 hover:bg-slate-100'
                            "
                            @click="passwordMode = 'remove'; newPassword = ''; clearFeedback()"
                        >
                            Hapus Password
                        </button>
                    </div>

                    <div v-if="passwordMode === 'set'" class="relative pt-1">
                        <input
                            id="edit-link-password"
                            v-model="newPassword"
                            :type="showNewPassword ? 'text' : 'password'"
                            autocomplete="new-password"
                            placeholder="Password baru (min. 4 karakter)"
                            class="form-input bg-surface pr-16 text-xs"
                            :class="fieldErrors.password ? 'form-input-error' : ''"
                            @input="clearFeedback"
                        />
                        <button
                            type="button"
                            class="input-toggle-btn pt-1"
                            @click="showNewPassword = !showNewPassword"
                        >
                            {{ showNewPassword ? 'Tutup' : 'Lihat' }}
                        </button>
                    </div>
                    <p v-else-if="passwordMode === 'remove'" class="text-[11px] text-amber-700">
                        Password akan dihapus sehingga tautan menjadi publik.
                    </p>
                    <p v-if="fieldErrors.password" class="form-error-text">
                        {{ fieldErrors.password }}
                    </p>
                </div>

                <!-- Tags & Custom Domain -->
                <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
                    <div>
                        <label for="edit-tags" class="form-label text-xs">
                            Tag (pisahkan dengan koma)
                        </label>
                        <input
                            id="edit-tags"
                            v-model="tagsInput"
                            type="text"
                            placeholder="promo, marketing"
                            class="form-input text-xs"
                            :class="fieldErrors.tags ? 'form-input-error' : ''"
                            @input="clearFeedback"
                        />
                        <p v-if="fieldErrors.tags" class="form-error-text">
                            {{ fieldErrors.tags }}
                        </p>
                    </div>

                    <div>
                        <label for="edit-domain" class="form-label text-xs">
                            Custom Domain
                        </label>
                        <select
                            id="edit-domain"
                            v-model="domainId"
                            class="form-input text-xs"
                            :class="fieldErrors.domainId ? 'form-input-error' : ''"
                            @change="clearFeedback"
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
                        <p v-if="fieldErrors.domainId" class="form-error-text">
                            {{ fieldErrors.domainId }}
                        </p>
                    </div>
                </div>
            </div>

            <!-- Footer -->
            <div class="flex items-center justify-end gap-2 border-t border-slate-200 bg-slate-50/70 px-5 py-3">
                <button
                    type="button"
                    class="btn-secondary w-auto px-4 py-1.5 text-xs"
                    :disabled="submitting"
                    @click="emit('close')"
                >
                    Batal
                </button>
                <button
                    type="submit"
                    class="btn-primary w-auto px-4 py-1.5 text-xs"
                    :disabled="submitting || !hasChanges"
                >
                    {{ submitting ? 'Menyimpan...' : 'Simpan Perubahan' }}
                </button>
            </div>
        </form>
    </div>
</template>
