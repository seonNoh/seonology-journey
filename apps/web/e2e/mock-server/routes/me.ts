import { bad, conflict, route } from '../http'
import { recordChange } from '../changes'
import { displayNameOf } from '../oidc'
import { settingsOf, store, subOf } from '../store'
import { nowIso } from '../util'

route('GET', '/api/v1/me', 'getMe', (c) => ({
  status: 200,
  body: {
    sub: subOf(c.user),
    username: c.user,
    display_name: displayNameOf(c.user),
    role: 'journey-admin',
    home_tz: 'Asia/Seoul',
    calendar_connection: store.calendar,
    partner: { username: c.user === 'seon' ? 'kkogu' : 'seon', online: true, updated_at: nowIso() },
  },
}))

route('GET', '/api/v1/me/settings', 'getUserSettings', (c) => ({
  status: 200,
  body: settingsOf(c.user),
}))

route('PATCH', '/api/v1/me/settings', 'patchUserSettings', (c) => {
  const current = settingsOf(c.user)
  const { version, ...patch } = c.body
  if (version !== current.version) throw conflict('설정', current.version)
  for (const k of ['quiet_from', 'quiet_to'])
    if (patch[k] != null && !/^([01]\d|2[0-3]):[0-5]\d$/.test(patch[k]))
      throw bad(`${k}는 HH:mm입니다.`)
  const next = { ...current, ...patch, version: current.version + 1 }
  store.settings.set(c.user, next)
  recordChange('user_settings', subOf(c.user), c.user)
  return { status: 200, body: next }
})
