import { onScopeDispose, ref, shallowRef, watch } from 'vue'
import { useApiClient } from '@shared/http/client-context'
import { ApiError } from '@shared/http/errors'
import {
  previewRedaction,
  type RedactionPreview,
  type RedactionRule,
} from '@modern/api/request-redaction'

const utf8Encoder = new TextEncoder()

export function useRedactionPreview(rules: () => readonly RedactionRule[]) {
  const client = useApiClient()
  const text = ref('')
  const result = shallowRef<RedactionPreview | null>(null)
  const pending = ref(false)
  const stale = ref(false)
  const error = ref('')
  let controller: AbortController | undefined

  function invalidate() {
    controller?.abort()
    pending.value = false
    error.value = ''
    stale.value = result.value !== null
  }
  watch([text, rules], invalidate, { deep: true, flush: 'sync' })

  async function preview() {
    invalidate()
    // Unicode 模式按码点匹配，只拒绝未配对代理字符，保留合法的 emoji。
    if (/[\uD800-\uDFFF]/u.test(text.value)) {
      error.value = 'invalid_unicode'
      return
    }
    if (utf8Encoder.encode(text.value).length > 64 * 1024) {
      error.value = 'invalid_text'
      return
    }
    const current = new AbortController()
    controller = current
    const sample = text.value
    const draft = rules().map((rule) => ({ ...rule }))
    pending.value = true
    try {
      const value = await previewRedaction(client, draft, sample, current.signal)
      if (current.signal.aborted) return
      result.value = value
      stale.value = false
    } catch (cause) {
      if (current.signal.aborted) return
      error.value = 'failed'
      if (cause instanceof ApiError && cause.code === 'VALIDATION_FAILED') {
        const data = cause.data
        error.value =
          data &&
          typeof data === 'object' &&
          'preview' in data &&
          (data.preview === 'invalid_text' || data.preview === 'too_many_matches')
            ? data.preview
            : 'invalid_rules'
      }
    } finally {
      if (!current.signal.aborted) pending.value = false
    }
  }

  function clear() {
    result.value = null
    text.value = ''
    invalidate()
  }
  onScopeDispose(clear)
  return { text, result, pending, stale, error, preview, clear }
}
