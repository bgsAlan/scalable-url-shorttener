<script setup lang="ts">
import { ref } from "vue";

const model = defineModel<string>({ required: true });

withDefaults(
    defineProps<{
        id: string;
        name: string;
        autocomplete?: string;
        placeholder?: string;
        minlength?: number;
        required?: boolean;
        invalid?: boolean;
    }>(),
    {
        autocomplete: "current-password",
        placeholder: "Masukkan password",
        required: true,
        invalid: false,
    },
);

const showPassword = ref(false);

function togglePassword() {
    showPassword.value = !showPassword.value;
}
</script>

<template>
    <div class="relative">
        <input
            :id="id"
            v-model="model"
            :type="showPassword ? 'text' : 'password'"
            :name="name"
            :autocomplete="autocomplete"
            :placeholder="placeholder"
            :minlength="minlength"
            :required="required"
            :aria-invalid="invalid"
            class="form-input pr-12"
            :class="{ 'form-input-error': invalid }"
        />
        <button
            type="button"
            class="input-toggle-btn"
            :aria-pressed="showPassword"
            :aria-label="
                showPassword ? 'Sembunyikan password' : 'Tampilkan password'
            "
            @click="togglePassword"
        >
            <!-- Ikon mata terbuka saat password terlihat -->
            <svg
                v-if="showPassword"
                class="h-5 w-5"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="2"
            >
                <path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z" />
                <circle cx="12" cy="12" r="3" />
            </svg>

            <!-- Ikon mata tercoret saat password tersembunyi -->
            <svg
                v-else
                class="h-5 w-5"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="2"
            >
                <path
                    d="M17.94 17.94A10.94 10.94 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94"
                />
                <path
                    d="M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19"
                />
                <line x1="1" y1="1" x2="23" y2="23" />
            </svg>
        </button>
    </div>
</template>
