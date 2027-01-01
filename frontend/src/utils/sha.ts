/** SHA-1 und SHA-256 ohne crypto.subtle, das Browser nur über HTTPS anbieten. */
const rotl = (value: number, bits: number) => (value << bits) | (value >>> (32 - bits))
const rotr = (value: number, bits: number) => (value >>> bits) | (value << (32 - bits))

/** Hängt das Ende-Bit und die Länge an, wie es beide Verfahren vorschreiben. */
function padded(data: Uint8Array): DataView {
  const bytes = new Uint8Array((((data.length + 8) >> 6) + 1) * 64)
  bytes.set(data)
  bytes[data.length] = 0x80
  const view = new DataView(bytes.buffer)
  view.setUint32(bytes.length - 8, Math.floor(data.length / 0x20000000))
  view.setUint32(bytes.length - 4, (data.length << 3) >>> 0)
  return view
}

function result(state: number[]): ArrayBuffer {
  const view = new DataView(new ArrayBuffer(state.length * 4))
  state.forEach((word, index) => view.setUint32(index * 4, word >>> 0))
  return view.buffer
}

function sha1(data: Uint8Array): ArrayBuffer {
  const view = padded(data), state = [0x67452301, 0xefcdab89, 0x98badcfe, 0x10325476, 0xc3d2e1f0], w = new Int32Array(80)
  for (let offset = 0; offset < view.byteLength; offset += 64) {
    for (let i = 0; i < 16; i++) w[i] = view.getInt32(offset + i * 4)
    for (let i = 16; i < 80; i++) w[i] = rotl(w[i - 3] ^ w[i - 8] ^ w[i - 14] ^ w[i - 16], 1)
    let [a, b, c, d, e] = state
    for (let i = 0; i < 80; i++) {
      const [f, k] = i < 20 ? [(b & c) | (~b & d), 0x5a827999] : i < 40 ? [b ^ c ^ d, 0x6ed9eba1] : i < 60 ? [(b & c) | (b & d) | (c & d), 0x8f1bbcdc] : [b ^ c ^ d, 0xca62c1d6]
      const next = (rotl(a, 5) + f + e + k + w[i]) | 0
      e = d; d = c; c = rotl(b, 30); b = a; a = next
    }
    ;[a, b, c, d, e].forEach((word, i) => { state[i] = (state[i] + word) | 0 })
  }
  return result(state)
}

// Die ersten 32 Nachkommastellen der Quadrat- und Kubikwurzeln der ersten Primzahlen.
const primes: number[] = []
for (let n = 2; primes.length < 64; n++) if (primes.every(prime => n % prime)) primes.push(n)
const fraction = (value: number) => ((value - Math.floor(value)) * 0x100000000) | 0
const START = primes.slice(0, 8).map(prime => fraction(Math.sqrt(prime)))
const ROUND = primes.map(prime => fraction(Math.cbrt(prime)))

function sha256(data: Uint8Array): ArrayBuffer {
  const view = padded(data), state = [...START], w = new Int32Array(64)
  for (let offset = 0; offset < view.byteLength; offset += 64) {
    for (let i = 0; i < 16; i++) w[i] = view.getInt32(offset + i * 4)
    for (let i = 16; i < 64; i++) {
      const low = w[i - 15], high = w[i - 2]
      w[i] = w[i - 16] + (rotr(low, 7) ^ rotr(low, 18) ^ (low >>> 3)) + w[i - 7] + (rotr(high, 17) ^ rotr(high, 19) ^ (high >>> 10))
    }
    let [a, b, c, d, e, f, g, h] = state
    for (let i = 0; i < 64; i++) {
      const first = (h + (rotr(e, 6) ^ rotr(e, 11) ^ rotr(e, 25)) + ((e & f) ^ (~e & g)) + ROUND[i] + w[i]) | 0
      const second = ((rotr(a, 2) ^ rotr(a, 13) ^ rotr(a, 22)) + ((a & b) ^ (a & c) ^ (b & c))) | 0
      h = g; g = f; f = e; e = (d + first) | 0; d = c; c = b; b = a; a = (first + second) | 0
    }
    ;[a, b, c, d, e, f, g, h].forEach((word, i) => { state[i] = (state[i] + word) | 0 })
  }
  return result(state)
}

export function digest(algorithm: string, data: ArrayBuffer | ArrayBufferView): ArrayBuffer {
  const bytes = ArrayBuffer.isView(data) ? new Uint8Array(data.buffer, data.byteOffset, data.byteLength) : new Uint8Array(data)
  if (algorithm === 'SHA-1') return sha1(bytes)
  if (algorithm === 'SHA-256') return sha256(bytes)
  throw new Error(`Unbekanntes Prüfsummenverfahren: ${algorithm}`)
}
