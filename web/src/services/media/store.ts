import { fromBinary } from '@bufbuild/protobuf'
import { create } from 'zustand'
import { errorText } from '../../api/errors'
import { ApiError } from '../../api/socket'
import { ErrorSchema, MediaInfoSchema } from '../../gen/tgtweaks/v1/protocol_pb'
import { createOutbox } from '../../outbox/outbox'

export const outbox = createOutbox()

const MAX_BYTES = 300 * 1024 * 1024

type State = {
  file?: File
  /** 0–1 while uploading, 1 while the server converts */
  progress: number
  fileError: string
}

export const useMedia = create<State>(() => ({
  progress: 0,
  fileError: '',
}))
const { setState: set } = useMedia

let xhr: XMLHttpRequest | undefined

export function attach() {
  return () => {
    clearFile()
    outbox.reset()
  }
}

export function clearFile() {
  const x = xhr
  xhr = undefined
  x?.abort()
  outbox.setInfo()
  set({ file: undefined, progress: 0, fileError: '' })
}

export function pickFile(file: File) {
  if (outbox.use.getState().sending) return
  clearFile()
  if (file.size > MAX_BYTES) return set({ fileError: errorText({ code: 'FILE_TOO_BIG' }) })
  set({ file })
  // fetch() can't report upload progress.
  const x = new XMLHttpRequest()
  xhr = x
  const fail = (e: ApiError) => xhr === x && set({ file: undefined, fileError: errorText(e) })
  x.open('POST', '/api/media')
  x.responseType = 'arraybuffer'
  x.upload.onprogress = (e) => xhr === x && e.lengthComputable && set({ progress: e.loaded / e.total })
  x.onerror = () => fail(new ApiError('OFFLINE'))
  x.onload = () => {
    if (xhr !== x) return
    try {
      const body = new Uint8Array(x.response as ArrayBuffer)
      if (x.status === 200) outbox.setInfo(fromBinary(MediaInfoSchema, body))
      else fail(new ApiError(fromBinary(ErrorSchema, body).code))
    } catch {
      fail(new ApiError('INTERNAL'))
    }
  }
  x.send(file)
}
