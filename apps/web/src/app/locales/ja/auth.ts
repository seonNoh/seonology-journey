import type * as ko from '../ko/auth'

export const auth: typeof ko.auth = {
  login: {
    cert: '証明書でログイン',
    password: 'パスワードでログイン',
  },
  forbidden: {
    title: 'アクセス権限がありません',
    body: 'このアカウントでは Journey を使えません。別のアカウントでログインしてください。',
    logout: 'ログアウト',
  },
}
