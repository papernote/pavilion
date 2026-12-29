import { runArgon2id, type Argon2Request } from './argon2'

self.onmessage = (event: MessageEvent<Argon2Request>) => {
  runArgon2id(event.data).then(
    (master) => self.postMessage({ master }),
    () => self.postMessage({ error: true }),
  )
}
