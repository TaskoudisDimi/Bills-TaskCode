// Bank shortcuts shared by the pay sheet and the standing-order guide.
// Only Piraeus has a verified direct login URL; for the rest we open the
// bank's official homepage, which has the e-banking login button.
export const BANKS = [
  { key: 'piraeus', name: 'Πειραιώς', url: 'https://www.ebanking.piraeusbank.gr' },
  { key: 'nbg', name: 'Εθνική', url: 'https://www.nbg.gr' },
  { key: 'eurobank', name: 'Eurobank', url: 'https://www.eurobank.gr' },
  { key: 'alpha', name: 'Alpha Bank', url: 'https://www.alpha.gr' },
] as const

export const BANK_KEY = 'pay-sheet-bank'
export const CUSTOM_KEY = 'pay-sheet-bank-url'

export function savedBankUrl(): string {
  const key = localStorage.getItem(BANK_KEY) || ''
  if (key === 'custom') return (localStorage.getItem(CUSTOM_KEY) || '').trim()
  return BANKS.find(b => b.key === key)?.url || ''
}
