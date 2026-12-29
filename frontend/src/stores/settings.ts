import { defineStore } from 'pinia'
import { ref } from 'vue'
import api from '@/api/client'
import { activeCurrency } from '@/utils/format'

export interface UserSettings {
  notif_enabled: boolean
  notif_days: number
  currency: string
  budget_limits?: Record<string, number>
  pay_day?: number
  price_alerts?: boolean | null
  standing_order_alerts?: boolean | null
}

export const useSettingsStore = defineStore('settings', () => {
  const notifEnabled = ref(false)
  const notifDays = ref(3)
  const currency = ref('EUR')
  const budgetLimits = ref<Record<string, number>>({})
  const payDay = ref(0) // 1–31, 0 = not set
  const priceAlerts = ref(true)
  const standingOrderAlerts = ref(true)
  const loaded = ref(false)
  const loading = ref(false)

  async function fetchSettings() {
    loading.value = true
    try {
      const { data } = await api.get<UserSettings>('/settings')
      notifEnabled.value = data.notif_enabled
      notifDays.value = data.notif_days
      currency.value = data.currency || 'EUR'
      activeCurrency.value = data.currency || 'EUR'
      budgetLimits.value = data.budget_limits ?? {}
      payDay.value = data.pay_day ?? 0
      priceAlerts.value = data.price_alerts !== false
      standingOrderAlerts.value = data.standing_order_alerts !== false
      loaded.value = true
    } finally {
      loading.value = false
    }
  }

  async function saveSettings() {
    await api.put('/settings', {
      notif_enabled: notifEnabled.value,
      notif_days: notifDays.value,
      currency: currency.value,
      budget_limits: budgetLimits.value,
      pay_day: payDay.value,
      price_alerts: priceAlerts.value,
      standing_order_alerts: standingOrderAlerts.value,
    })
    activeCurrency.value = currency.value
  }

  async function deleteAccount() {
    await api.delete('/account')
  }

  return { notifEnabled, notifDays, currency, budgetLimits, payDay, priceAlerts, standingOrderAlerts, loaded, loading, fetchSettings, saveSettings, deleteAccount }
})
