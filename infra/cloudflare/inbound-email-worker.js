// Cloudflare Email Worker: receives mail sent to bills+<token>@task-code.com
// and hands the raw message to the BillTracker API, which reads it.
//
// Settings (Workers → this worker → Settings → Variables):
//   API_URL         https://api.bills.task-code.com/api/inbound/email
//   INBOUND_SECRET  (secret) same value as INBOUND_EMAIL_SECRET on the server

const MAX_BYTES = 15 * 1024 * 1024

function toBase64(buf) {
  const bytes = new Uint8Array(buf)
  let bin = ''
  const chunk = 0x8000
  for (let i = 0; i < bytes.length; i += chunk) {
    bin += String.fromCharCode.apply(null, bytes.subarray(i, i + chunk))
  }
  return btoa(bin)
}

export default {
  async email(message, env) {
    if (message.rawSize > MAX_BYTES) {
      message.setReject('Message too large')
      return
    }
    const raw = await new Response(message.raw).arrayBuffer()
    const res = await fetch(env.API_URL, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Inbound-Secret': env.INBOUND_SECRET },
      body: JSON.stringify({ to: message.to, from: message.from, raw: toBase64(raw) }),
    })
    // Unknown address: bounce, so the sender learns it is wrong. Anything
    // else is accepted quietly; a bounce could make Gmail stop forwarding.
    if (res.status === 404) message.setReject('Unknown address')
  },
}
