<script setup lang="ts">
import { reactive, ref } from 'vue'
import { ApiError, submitAbuseReportApi } from '../lib/api'

const emit = defineEmits<{
    close: []
}>()

const form = reactive({
    code: '',
    reason: 'phishing',
    details: '',
    reporterEmail: '',
})

const submitting = ref(false)
const error = ref('')
const success = ref('')

async function handleSubmit() {
    error.value = ''
    success.value = ''
    if (!form.code.trim()) {
        error.value = 'Masukkan kode atau URL short link yang ingin dilaporkan.'
        return
    }
    submitting.value = true
    try {
        const res = await submitAbuseReportApi({
            code: form.code.trim(),
            reason: form.reason,
            details: form.details.trim(),
            reporterEmail: form.reporterEmail.trim(),
        })
        success.value = res.message
        form.code = ''
        form.details = ''
        form.reporterEmail = ''
    } catch (err) {
        error.value = err instanceof ApiError ? err.message : 'Gagal mengirim laporan.'
    } finally {
        submitting.value = false
    }
}
</script>

<template>
    <div class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4 backdrop-blur-xs" role="dialog" aria-modal="true" @click.self="emit('close')">
        <div class="w-full max-w-md rounded-3xl border border-slate-200 bg-white p-6 shadow-2xl">
            <div class="mb-4 flex items-start justify-between gap-2">
                <div>
                    <h3 class="text-base font-bold text-slate-900">Laporkan Tautan Berbahaya</h3>
                    <p class="mt-0.5 text-xs text-slate-500">Bantu kami menjaga keamanan dari phishing, malware, atau spam.</p>
                </div>
                <button type="button" class="cursor-pointer rounded-lg p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700" @click="emit('close')">✕</button>
            </div>

            <div v-if="error" class="alert alert-error text-xs">{{ error }}</div>
            <div v-if="success" class="alert alert-success text-xs">{{ success }}</div>

            <form class="space-y-3.5" @submit.prevent="handleSubmit">
                <div>
                    <label class="form-label">Short Link / Kode</label>
                    <input v-model="form.code" type="text" placeholder="Contoh: abc123 atau https://.../s/abc123" class="form-input py-2 text-xs" />
                </div>
                <div>
                    <label class="form-label">Kategori</label>
                    <select v-model="form.reason" class="form-input py-2 text-xs">
                        <option value="phishing">Phishing</option>
                        <option value="malware">Malware</option>
                        <option value="spam">Spam</option>
                        <option value="scam">Penipuan (Scam)</option>
                        <option value="copyright">Pelanggaran Hak Cipta</option>
                        <option value="other">Lainnya</option>
                    </select>
                </div>
                <div>
                    <label class="form-label">Keterangan (Opsional)</label>
                    <textarea v-model="form.details" rows="3" placeholder="Jelaskan singkat mengapa tautan ini berbahaya..." class="form-input py-2 text-xs" />
                </div>
                <div>
                    <label class="form-label">Email Pelapor (Opsional)</label>
                    <input v-model="form.reporterEmail" type="email" placeholder="email@domain.com" class="form-input py-2 text-xs" />
                </div>
                <div class="flex justify-end gap-2 pt-2">
                    <button type="button" class="btn-secondary w-auto px-4 py-2 text-xs" @click="emit('close')">Tutup</button>
                    <button type="submit" class="btn-danger w-auto px-4 py-2 text-xs" :disabled="submitting">
                        {{ submitting ? 'Mengirim...' : 'Kirim Laporan' }}
                    </button>
                </div>
            </form>
        </div>
    </div>
</template>
