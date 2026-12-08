import { roundDecimalString } from '@modern/components/ui/format'
import {
  priceFields,
  type PriceField,
  type ModelPriceUpdate,
  type PriceSlots,
  type PriceSchedule,
  type PriceSchedules,
} from '@modern/api/models'

export interface PriceDraftTier {
  key: string
  threshold: string
  prices: Record<PriceField, string>
}
export interface PriceDraftSchedule {
  mode: string
  prices: Record<PriceField, string>
  tiers: PriceDraftTier[]
}
// 非美元价格由美元价格按汇率换算而来，第 9 位小数上有不超过 5e-9 的换算尾差。
// 回显时只抹掉这一位；未改动的价格原样提交后，美元值的变化不超过存储精度 1 nano。
export function draftSlots(slots?: PriceSlots, currency = 'USD'): Record<PriceField, string> {
  const value = (raw: string | null | undefined) =>
    raw == null ? '' : currency === 'USD' ? raw : roundDecimalString(raw, 8)
  return {
    input: value(slots?.input),
    output: value(slots?.output),
    cache_read: value(slots?.cache_read),
    cache_write: value(slots?.cache_write),
  }
}
let nextTier = 0
export function newPriceTier(): PriceDraftTier {
  return { key: String(++nextTier), threshold: '', prices: draftSlots() }
}
export function priceDraft(price: PriceSchedules): PriceDraftSchedule[] {
  const read = (mode: string, schedule: PriceSchedule): PriceDraftSchedule => ({
    mode,
    prices: draftSlots(schedule.prices, price.currency),
    tiers: schedule.context_tiers.map((tier) => ({
      key: String(++nextTier),
      threshold: String(tier.threshold_tokens),
      prices: draftSlots(tier.prices, price.currency),
    })),
  })
  return [
    read('standard', price),
    ...Object.entries(price.mode_schedules).map(([mode, schedule]) => read(mode, schedule)),
  ]
}
const MAX_PRICE_NANO = 9_223_372_036_854_775_807n
const MULTIPLIER_SCALE = 1_000_000n
const MAX_MULTIPLIER_MICROS = 1_000_000_000n

function parsePriceNano(raw: string): bigint | null {
  if (!/^\d+(\.\d{1,9})?$/.test(raw)) return null
  const [whole = '0', fraction = ''] = raw.split('.')
  const nano = BigInt(whole) * 1_000_000_000n + BigInt(fraction.padEnd(9, '0'))
  return nano <= MAX_PRICE_NANO ? nano : null
}

function validPrice(raw: string): boolean {
  return !raw || parsePriceNano(raw) !== null
}
export function priceDraftErrors(draft: PriceDraftSchedule[]): Record<string, string> {
  const errors: Record<string, string> = {}
  for (const schedule of draft) {
    for (const field of priceFields)
      if (!validPrice(schedule.prices[field].trim()))
        errors[schedule.mode + '.' + field] = 'invalidPrice'
    if (
      schedule.mode !== 'standard' &&
      priceFields.every((field) => !schedule.prices[field].trim())
    )
      errors[schedule.mode] = 'emptyMode'
    const thresholds = new Set<number>()
    for (const tier of schedule.tiers) {
      const threshold = tier.threshold.trim()
      const value = Number(threshold)
      if (
        !/^(0|[1-9]\d*)$/.test(threshold) ||
        !Number.isSafeInteger(value) ||
        thresholds.has(value)
      )
        errors[tier.key] = 'invalidThreshold'
      thresholds.add(value)
      if (priceFields.every((field) => !tier.prices[field].trim()))
        errors[tier.key + '.prices'] = 'emptyTier'
      for (const field of priceFields)
        if (!validPrice(tier.prices[field].trim())) errors[tier.key + '.' + field] = 'invalidPrice'
    }
  }
  return errors
}
export function priceDraftRequest(draft: PriceDraftSchedule[]): ModelPriceUpdate {
  const slots = (prices: Record<PriceField, string>): PriceSlots => ({
    input: prices.input.trim() || null,
    output: prices.output.trim() || null,
    cache_read: prices.cache_read.trim() || null,
    cache_write: prices.cache_write.trim() || null,
  })
  const tiers = (schedule: PriceDraftSchedule) =>
    schedule.tiers
      .map((tier) => ({ threshold_tokens: Number(tier.threshold), ...slots(tier.prices) }))
      .sort((a, b) => a.threshold_tokens - b.threshold_tokens)
  const standard = draft.find((schedule) => schedule.mode === 'standard')!
  return {
    ...slots(standard.prices),
    context_tiers: tiers(standard),
    mode_schedules: Object.fromEntries(
      draft
        .filter((schedule) => schedule.mode !== 'standard')
        .map((schedule) => [
          schedule.mode,
          { prices: slots(schedule.prices), context_tiers: tiers(schedule) },
        ]),
    ),
    confirm_unpriced:
      draft.length === 1 &&
      standard.tiers.length === 0 &&
      priceFields.every((field) => !standard.prices[field].trim()),
  }
}

export function clonePriceDraft(draft: PriceDraftSchedule[]): PriceDraftSchedule[] {
  return draft.map((schedule) => ({
    mode: schedule.mode,
    prices: { ...schedule.prices },
    tiers: schedule.tiers.map((tier) => ({
      key: tier.key,
      threshold: tier.threshold,
      prices: { ...tier.prices },
    })),
  }))
}

export function draftSnapshot(draft: PriceDraftSchedule[]): string {
  return JSON.stringify(
    draft.map((schedule) => ({
      mode: schedule.mode,
      prices: schedule.prices,
      tiers: schedule.tiers.map((tier) => ({
        threshold: tier.threshold,
        prices: tier.prices,
      })),
    })),
  )
}

export function hasDraftPrices(draft: PriceDraftSchedule[]): boolean {
  const hasValidSlot = (prices: Record<PriceField, string>) =>
    priceFields.some((field) => parsePriceNano(prices[field].trim()) !== null)
  return draft.some(
    (schedule) =>
      hasValidSlot(schedule.prices) || schedule.tiers.some((tier) => hasValidSlot(tier.prices)),
  )
}

function parsePriceMultiplierMicros(raw: string): bigint | null {
  const value = raw.trim()
  if (!/^\d+(?:\.\d{1,6})?$/.test(value)) return null
  const [whole = '0', fraction = ''] = value.split('.')
  const micros = BigInt(whole) * MULTIPLIER_SCALE + BigInt(fraction.padEnd(6, '0'))
  return micros <= MAX_MULTIPLIER_MICROS ? micros : null
}

function formatPriceNano(nano: bigint): string {
  const whole = nano / 1_000_000_000n
  const fraction = (nano % 1_000_000_000n).toString().padStart(9, '0').replace(/0+$/, '')
  return fraction ? `${whole}.${fraction}` : whole.toString()
}

function scaleSlots(
  slots: Record<PriceField, string>,
  micros: bigint,
  currency: string,
): { ok: true; prices: Record<PriceField, string> } | { ok: false; reason: 'overflow' } {
  const next = { ...slots }
  for (const field of priceFields) {
    const raw = slots[field].trim()
    if (!raw) {
      next[field] = ''
      continue
    }
    const nano = parsePriceNano(raw)
    if (nano === null) {
      next[field] = slots[field]
      continue
    }
    const scaledNano = (nano * micros + MULTIPLIER_SCALE / 2n) / MULTIPLIER_SCALE
    if (scaledNano > MAX_PRICE_NANO) return { ok: false, reason: 'overflow' }
    const text = formatPriceNano(scaledNano)
    const formatted = currency === 'USD' ? text : roundDecimalString(text, 8)
    if (!validPrice(formatted)) return { ok: false, reason: 'overflow' }
    next[field] = formatted
  }
  return { ok: true, prices: next }
}

export function scalePriceDraft(
  base: PriceDraftSchedule[],
  rawMultiplier: string,
  currency: string,
): { ok: true; draft: PriceDraftSchedule[] } | { ok: false; reason: 'invalid' | 'overflow' } {
  const micros = parsePriceMultiplierMicros(rawMultiplier)
  if (micros === null) return { ok: false, reason: 'invalid' }
  const nextDraft: PriceDraftSchedule[] = []
  for (const schedule of base) {
    const scaledSchedule = scaleSlots(schedule.prices, micros, currency)
    if (!scaledSchedule.ok) return scaledSchedule
    const nextTiers: PriceDraftTier[] = []
    for (const tier of schedule.tiers) {
      const scaledTier = scaleSlots(tier.prices, micros, currency)
      if (!scaledTier.ok) return scaledTier
      nextTiers.push({
        key: tier.key,
        threshold: tier.threshold,
        prices: scaledTier.prices,
      })
    }
    nextDraft.push({
      mode: schedule.mode,
      prices: scaledSchedule.prices,
      tiers: nextTiers,
    })
  }
  return { ok: true, draft: nextDraft }
}
