import { fromBinary } from '@bufbuild/protobuf'
import { ApiError } from '../api/socket'
import { ErrorSchema, MediaInfoSchema } from '../gen/tgtweaks/v1/protocol_pb'

/** Sends a ready sound to the server, which turns it into a voice message. */
export async function upload(body: Blob) {
  const res = await fetch('/api/media', { method: 'POST', body }).catch(() => {
    throw new ApiError('OFFLINE')
  })
  const bytes = new Uint8Array(await res.arrayBuffer())
  if (!res.ok) throw new ApiError(fromBinary(ErrorSchema, bytes).code)
  return fromBinary(MediaInfoSchema, bytes)
}
