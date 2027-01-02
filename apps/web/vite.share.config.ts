import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { resolve } from 'node:path'

/** 공유 화면에 넣을 수 없는 파일. `lib/env`에는 로그인 서버의 주소와 클라이언트 이름이 있다 */
const BANNED_MODULES =
  /\/node_modules\/keycloak-js\/|\/src\/(api\/(auth|client|hooks|syncClient)|app\/(AuthContext|RequireAuth)|lib\/env)\.tsx?$/
const BANNED_TEXT =
  /keycloak|oidc|openid|access_token|refresh_token|code_verifier|Authorization|Bearer |useAuth/i

/**
 * 공유 화면의 JS와 HTML에 인증 코드가 섞이면 빌드를 실패시킨다.
 * 링크를 받은 사람은 로그인하지 않으므로 인증 코드를 받을 이유가 없고, 섞이면 로그인 서버의 정보가 드러난다.
 */
export function shareWithoutAuth(): Plugin {
  return {
    name: 'journey:share-without-auth',
    generateBundle(_options, bundle) {
      const found: string[] = []
      for (const file of Object.values(bundle)) {
        if (file.type === 'chunk')
          for (const id of Object.keys(file.modules))
            if (BANNED_MODULES.test(id.split('?')[0]))
              found.push(`파일 ${id.replace(/.*\/(src|node_modules)\//, '$1/')}`)
        if (file.type === 'asset' && !/\.(html|js|json)$/.test(file.fileName)) continue
        const text = file.type === 'chunk' ? file.code : String(file.source)
        const banned = BANNED_TEXT.exec(text)
        if (banned) found.push(`글자 ${banned[0]}(${file.fileName})`)
      }
      if (found.length > 0)
        this.error(`공유 화면에 인증 코드가 섞였습니다: ${[...new Set(found)].join(', ')}`)
    },
  }
}

/**
 * 공유 화면(`/s/{토큰}`)의 빌드. 본 앱의 빌드가 끝난 `dist`에 share.html과 assets/share를 더한다.
 * 한 빌드에 진입점을 두 개 두면 본 앱과 파일을 나눠 쓰므로 인증 코드가 섞이기 쉽다.
 */
export default defineConfig({
  plugins: [react(), tailwindcss(), shareWithoutAuth()],
  // 공개 파일은 본 앱의 빌드가 넣는다
  publicDir: false,
  resolve: { alias: { '@': resolve(import.meta.dirname, 'src') } },
  build: {
    outDir: 'dist',
    emptyOutDir: false,
    assetsDir: 'assets/share',
    sourcemap: false,
    // 화면 하나가 JS 파일 하나이다. 지금은 압축 전 301KB, gzip 95KB이다
    chunkSizeWarningLimit: 320,
    rolldownOptions: {
      input: 'share.html',
      output: {
        // 글꼴은 본 앱과 같은 이름이 되므로 이미지에 두 벌 들어가지 않는다
        assetFileNames: (asset) =>
          /\.woff2?$/.test(asset.names[0] ?? '')
            ? 'assets/[name]-[hash][extname]'
            : 'assets/share/[name]-[hash][extname]',
      },
    },
  },
})
