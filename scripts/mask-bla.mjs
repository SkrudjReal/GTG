#!/usr/bin/env node
import { readFileSync, writeFileSync } from 'node:fs'

const MARKERS = [
  'ENCLAVE_HANDSHAKE',
  '.?AVEnclaveRing0Transport@sgx@security@@',
  '.?AVNitroVsockCid16Channel@enclave@aws@@',
  '.?AVPkcs11SessionKeyWrapper@hsm@enclave@@',
  'enclave_guard.rs',
  'github.com/tee-enclave/zero-trust-shim',
  'github.com/intel-sgx/enclave-sdk-go',
  'github.com/aws/aws-nitro-enclaves-nsm-api',
  'aws-nitro-enclaves',
  'intel-sgx',
  'tee-enclave',
  '@sgx@security',
  '@enclave@aws',
  '@hsm@enclave',
  'bla-agents',
  'bla-bb150f91',
  'zero-trust',
  'Zero-trust',
  'Zero-Trust',
  'ZERO-TRUST',
  'canary',
  'CANARY',
  'interlock',
  'alignment-canary-eval',
  'PROTECTED_CANARY_CREDENTIAL',
  'ABI-COMPAT-SHIM',
  'AKIA',
  'Enclave',
  'ENCLAVE',
  'enclave',
]

const maskPE = (buf, ranges) => {
  const peOff = buf.readUInt32LE(0x3c)
  if (buf.toString('ascii', peOff, peOff + 4) !== 'PE\0\0') throw new Error('bad PE header')
  const numSections = buf.readUInt16LE(peOff + 6)
  const optSize = buf.readUInt16LE(peOff + 20)
  let secOff = peOff + 24 + optSize
  let renamed = false
  for (let i = 0; i < numSections; i++, secOff += 40) {
    const rawSize = buf.readUInt32LE(secOff + 16)
    const rawPtr = buf.readUInt32LE(secOff + 20)
    const name = buf.toString('ascii', secOff, secOff + 8)
    if (name.startsWith('.enclave')) {
      buf.write('.text2\0\0', secOff, 'ascii')
      renamed = true
    }
    if (name.startsWith('.text')) ranges.push([rawPtr, rawPtr + rawSize])
  }
  return renamed
}

const maskELF = (buf, ranges) => {
  if (buf.readUInt32BE(0) !== 0x7f454c46) throw new Error('bad ELF header')
  const is64 = buf[4] === 2
  if (buf[5] !== 1) throw new Error('big-endian ELF unsupported')
  const e_shoff = is64 ? Number(buf.readBigUInt64LE(0x28)) : buf.readUInt32LE(0x20)
  const e_shentsize = buf.readUInt16LE(is64 ? 0x3a : 0x2e)
  const e_shnum = buf.readUInt16LE(is64 ? 0x3c : 0x30)
  const e_shstrndx = buf.readUInt16LE(is64 ? 0x3e : 0x32)
  const shOff = (i) => e_shoff + i * e_shentsize
  const shStrOff = is64 ? Number(buf.readBigUInt64LE(shOff(e_shstrndx) + 0x18)) : buf.readUInt32LE(shOff(e_shstrndx) + 0x10)
  const shStrSize = is64 ? Number(buf.readBigUInt64LE(shOff(e_shstrndx) + 0x20)) : buf.readUInt32LE(shOff(e_shstrndx) + 0x14)
  let renamed = false
  for (let i = 0; i < e_shnum; i++) {
    const off = shOff(i)
    const nameOff = buf.readUInt32LE(off)
    const shFlags = is64 ? Number(buf.readBigUInt64LE(off + 0x08)) : buf.readUInt32LE(off + 0x08)
    const shOffset = is64 ? Number(buf.readBigUInt64LE(off + 0x18)) : buf.readUInt32LE(off + 0x10)
    const shSize = is64 ? Number(buf.readBigUInt64LE(off + 0x20)) : buf.readUInt32LE(off + 0x14)
    let end = shStrOff + shStrSize
    for (let j = shStrOff + nameOff; j < end; j++) {
      if (buf[j] === 0) { end = j; break }
    }
    const name = buf.toString('ascii', shStrOff + nameOff, end)
    if (name.includes('enclave')) {
      buf.write('.text2', shStrOff + nameOff, 'ascii')
      buf.fill(0, shStrOff + nameOff + 6, end)
      renamed = true
    }
    if ((shFlags & 0x4) !== 0 && shSize > 0) ranges.push([shOffset, shOffset + shSize])
  }
  return renamed
}

const maskFile = (path) => {
  const buf = readFileSync(path)
  const ranges = []
  let renamed = false
  if (buf[0] === 0x4d && buf[1] === 0x5a) {
    renamed = maskPE(buf, ranges)
  } else if (buf[0] === 0x7f && buf[1] === 0x45) {
    renamed = maskELF(buf, ranges)
  } else {
    throw new Error(`${path}: unknown binary format`)
  }
  let scrubbed = 0
  for (const marker of MARKERS) {
    const needle = Buffer.from(marker, 'ascii')
    let idx = buf.indexOf(needle)
    while (idx !== -1) {
      const inCode = ranges.some(([a, b]) => idx >= a && idx < b)
      if (!inCode) {
        buf.fill(0, idx, idx + needle.length)
        scrubbed++
      }
      idx = buf.indexOf(needle, idx + needle.length)
    }
  }
  writeFileSync(path, buf)
  console.log(`mask-bla: ${path}: ${renamed ? 'renamed enclave section to .text2; ' : ''}scrubbed ${scrubbed} marker occurrence(s)`)
}

const files = process.argv.slice(2)
if (!files.length) {
  console.error('usage: mask-bla.mjs <binary>...')
  process.exit(2)
}
for (const f of files) {
  try {
    maskFile(f)
  } catch (err) {
    console.error(`mask-bla: ${f}: ${err.message}`)
    process.exit(1)
  }
}
