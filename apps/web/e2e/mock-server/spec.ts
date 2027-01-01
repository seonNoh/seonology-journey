import { readFileSync } from 'node:fs'
import { parse } from 'yaml'
import Ajv2020 from 'ajv/dist/2020.js'
import addFormats from 'ajv-formats'
import type { ValidateFunction } from 'ajv'

type Json = Record<string, any>

const AjvCtor: typeof Ajv2020 = (Ajv2020 as any).default ?? Ajv2020
const addFormatsFn: typeof addFormats = (addFormats as any).default ?? addFormats

const BASE = 'https://journey-api.invalid/openapi'

function rewriteRefs(node: any): any {
  if (Array.isArray(node)) return node.map(rewriteRefs)
  if (node && typeof node === 'object') {
    const out: Json = {}
    for (const [k, v] of Object.entries(node))
      out[k] =
        k === '$ref' && typeof v === 'string' && v.startsWith('#/') ? BASE + v : rewriteRefs(v)
    return out
  }
  return node
}

/**
 * `packages/api-schema/openapi.yaml`을 읽어 요청·응답 검증기를 만든다.
 * 목 서버는 이 검증기를 통과한 응답만 내보낸다. 정의와 어긋나면 500과 사유를 돌려준다.
 */
export class Spec {
  readonly doc: Json
  private readonly ajv: InstanceType<typeof Ajv2020>
  private readonly cache = new Map<string, ValidateFunction | null>()
  private readonly ops = new Map<string, Json>()

  constructor(path: string) {
    this.doc = parse(readFileSync(path, 'utf8')) as Json
    this.ajv = new AjvCtor({ strict: false, allErrors: false, multipleOfPrecision: 2 })
    addFormatsFn(this.ajv)
    this.ajv.addSchema({ $id: BASE, components: this.doc.components })
    for (const item of Object.values<Json>(this.doc.paths)) {
      for (const op of Object.values<Json>(item))
        if (op && typeof op === 'object' && op.operationId) this.ops.set(op.operationId, op)
    }
  }

  hasOperation(id: string): boolean {
    return this.ops.has(id)
  }

  private resolve(node: Json | undefined): Json | undefined {
    if (node && typeof node.$ref === 'string') {
      const parts = node.$ref.replace(/^#\//, '').split('/')
      let cur: any = this.doc
      for (const p of parts) cur = cur?.[p]
      return cur
    }
    return node
  }

  private compile(key: string, schema: Json | undefined): ValidateFunction | null {
    if (this.cache.has(key)) return this.cache.get(key)!
    const v = schema ? this.ajv.compile(rewriteRefs(schema)) : null
    this.cache.set(key, v)
    return v
  }

  /** 정의 파일에 없는 형식(S1 변경분 등)을 직접 검증한다 */
  custom(key: string, schema: Json): ValidateFunction {
    return this.compile(`custom:${key}`, schema)!
  }

  /** 컴포넌트 스키마 이름으로 검증기를 얻는다 */
  schema(name: string): ValidateFunction {
    return this.compile(`schema:${name}`, { $ref: `#/components/schemas/${name}` })!
  }

  response(opId: string, status: number): ValidateFunction | null {
    const op = this.ops.get(opId)
    const res = this.resolve(op?.responses?.[String(status)])
    return this.compile(`res:${opId}:${status}`, res?.content?.['application/json']?.schema)
  }

  request(opId: string): ValidateFunction | null {
    const op = this.ops.get(opId)
    return this.compile(`req:${opId}`, op?.requestBody?.content?.['application/json']?.schema)
  }

  hasResponse(opId: string, status: number): boolean {
    return !!this.ops.get(opId)?.responses?.[String(status)]
  }

  /** 컴포넌트 스키마와 어긋난 곳과 정의에 없는 필드 */
  problemsIn(name: string, value: unknown): string[] {
    const check = this.schema(name)
    const ref = { $ref: `#/components/schemas/${name}` }
    return [...(check(value) ? [] : [this.describeErrors(check)]), ...this.undeclared(ref, value)]
  }

  /** 요청 본문에서 정의에 없는 필드의 위치. 예: `visits[0].memo` */
  undeclaredInRequest(opId: string, body: unknown): string[] {
    const content = this.ops.get(opId)?.requestBody?.content?.['application/json']
    return body !== undefined && !content
      ? ['정의에 없는 본문']
      : this.undeclared(content?.schema, body)
  }

  undeclaredInResponse(opId: string, status: number, body: unknown): string[] {
    const res = this.resolve(this.ops.get(opId)?.responses?.[String(status)])
    return this.undeclared(res?.content?.['application/json']?.schema, body)
  }

  /** `anyOf`처럼 나뉜 정의는 한쪽에라도 있는 필드를 인정한다 */
  private undeclared(schema: Json | undefined, value: unknown, at = ''): string[] {
    const nodes = this.flatten(schema)
    if (Array.isArray(value)) {
      const items = nodes.find((n) => n.items)?.items
      return items ? value.flatMap((v, i) => this.undeclared(items, v, `${at}[${i}]`)) : []
    }
    if (!value || typeof value !== 'object') return []
    const props: Json = Object.assign({}, ...nodes.map((n) => n.properties ?? {}))
    const open = nodes.some((n) => n.additionalProperties)
    return Object.entries(value).flatMap(([k, v]) => {
      const path = at ? `${at}.${k}` : k
      if (Object.hasOwn(props, k)) return this.undeclared(props[k], v, path)
      return open ? [] : [`정의에 없는 필드 ${path}`]
    })
  }

  private flatten(schema: Json | undefined): Json[] {
    const s = this.resolve(schema)
    if (!s) return []
    return [
      s,
      ...[s.anyOf, s.oneOf, s.allOf].flatMap((list) =>
        (list ?? []).flatMap((x: Json) => this.flatten(x)),
      ),
    ]
  }

  /** 정의에 없는 쿼리, 빠진 필수 쿼리, 형식이 다른 값 */
  queryProblems(opId: string, query: URLSearchParams): string[] {
    const params = ((this.ops.get(opId)?.parameters ?? []) as Json[])
      .map((p) => this.resolve(p)!)
      .filter((p) => p.in === 'query')
    const known = new Map(params.map((p) => [p.name as string, p]))
    const missing = params.filter((p) => p.required && !query.has(p.name))
    return [
      ...missing.map((p) => `필수 쿼리 ${p.name}이(가) 없음`),
      ...[...query].flatMap(([name, text]) => {
        const p = known.get(name)
        if (!p) return [`정의에 없는 쿼리 ${name}`]
        const type = this.resolve(p.schema)?.type
        const numeric = type === 'integer' || type === 'number'
        const value =
          numeric && text.trim() !== ''
            ? Number(text)
            : type === 'boolean'
              ? text === 'true' || (text === 'false' ? false : text)
              : text
        const check = this.compile(`query:${opId}:${name}`, p.schema)!
        return check(value) ? [] : [`쿼리 ${name}: ${this.describeErrors(check)}`]
      }),
    ]
  }

  describeErrors(v: ValidateFunction): string {
    return (v.errors ?? []).map((e) => `${e.instancePath || '/'} ${e.message}`).join('; ')
  }
}
