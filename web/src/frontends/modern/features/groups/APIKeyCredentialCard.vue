<script setup lang="ts">
import CredentialDisplay from '@modern/components/CredentialDisplay.vue'
import { Check, RefreshCw } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { CredentialRow } from '@modern/api/group-detail'
import type { GroupChannel } from '@modern/api/group-create'
import type { CredentialBatchTestItem } from './credential-test-batch'
import {
  AppBadge,
  AppButton,
  AppCheckbox,
  AppIconButton,
  AppOverflowText,
  AppSwitch,
  AppTooltip,
} from '@modern/components/ui'
import { useClock } from '@modern/components/ui/clock'
import { formatRelativeInstant } from '@modern/components/ui/format'
import { dateFormatter } from '@modern/components/ui/intl-formatters'
import { credentialStatus, credentialTime } from './credential-presentation'
import CredentialCardActions from './CredentialCardActions.vue'
import CredentialCardFrame from './CredentialCardFrame.vue'
import CredentialOutcomeSummary from './CredentialOutcomeSummary.vue'
import CredentialQuotaRows from './CredentialQuotaRows.vue'
import CredentialRoutingMeta from './CredentialRoutingMeta.vue'

const props = defineProps<{
  row: CredentialRow
  channel?: GroupChannel
  selected: boolean
  disabled: boolean
  pending?: boolean
  pendingAction?: string
  syncSucceeded?: boolean
  testState?: CredentialBatchTestItem
  error?: string
  resolveSecret: () => Promise<string>
  saveName: (name: string) => Promise<void>
}>()
defineEmits<{
  select: [value: boolean]
  toggle: [value: boolean]
  action: [value: string]
  nameDirty: [value: boolean]
}>()
const { t, n, locale } = useI18n()
const now = useClock()
const state = computed(() => credentialStatus(props.row))
const observation = computed(() => props.row.observation)
const showQuota = computed(
  () => Boolean(props.channel?.quotaObservation) || Boolean(observation.value?.windows.length),
)
const syncLabel = computed(() =>
  props.syncSucceeded
    ? t('credentialCards.syncSucceeded')
    : [
        t('credentialCards.syncQuota'),
        observation.value?.observedAt
          ? `${t('credentialCards.quotaUpdated')} ${credentialTime(observation.value.observedAt, locale.value)}`
          : '',
      ]
        .filter(Boolean)
        .join('\n'),
)
const syncIcon = computed(() => (props.syncSucceeded ? Check : RefreshCw))
const testTone = computed(() => {
  switch (props.testState?.state) {
    case 'passed':
      return 'success'
    case 'failed':
      return 'danger'
    case 'inconclusive':
      return 'warning'
    default:
      return 'neutral'
  }
})
const testLabel = computed(() => {
  const result = props.testState
  if (!result) return ''
  return [
    t('credentialBatchTest.states.' + result.state),
    result.latency === undefined
      ? ''
      : t('credentialBatchTest.latency', { value: n(result.latency) }),
    result.reason === 'request_failed'
      ? t('credentialBatchTest.requestFailed')
      : result.errorDetail ||
        (result.reason ? t('credentialCards.testReason.' + result.reason) : ''),
  ]
    .filter(Boolean)
    .join(' · ')
})
const lastUsedFull = computed(() =>
  props.row.lastUsed
    ? dateFormatter(locale.value, {
        year: 'numeric',
        month: 'short',
        day: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
        hourCycle: 'h23',
      }).format(props.row.lastUsed)
    : '',
)
const issues = computed(() =>
  [
    props.row.cooldownUntil
      ? t('groupDetail.recoversAt', { time: credentialTime(props.row.cooldownUntil, locale.value) })
      : '',
    props.row.failuresInRow
      ? t('credentialCards.consecutiveFailures', { count: n(props.row.failuresInRow) })
      : '',
    props.row.modelCooldowns.length
      ? t('credentialCards.modelCooldowns', { count: n(props.row.modelCooldowns.length) })
      : '',
  ]
    .filter(Boolean)
    .join(' · '),
)
</script>
<template>
  <CredentialCardFrame
    :selected="selected"
    :pending="pending || testState?.state === 'running'"
    :compact="!showQuota"
  >
    <template #heading>
      <AppTooltip :label="t('groupDetail.selectCredential', { name: row.label })"
        ><AppCheckbox
          :model-value="selected"
          :label="t('groupDetail.selectCredential', { name: row.label })"
          label-hidden
          :disabled="disabled"
          @update:model-value="$emit('select', $event)"
      /></AppTooltip>
      <div class="modern-api-card-secret">
        <CredentialDisplay
          :key="row.secretVersion"
          :name="row.name"
          copy
          :copy-label="t('credentialCards.copyKey')"
          :value="row.mask"
          :resolve-value="resolveSecret"
          :save-name="saveName"
          :disabled="disabled"
          @dirty="$emit('nameDirty', $event)"
        />
      </div>
      <AppIconButton
        v-if="channel?.quotaObservation"
        class="modern-api-card-sync"
        :class="{ 'is-succeeded': syncSucceeded }"
        :icon="syncIcon"
        :label="syncLabel"
        size="xs"
        :loading="pendingAction === 'quota'"
        :disabled="disabled || row.authState !== 'ready'"
        @click="$emit('action', 'quota')"
      />
      <AppTooltip :label="issues || undefined">
        <AppButton
          variant="text"
          size="xs"
          :disabled="disabled"
          :aria-label="`${t(state.key)} · ${t('credentialCards.diagnosticsAndSettings')}`"
          @click="$emit('action', 'details')"
        >
          <AppBadge :tone="state.tone" variant="plain" size="xs" dot
            ><AppOverflowText :text="t(state.key)"
          /></AppBadge>
        </AppButton>
      </AppTooltip>
    </template>
    <div v-if="showQuota" class="modern-api-card-quota">
      <CredentialQuotaRows v-if="observation?.windows.length" :windows="observation.windows" />
      <p
        v-if="observation?.windows.length && observation.state !== 'fresh'"
        class="modern-api-card-quota-empty-state modern-api-card-quota-stale"
      >
        {{ t('credentialCards.observation.' + observation.state) }}
      </p>
      <div v-if="!observation?.windows.length" class="modern-api-card-quota-empty">
        <span>{{ t('credentialCards.noQuota') }}</span>
        <div class="modern-api-card-quota-empty-row">
          <span
            v-if="observation && observation.state !== 'fresh'"
            class="modern-api-card-quota-empty-state"
            >{{ t('credentialCards.observation.' + observation.state) }}</span
          >
          <AppButton
            v-if="channel?.quotaObservation"
            class="modern-api-card-sync"
            :class="{ 'is-succeeded': syncSucceeded }"
            size="xxs"
            :icon="syncIcon"
            :loading="pendingAction === 'quota'"
            :disabled="disabled || row.authState !== 'ready'"
            @click="$emit('action', 'quota')"
            >{{ t('credentialCards.syncQuota') }}</AppButton
          >
        </div>
      </div>
    </div>
    <p v-if="error" class="modern-api-card-error" role="alert">{{ error }}</p>
    <dl class="modern-api-card-metadata">
      <div>
        <dt>{{ t('credentialCards.lastUsed') }}</dt>
        <dd>
          <AppTooltip v-if="row.lastUsed" :label="lastUsedFull">
            <time :datetime="new Date(row.lastUsed).toISOString()" tabindex="0">{{
              formatRelativeInstant(row.lastUsed, now, locale)
            }}</time>
          </AppTooltip>
          <span v-else>—</span>
        </dd>
      </div>
      <div>
        <dt>{{ t('credentialCards.weight') }}</dt>
        <dd>{{ n(row.weight) }}<CredentialRoutingMeta :row="row" :weight="false" /></dd>
      </div>
      <AppTooltip v-if="row.rpmPeakHour !== undefined" :label="t('rpm.hourPeak')">
        <div tabindex="0">
          <dt>{{ t('rpm.cardLabel') }}</dt>
          <dd>{{ n(row.rpmPeakHour) }}</dd>
        </div>
      </AppTooltip>
    </dl>
    <template #footer
      ><AppBadge
        v-if="testState"
        :tone="testTone"
        variant="plain"
        size="xs"
        dot
        class="modern-api-card-test"
      >
        <AppOverflowText :text="testLabel" />
      </AppBadge>
      <CredentialOutcomeSummary v-else :usage="row.daily" compact />
      <div class="modern-api-card-actions">
        <CredentialCardActions
          :row="row"
          :disabled="disabled"
          @action="$emit('action', $event)"
        /><AppSwitch
          size="xxs"
          :model-value="row.enabled"
          :label="t('groups.edit.enabled')"
          :disabled="disabled"
          @update:model-value="$emit('toggle', $event)"
        /></div
    ></template>
  </CredentialCardFrame>
</template>
<style scoped>
.modern-api-card-test {
  flex: 1;
  min-width: 0;
  overflow: hidden;
}
.modern-api-card-secret {
  flex: 1;
  min-width: 0;
  font-family: var(--modern-font-mono);
  font-size: var(--modern-font-size-secondary);
}
.modern-api-card-metadata {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto auto;
  gap: var(--modern-space-2);
  margin: 0;
}
.modern-api-card-metadata > div {
  display: flex;
  align-items: center;
  gap: var(--modern-space-1);
  min-width: 0;
}
.modern-api-card-metadata dt {
  flex: none;
  color: var(--modern-muted);
  font-size: var(--modern-font-size-small);
}
.modern-api-card-metadata dd {
  display: flex;
  align-items: center;
  gap: var(--modern-space-1);
  min-height: var(--modern-space-5);
  min-width: 0;
  margin: 0;
  font-size: var(--modern-font-size-small);
  font-variant-numeric: tabular-nums;
}
.modern-api-card-actions {
  display: flex;
  align-items: center;
  flex: none;
  gap: var(--modern-space-0-5);
  margin-left: auto;
}
.modern-api-card-sync.is-succeeded {
  color: var(--modern-success);
}
.modern-api-card-quota {
  padding-block: var(--modern-space-1);
}
.modern-api-card-quota-empty {
  display: grid;
  align-content: center;
  gap: var(--modern-space-1);
  color: var(--modern-muted);
  font-size: var(--modern-font-size-small);
}
.modern-api-card-quota-empty-state {
  color: var(--modern-warning);
}
.modern-api-card-quota-stale {
  margin: var(--modern-space-1) 0 0;
  font-size: var(--modern-font-size-small);
}
.modern-api-card-quota-empty-row {
  display: flex;
  align-items: center;
  gap: var(--modern-space-2);
}
.modern-api-card-quota-empty-row > :last-child {
  margin-left: auto;
}
.modern-api-card-error {
  margin: 0;
  color: var(--modern-danger);
  font-size: var(--modern-font-size-small);
}
</style>
