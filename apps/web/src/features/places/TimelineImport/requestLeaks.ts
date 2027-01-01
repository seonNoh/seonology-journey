/** 시험에서만 쓴다. 브라우저가 보낸 요청 한 건에서 검사할 값 */
export interface SentRequest {
  method: string
  url: string
  headers: Record<string, string>
  body: Uint8Array | null
}

/**
 * 요청의 주소, 헤더, 본문을 `find`로 하나씩 검사한다. 합쳐서 검사하면 한 곳의 잘못된 `%` 때문에 주소를 풀지 못한다.
 * 본문은 UTF-8과 UTF-16으로 모두 읽는다.
 */
export function requestLeaks(r: SentRequest, find: (text: string) => string[]): string[] {
  const parts: [string, string][] = [
    ['주소', r.url],
    ...Object.entries(r.headers).map(([k, v]): [string, string] => [`헤더 ${k}`, `${k}: ${v}`]),
  ]
  if (r.body)
    for (const encoding of ['utf-8', 'utf-16le'])
      parts.push(['본문', new TextDecoder(encoding).decode(r.body)])
  return parts.flatMap(([at, text]) => find(text).map((found) => `${at}: ${found}`))
}
