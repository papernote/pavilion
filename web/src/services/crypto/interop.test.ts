import { expect, it } from 'vitest'
import { concat, fromBase64Url, randomBytes, toBase64Url, utf8 } from './bytes'
import {
  chunkRange,
  contentLayout,
  decryptContent,
  encryptChunk,
  sealManifest,
  type EncryptedChunk,
} from './content'
import { newId } from './contexts'
import { openEnvelope, sealEnvelope } from './envelope'
import { openHpke, sealHpke } from './hpke'
import { generateAccountPrivateKey, importAccountKeyPair } from './keyPairs'
import { assertKeyLength, generateContentKey, generateNodeKey, importAesKey } from './keys'
import { deriveMaster, newKdf } from './password'
import { nodeFiles } from './testing/nodeFiles'
import {
  buildContext,
  deviceFromPrivateKey,
  MemorySink,
  patternBytes,
  type ContextArgs,
  type Interop,
} from './testing/vectors'
import { openMetadata, sealMetadata } from './vault'

const b64 = fromBase64Url

async function produce(): Promise<Interop> {
  const passwords = await Promise.all(
    ['random ascii password', 'Ｆｕｌｌ ﬁ é zażółć 🗝'].map(async (password) => {
      const kdf = newKdf()
      const master = toBase64Url(await deriveMaster(password, kdf))
      return { name: password, password, salt: kdf.salt, m: kdf.m, t: kdf.t, p: kdf.p, master }
    }),
  )

  const symmetric: ContextArgs[] = [
    { kind: 'vault-key/password', user_id: newId(), vault_version: 1 },
    { kind: 'vault-key/recovery', user_id: newId(), vault_version: 123456 },
    { kind: 'account-key', user_id: newId() },
    { kind: 'node-key', user_id: newId(), node_id: newId() },
    { kind: 'node-meta', node_id: newId() },
    { kind: 'content-key', node_id: newId(), content_id: newId() },
    { kind: 'link', share_id: newId() },
    { kind: 'link-password', share_id: newId() },
    { kind: 'share-owner', user_id: newId(), share_id: newId() },
    { kind: 'share-item', share_id: newId(), node_id: newId() },
  ]
  const envelopes = await Promise.all(
    symmetric.map(async (args) => {
      const key = randomBytes(32)
      const context = buildContext(args)
      const plaintext = args.kind === 'account-key' ? await generateAccountPrivateKey() : randomBytes(32)
      const aes = await importAesKey(assertKeyLength(key))
      const envelope = await sealEnvelope(aes, utf8(context), plaintext)
      return {
        name: args.kind,
        key: toBase64Url(key),
        context_args: args,
        context,
        plaintext: toBase64Url(plaintext),
        envelope: toBase64Url(envelope),
      }
    }),
  )

  const asymmetric: ContextArgs[] = [
    { kind: 'device', user_id: newId(), device_id: newId(), vault_version: 2 },
    {
      kind: 'share',
      share_id: newId(),
      owner_id: newId(),
      recipient_id: newId(),
    },
  ]
  const hpke = await Promise.all(
    asymmetric.map(async (args) => {
      const [senderPrivate, recipientPrivate] = [
        await generateAccountPrivateKey(),
        await generateAccountPrivateKey(),
      ]
      const sender = await importAccountKeyPair(senderPrivate)
      const recipient = await importAccountKeyPair(recipientPrivate)
      const context = buildContext(args)
      const plaintext = randomBytes(32)
      const envelope = await sealHpke(sender, recipient.publicKey, context, plaintext)
      return {
        name: args.kind,
        recipient_private: toBase64Url(recipientPrivate),
        recipient_public: toBase64Url(recipient.publicKey),
        sender_private: toBase64Url(senderPrivate),
        sender_public: toBase64Url(sender.publicKey),
        context_args: args,
        context,
        plaintext: toBase64Url(plaintext),
        envelope: toBase64Url(envelope),
      }
    }),
  )

  const metadata = await Promise.all(
    [
      {
        name: 'Żółć <a>&"\\ \u2028 🗂.txt',
        mime: 'text/plain',
        size: 2 ** 44,
        modified: 1767000000123,
        description: 'line\nbreak',
      },
      { name: '🗂'.repeat(255) },
    ].map(async (fields, index) => {
      const [nodeId, nodeKey] = [newId(), generateNodeKey()]
      return {
        name: `metadata ${index}`,
        node_id: nodeId,
        node_key: toBase64Url(nodeKey),
        envelope: toBase64Url(await sealMetadata(nodeKey, fields, nodeId)),
        fields,
      }
    }),
  )

  const contents = await Promise.all(
    [0, 1, 65536, 131073].map(async (size) => {
      const key = generateContentKey()
      const layout = contentLayout(newId(), size, 65536)
      const plaintext = patternBytes(size)
      const chunks: EncryptedChunk[] = []
      for (let index = 0; index < layout.chunkCount; index++) {
        const { start, end } = chunkRange(layout, index)
        chunks.push(await encryptChunk(key, layout, index, plaintext.slice(start, end)))
      }
      const { envelope } = await sealManifest(key, layout, chunks.map((chunk) => chunk.hash))
      return {
        name: `${size} bytes`,
        content_id: layout.contentId,
        content_key: toBase64Url(key),
        chunk_size: layout.chunkSize,
        chunk_count: layout.chunkCount,
        plaintext_size: size,
        manifest: toBase64Url(envelope),
        records: chunks.map((chunk) => toBase64Url(chunk.record)),
      }
    }),
  )

  return {
    format: 'pavilion-interop',
    version: 1,
    producer: 'typescript',
    passwords,
    envelopes,
    hpke,
    metadata,
    contents,
  }
}

async function verify(data: Interop): Promise<void> {
  expect(data).toMatchObject({ format: 'pavilion-interop', version: 1 })
  for (const list of [data.passwords, data.envelopes, data.hpke, data.metadata, data.contents]) {
    expect(list.length).toBeGreaterThan(0)
  }
  for (const { password, salt, m, t, p, master } of data.passwords) {
    const derived = await deriveMaster(password, { alg: 'argon2id', salt, m, t, p })
    expect(toBase64Url(derived)).toBe(master)
  }
  for (const entry of data.envelopes) {
    const context = buildContext(entry.context_args)
    expect(context).toBe(entry.context)
    const key = await importAesKey(assertKeyLength(b64(entry.key)))
    const opened = await openEnvelope(key, utf8(context), b64(entry.envelope))
    expect(toBase64Url(opened)).toBe(entry.plaintext)
  }
  for (const entry of data.hpke) {
    const context = buildContext(entry.context_args)
    expect(context).toBe(entry.context)
    const recipient = await deviceFromPrivateKey(entry.recipient_private)
    expect(toBase64Url(recipient.publicKey)).toBe(entry.recipient_public)
    const opened = await openHpke(recipient, b64(entry.sender_public), context, b64(entry.envelope))
    expect(toBase64Url(opened)).toBe(entry.plaintext)
  }
  for (const { node_id, node_key, envelope, fields } of data.metadata) {
    const opened = await openMetadata(assertKeyLength(b64(node_key)), b64(envelope), node_id)
    expect(opened).toEqual(fields)
  }
  for (const entry of data.contents) {
    const sink = new MemorySink()
    const records = entry.records.map(b64)
    await decryptContent(
      assertKeyLength(b64(entry.content_key)),
      {
        contentId: entry.content_id,
        manifestEnvelope: b64(entry.manifest),
        chunkSize: entry.chunk_size,
        chunkCount: entry.chunk_count,
      },
      (index) => Promise.resolve(records[index] ?? new Uint8Array()),
      sink,
    )
    expect(sink.completed).toBe(true)
    expect(concat(...sink.parts)).toEqual(patternBytes(entry.plaintext_size))
  }
}

it('writes random output that this implementation opens', { timeout: 60000 }, async () => {
  const data = await produce()
  await verify(data)
  const path = import.meta.env.PAVILION_INTEROP_OUT as string | undefined
  if (path) nodeFiles.writeFileSync(path, JSON.stringify(data))
})

const input = import.meta.env.PAVILION_INTEROP_IN as string | undefined
it.runIf(input)('opens random output of the Go implementation', { timeout: 60000 }, async () => {
  const data = JSON.parse(nodeFiles.readFileSync(input ?? '', 'utf8')) as Interop
  expect(data.producer).toBe('go')
  await verify(data)
})
