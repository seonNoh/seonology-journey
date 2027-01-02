import { route } from '../http'
import {
  abortUpload,
  completeUpload,
  createUpload,
  findUpload,
  rejectIfAsked,
  signParts,
  uploadOut,
} from '../uploads'

const strict = { strict: true }

route(
  'POST',
  '/api/v1/uploads',
  'createUpload',
  (c) => {
    rejectIfAsked('create')
    return { status: 201, body: createUpload(c.body, c.user) }
  },
  strict,
)

route(
  'GET',
  '/api/v1/uploads/{id}',
  'getUpload',
  (c) => {
    rejectIfAsked('get')
    return { status: 200, body: uploadOut(findUpload(c.params.id!, c.user)) }
  },
  strict,
)

route(
  'POST',
  '/api/v1/uploads/{id}/parts:sign',
  'signUploadParts',
  (c) => {
    rejectIfAsked('sign')
    return { status: 200, body: signParts(findUpload(c.params.id!, c.user), c.body.numbers) }
  },
  strict,
)

route(
  'POST',
  '/api/v1/uploads/{id}/complete',
  'completeUpload',
  (c) => {
    rejectIfAsked('complete')
    const u = findUpload(c.params.id!, c.user)
    return { status: 200, body: completeUpload(u, c.body.parts ?? [], c.user) }
  },
  strict,
)

route(
  'DELETE',
  '/api/v1/uploads/{id}',
  'abortUpload',
  (c) => {
    rejectIfAsked('abort')
    abortUpload(findUpload(c.params.id!, c.user))
    return { status: 204 }
  },
  strict,
)
