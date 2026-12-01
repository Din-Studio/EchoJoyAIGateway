import type { ApiClient } from '@shared/http/client'
import { InvalidResponseError } from '@shared/http/errors'
import presets from '@shared/request-redaction-presets.json'

const utf8Encoder = new TextEncoder()

export interface RedactionRule {
  pattern: string
  replacement: string
  mode?: 'replace' | 'encrypt'
}

export interface RedactionIssue {
  index: number
  error?: string
  warning?: string
}

export type RedactionQuickKind = 'keyword' | 'prefix'

export type PreviewSegment =
  | { kind: 'text'; text: string }
  | { kind: 'match'; text: string; rule_index: number; mode: 'encrypt' }
  | { kind: 'match'; text: string; rule_index: number; mode: 'replace'; replacement: string }

export interface RedactionPreview {
  match_count: number
  segments: PreviewSegment[]
}

export const redactionPresets = presets satisfies (RedactionRule & { key: string })[]

export function buildRedactionRule(kind: RedactionQuickKind, value: string): RedactionRule | null {
  if (!value.trim()) return null
  // 字面转义兼容 RE2，中文关键词不附加 ASCII 单词边界。
  const literal = value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const pattern = literal + (kind === 'prefix' ? '[A-Za-z0-9_-]{8,}' : '')
  if (utf8Encoder.encode(pattern).length > 4096) return null
  return { pattern, replacement: '[REDACTED]', mode: 'encrypt' }
}

export function readRedactionRules(value: unknown): RedactionRule[] {
  if (!Array.isArray(value)) throw new InvalidResponseError()
  return value.map((row: unknown) => {
    if (!row || typeof row !== 'object' || !('pattern' in row) || typeof row.pattern !== 'string')
      throw new InvalidResponseError()
    const mode = 'mode' in row ? row.mode : undefined
    const replacement = 'replacement' in row ? row.replacement : undefined
    if (mode !== undefined && mode !== 'replace' && mode !== 'encrypt')
      throw new InvalidResponseError()
    if (replacement !== undefined && typeof replacement !== 'string')
      throw new InvalidResponseError()
    if (mode !== 'encrypt' && typeof replacement !== 'string') throw new InvalidResponseError()
    return {
      pattern: row.pattern,
      replacement: typeof replacement === 'string' ? replacement : '',
      ...(mode === 'replace' || mode === 'encrypt' ? { mode } : {}),
    }
  })
}

export async function validateRedaction(
  client: ApiClient,
  rules: RedactionRule[],
  signal: AbortSignal,
): Promise<RedactionIssue[]> {
  const value: unknown = await client.request('/api/settings/request-redaction/validate', {
    method: 'POST',
    json: { rules },
    signal,
  })
  if (!Array.isArray(value)) throw new InvalidResponseError()
  return value.map((row: unknown) => {
    if (
      !row ||
      typeof row !== 'object' ||
      !('index' in row) ||
      typeof row.index !== 'number' ||
      !Number.isSafeInteger(row.index)
    )
      throw new InvalidResponseError()
    const issue: RedactionIssue = { index: row.index }
    if ('error' in row) {
      if (typeof row.error !== 'string') throw new InvalidResponseError()
      issue.error = row.error
    }
    if ('warning' in row) {
      if (typeof row.warning !== 'string') throw new InvalidResponseError()
      issue.warning = row.warning
    }
    return issue
  })
}

function readPreview(value: unknown, text: string, ruleCount: number): RedactionPreview {
  if (
    !value ||
    typeof value !== 'object' ||
    !('segments' in value) ||
    !Array.isArray(value.segments) ||
    !('match_count' in value) ||
    typeof value.match_count !== 'number' ||
    !Number.isSafeInteger(value.match_count)
  )
    throw new InvalidResponseError()
  const segments = value.segments.map((row: unknown): PreviewSegment => {
    if (
      !row ||
      typeof row !== 'object' ||
      !('kind' in row) ||
      !('text' in row) ||
      typeof row.text !== 'string'
    )
      throw new InvalidResponseError()
    if (row.kind === 'text') return { kind: 'text', text: row.text }
    if (
      row.kind !== 'match' ||
      !('rule_index' in row) ||
      typeof row.rule_index !== 'number' ||
      !Number.isSafeInteger(row.rule_index) ||
      row.rule_index < 0 ||
      row.rule_index >= ruleCount ||
      !('mode' in row)
    )
      throw new InvalidResponseError()
    const match = { kind: 'match' as const, text: row.text, rule_index: row.rule_index }
    if (row.mode === 'encrypt') return { ...match, mode: 'encrypt' }
    if (row.mode === 'replace' && 'replacement' in row && typeof row.replacement === 'string')
      return { ...match, mode: 'replace', replacement: row.replacement }
    throw new InvalidResponseError()
  })
  if (
    segments.map((part) => part.text).join('') !== text ||
    segments.filter((part) => part.kind === 'match').length !== value.match_count
  )
    throw new InvalidResponseError()
  return { match_count: value.match_count, segments }
}

export async function previewRedaction(
  client: ApiClient,
  rules: readonly RedactionRule[],
  text: string,
  signal: AbortSignal,
): Promise<RedactionPreview> {
  const value: unknown = await client.request('/api/settings/request-redaction/preview', {
    method: 'POST',
    json: { rules, text },
    signal,
  })
  return readPreview(value, text, rules.length)
}
