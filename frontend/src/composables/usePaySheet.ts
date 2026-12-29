// Global controller for the "pay in 2 taps" sheet and the provider history
// panel. Both are mounted once in AppLayout; any view can open them.
import { ref } from 'vue'
import type { Bill } from '@/types'

const payBill = ref<Bill | null>(null)
const historyProviderId = ref<string | null>(null)
// Bumped after every payment made from the sheet, so views showing a
// month other than the current one can refetch.
const paidVersion = ref(0)
// Bill whose standing-order setup guide is open
const standingOrderBill = ref<Bill | null>(null)

export function usePaySheet() {
  return {
    payBill,
    historyProviderId,
    paidVersion,
    standingOrderBill,
    openStandingOrder(bill: Bill) {
      standingOrderBill.value = bill
    },
    closeStandingOrder() {
      standingOrderBill.value = null
    },
    openPay(bill: Bill) {
      historyProviderId.value = null
      payBill.value = bill
    },
    closePay() {
      payBill.value = null
    },
    openHistory(userProviderId: string) {
      payBill.value = null
      historyProviderId.value = userProviderId
    },
    closeHistory() {
      historyProviderId.value = null
    },
    markChanged() {
      paidVersion.value++
    },
  }
}
