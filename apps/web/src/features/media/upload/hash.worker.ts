import { digestBlob } from './digest'

/** 읽은 양, SHA-256, 읽지 못함 가운데 하나 */
export type HashMessage = { read: number } | { sha256: string } | { failed: true }

const reply = (message: HashMessage) => self.postMessage(message)

self.onmessage = ({ data }: MessageEvent<File>) =>
  void digestBlob(data, (read) => reply({ read })).then(
    (sha256) => reply({ sha256 }),
    () => reply({ failed: true }),
  )
