import { t } from '@/i18n'
import { api } from '@/services/api/client'
import type { PasskeyChallenge, Session } from '@/services/api/types'
import { fromBase64Url, toBase64Url, toHex } from '@/services/crypto'
import { getVault } from '@/services/vault/session'
import { AccountError, WrongAccountError } from './errors'
import { refuse } from './registration'

export class PasskeyCancelledError extends AccountError {
  override name = 'PasskeyCancelledError'
}

export const passkeysSupported = () => typeof PublicKeyCredential !== 'undefined'

const decodeDescriptors = (list: PublicKeyCredentialDescriptorJSON[] | undefined) =>
  (list ?? []).map(({ id, transports }) => ({
    type: 'public-key' as const,
    id: fromBase64Url(id),
    ...(transports && { transports: transports as AuthenticatorTransport[] }),
  }))

async function prompt(request: () => Promise<Credential | null>): Promise<PublicKeyCredential> {
  try {
    const credential = await request()
    if (credential) return credential as PublicKeyCredential
  } catch (error) {
    if (error instanceof DOMException && error.name === 'InvalidStateError') {
      throw new AccountError(t('auth.passkeyExists'))
    }
    if (error instanceof DOMException && error.name === 'SecurityError') {
      throw new AccountError(t('auth.passkeyWrongAddress'))
    }
  }
  throw new PasskeyCancelledError(t('auth.passkeyCancelled'))
}

const encode = (buffer: ArrayBuffer) => toBase64Url(new Uint8Array(buffer))

// Built by hand because PublicKeyCredential.toJSON is missing in browsers that Pavilion supports.
const encodeCredential = (credential: PublicKeyCredential, response: Record<string, unknown>) => ({
  id: credential.id,
  rawId: encode(credential.rawId),
  type: credential.type,
  authenticatorAttachment: credential.authenticatorAttachment ?? undefined,
  clientExtensionResults: {},
  response,
})

export async function signInWithPasskey(): Promise<Session> {
  const { challenge_id, options } = await api.post<PasskeyChallenge>('/auth/passkey/begin')
  const { challenge, allowCredentials, timeout, rpId, userVerification } =
    options as PublicKeyCredentialRequestOptionsJSON
  const credential = await prompt(() =>
    navigator.credentials.get({
      publicKey: {
        challenge: fromBase64Url(challenge),
        allowCredentials: decodeDescriptors(allowCredentials),
        ...(timeout && { timeout }),
        ...(rpId && { rpId }),
        ...(userVerification && { userVerification: userVerification as UserVerificationRequirement }),
      },
    }),
  )
  const response = credential.response as AuthenticatorAssertionResponse
  const session = await api.post<Session>(
    '/auth/passkey/finish',
    {
      challenge_id,
      credential: encodeCredential(credential, {
        authenticatorData: encode(response.authenticatorData),
        clientDataJSON: encode(response.clientDataJSON),
        signature: encode(response.signature),
        userHandle: response.userHandle ? encode(response.userHandle) : undefined,
      }),
    },
    { credentialCheck: true },
  )
  // The passkey keeps the user ID of the account it was created for as raw bytes.
  const { userHandle } = response
  if (userHandle && toHex(new Uint8Array(userHandle)) !== session.user.id) refuse(session)
  return session
}

export async function addPasskey(currentAuthKey: string, name: string): Promise<void> {
  const { challenge_id, options } = await api.post<PasskeyChallenge>('/account/passkeys/begin', {
    current_auth_key: currentAuthKey,
  })
  const { challenge, user, excludeCredentials, rp, pubKeyCredParams, timeout, attestation, authenticatorSelection } =
    options as PublicKeyCredentialCreationOptionsJSON
  // Every later sign-in relies on the user ID that the passkey keeps.
  if (toHex(fromBase64Url(user.id)) !== getVault().userId) throw new WrongAccountError()
  const credential = await prompt(() =>
    navigator.credentials.create({
      publicKey: {
        rp,
        pubKeyCredParams: pubKeyCredParams,
        challenge: fromBase64Url(challenge),
        user: { ...user, id: fromBase64Url(user.id) },
        excludeCredentials: decodeDescriptors(excludeCredentials),
        ...(timeout && { timeout }),
        ...(attestation && { attestation: attestation as AttestationConveyancePreference }),
        ...(authenticatorSelection && { authenticatorSelection }),
      },
    }),
  )
  const response = credential.response as AuthenticatorAttestationResponse
  await api.post('/account/passkeys/finish', {
    challenge_id,
    name,
    credential: encodeCredential(credential, {
      attestationObject: encode(response.attestationObject),
      clientDataJSON: encode(response.clientDataJSON),
      transports: response.getTransports(),
    }),
  })
}
