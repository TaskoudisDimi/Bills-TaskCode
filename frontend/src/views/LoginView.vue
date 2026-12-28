<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { sendPasswordResetEmail } from 'firebase/auth'
import { auth as firebaseAuth } from '@/firebase'
import { useLocale } from '@/composables/useLocale'

const router = useRouter()
const auth = useAuthStore()
const { t } = useLocale()

const email = ref('')
const password = ref('')
const error = ref('')
const loading = ref(false)
const googleLoading = ref(false)

async function loginGoogle() {
  googleLoading.value = true
  error.value = ''
  try {
    await auth.loginWithGoogle()
    router.push({ name: 'dashboard' })
  } catch {
    error.value = t('login.error_google')
  } finally {
    googleLoading.value = false
  }
}

const showReset = ref(false)
const resetEmail = ref('')
const resetLoading = ref(false)
const resetError = ref('')
const resetSent = ref(false)

async function submit() {
  error.value = ''
  loading.value = true
  try {
    await auth.login(email.value, password.value)
    router.push({ name: 'dashboard' })
  } catch {
    error.value = t('login.error_login')
  } finally {
    loading.value = false
  }
}

function openReset() {
  resetEmail.value = email.value
  resetError.value = ''
  resetSent.value = false
  showReset.value = true
}

async function sendReset() {
  if (!resetEmail.value) return
  resetLoading.value = true
  resetError.value = ''
  try {
    await sendPasswordResetEmail(firebaseAuth, resetEmail.value)
    resetSent.value = true
  } catch {
    resetError.value = t('login.error_no_account')
  } finally {
    resetLoading.value = false
  }
}
</script>

<template>
  <div class="min-h-screen bg-panel flex flex-col items-center justify-center px-4 py-12 relative overflow-hidden">
    <div class="absolute -top-32 left-1/2 -translate-x-1/2 w-[700px] h-[360px] bg-accent-950/50 rounded-full blur-3xl pointer-events-none" aria-hidden="true" />

    <div class="relative w-full max-w-[360px]">
      <!-- Logo -->
      <div class="flex flex-col items-center mb-8">
        <div class="w-12 h-12 bg-gradient-to-br from-accent-500 to-accent2-600 rounded-2xl flex items-center justify-center mb-3 shadow-xl shadow-accent-600/30">
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="white" class="w-6 h-6">
            <path stroke-linecap="round" stroke-linejoin="round" d="M19.5 14.25v-2.625a3.375 3.375 0 0 0-3.375-3.375h-1.5A1.125 1.125 0 0 1 13.5 7.125v-1.5a3.375 3.375 0 0 0-3.375-3.375H8.25m0 12.75h7.5m-7.5 3H12M10.5 2.25H5.625c-.621 0-1.125.504-1.125 1.125v17.25c0 .621.504 1.125 1.125 1.125h12.75c.621 0 1.125-.504 1.125-1.125V11.25a9 9 0 0 0-9-9Z"/>
          </svg>
        </div>
        <h1 class="text-xl font-black text-white tracking-tight">BillTracker</h1>
        <p class="text-xs text-gray-500 mt-1">{{ t('login.subtitle') }}</p>
      </div>

      <!-- Card -->
      <div class="bg-surface border border-white/[0.06] rounded-2xl p-7 shadow-2xl">
        <h2 class="text-base font-semibold text-white mb-5">{{ t('login.title') }}</h2>

        <!-- Google -->
        <button
          type="button"
          @click="loginGoogle"
          :disabled="googleLoading || loading"
          class="w-full flex items-center justify-center gap-2.5 px-4 py-2.5 rounded-xl border border-white/[0.08] bg-white/[0.06] hover:bg-white/[0.04] text-sm font-medium text-gray-200 transition-colors disabled:opacity-55 mb-5"
        >
          <svg viewBox="0 0 24 24" class="w-4 h-4 shrink-0">
            <path fill="#4285F4" d="M22.56 12.25c0-.78-.07-1.53-.2-2.25H12v4.26h5.92c-.26 1.37-1.04 2.53-2.21 3.31v2.77h3.57c2.08-1.92 3.28-4.74 3.28-8.09z"/>
            <path fill="#34A853" d="M12 23c2.97 0 5.46-.98 7.28-2.66l-3.57-2.77c-.98.66-2.23 1.06-3.71 1.06-2.86 0-5.29-1.93-6.16-4.53H2.18v2.84C3.99 20.53 7.7 23 12 23z"/>
            <path fill="#FBBC05" d="M5.84 14.09c-.22-.66-.35-1.36-.35-2.09s.13-1.43.35-2.09V7.07H2.18C1.43 8.55 1 10.22 1 12s.43 3.45 1.18 4.93l2.85-2.22.81-.62z"/>
            <path fill="#EA4335" d="M12 5.38c1.62 0 3.06.56 4.21 1.64l3.15-3.15C17.45 2.09 14.97 1 12 1 7.7 1 3.99 3.47 2.18 7.07l3.66 2.84c.87-2.6 3.3-4.53 6.16-4.53z"/>
          </svg>
          {{ googleLoading ? t('login.google_loading') : t('login.google') }}
        </button>

        <div class="flex items-center gap-3 mb-5">
          <div class="flex-1 h-px bg-white/[0.04]" />
          <span class="text-xs text-gray-600">{{ t('login.or_email') }}</span>
          <div class="flex-1 h-px bg-white/[0.04]" />
        </div>

        <form @submit.prevent="submit" class="space-y-4">
          <div>
            <label class="block text-xs font-medium text-gray-400 mb-1.5 tracking-wide">{{ t('login.email') }}</label>
            <input
              v-model="email"
              type="email"
              required
              autofocus
              class="w-full px-3.5 py-2.5 rounded-xl border text-sm focus:outline-none focus:ring-2 focus:ring-accent-500 focus:border-transparent transition-all"
              placeholder="you@example.com"
            />
          </div>

          <div>
            <div class="flex items-center justify-between mb-1.5">
              <label class="text-xs font-medium text-gray-400 tracking-wide">{{ t('login.password') }}</label>
              <button type="button" @click="openReset" class="text-xs text-accent-400 hover:text-accent-300 transition-colors">
                {{ t('login.forgot') }}
              </button>
            </div>
            <input
              v-model="password"
              type="password"
              required
              class="w-full px-3.5 py-2.5 rounded-xl border text-sm focus:outline-none focus:ring-2 focus:ring-accent-500 focus:border-transparent transition-all"
              placeholder="••••••••"
            />
          </div>

          <div v-if="error" class="flex items-start gap-2.5 text-sm text-red-400 bg-red-500/8 border border-red-500/20 rounded-xl px-3.5 py-2.5">
            <svg class="w-4 h-4 mt-0.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor">
              <path stroke-linecap="round" stroke-linejoin="round" d="M12 9v3.75m9-.75a9 9 0 1 1-18 0 9 9 0 0 1 18 0Zm-9 3.75h.008v.008H12v-.008Z" />
            </svg>
            {{ error }}
          </div>

          <button
            type="submit"
            :disabled="loading"
            class="w-full bg-gradient-to-r from-accent-600 to-accent2-600 hover:from-accent-500 hover:to-accent2-500 disabled:opacity-55 text-white font-bold py-2.5 rounded-xl transition-all text-sm shadow-lg shadow-accent-900/30 mt-1"
          >
            {{ loading ? t('login.submitting') : t('login.submit') }}
          </button>
        </form>

        <p class="text-center text-sm text-gray-500 mt-6">
          {{ t('login.no_account') }}
          <RouterLink to="/register" class="text-accent-400 hover:text-accent-300 font-medium transition-colors">{{ t('login.register_link') }}</RouterLink>
        </p>
      </div>
    </div>

    <!-- Password reset modal -->
    <div v-if="showReset" class="fixed inset-0 bg-black/70 backdrop-blur-sm flex items-center justify-center z-50 px-4">
      <div class="bg-surface border border-white/[0.06] rounded-2xl shadow-2xl w-full max-w-sm p-6">
        <div v-if="resetSent" class="text-center py-4">
          <div class="w-14 h-14 bg-green-500/10 border border-green-500/20 rounded-2xl flex items-center justify-center mx-auto mb-4">
            <svg class="w-7 h-7 text-green-400" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor">
              <path stroke-linecap="round" stroke-linejoin="round" d="M21.75 6.75v10.5a2.25 2.25 0 0 1-2.25 2.25h-15a2.25 2.25 0 0 1-2.25-2.25V6.75m19.5 0A2.25 2.25 0 0 0 19.5 4.5h-15a2.25 2.25 0 0 0-2.25 2.25m19.5 0v.243a2.25 2.25 0 0 1-1.07 1.916l-7.5 4.615a2.25 2.25 0 0 1-2.36 0L3.32 8.91a2.25 2.25 0 0 1-1.07-1.916V6.75" />
            </svg>
          </div>
          <p class="text-sm font-semibold text-white">{{ t('login.reset_sent_title') }}</p>
          <p class="text-xs text-gray-400 mt-1">{{ t('login.reset_sent_desc') }}</p>
          <button @click="showReset = false"
            class="mt-5 w-full bg-accent-600 hover:bg-accent-500 text-white text-sm font-medium py-2.5 rounded-xl transition-colors">
            {{ t('login.ok') }}
          </button>
        </div>

        <template v-else>
          <h3 class="text-base font-semibold text-white mb-1">{{ t('login.reset_title') }}</h3>
          <p class="text-sm text-gray-400 mb-4">{{ t('login.reset_desc') }}</p>
          <div class="space-y-3">
            <input
              v-model="resetEmail"
              type="email"
              required
              autofocus
              class="w-full px-3.5 py-2.5 rounded-xl border text-sm focus:outline-none focus:ring-2 focus:ring-accent-500 focus:border-transparent transition-all"
              placeholder="you@example.com"
            />
            <p v-if="resetError" class="text-sm text-red-400">{{ resetError }}</p>
            <div class="flex gap-3">
              <button @click="showReset = false"
                class="flex-1 px-4 py-2.5 rounded-xl border border-white/[0.08] text-sm font-medium text-gray-300 hover:bg-white/[0.04] transition-colors">
                {{ t('common.cancel') }}
              </button>
              <button @click="sendReset" :disabled="resetLoading || !resetEmail"
                class="flex-1 px-4 py-2.5 rounded-xl bg-accent-600 hover:bg-accent-500 disabled:opacity-55 text-white text-sm font-medium transition-colors">
                {{ resetLoading ? t('login.reset_sending') : t('login.reset_send') }}
              </button>
            </div>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>
