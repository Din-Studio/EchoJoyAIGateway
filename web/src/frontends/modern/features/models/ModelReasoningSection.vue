<script setup lang="ts">
import { RotateCcw, Save } from '@lucide/vue'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  clientCatalogKey,
  getModelProfile,
  modelProfileKey,
  modelReasoningLevels,
  resolveDefaultReasoningLevel,
  saveModelProfile,
  type ModelCapability,
  type ModelProfile,
  type ModelProfileOverrides,
  type ModelReasoningLevel,
} from '@modern/api/models'
import { useMessages } from '@modern/app/messages'
import {
  AppBadge,
  AppButton,
  AppCollectionState,
  AppField,
  AppFormSection,
  AppOverflowText,
  AppSelect,
  AppTag,
} from '@modern/components/ui'
import { useLoadingActivity } from '@modern/components/ui/loading'
import { useApiClient } from '@shared/http/client-context'
import { ApiError } from '@shared/http/errors'

const props = defineProps<{
  model: string
  admin: boolean
  capability: ModelCapability | null
  disabled?: boolean
}>()
const emit = defineEmits<{
  dirty: [value: boolean]
  saved: []
}>()

const { t } = useI18n()
const client = useApiClient()
const cache = useQueryClient()
const messages = useMessages()
const controller = new AbortController()
onScopeDispose(() => controller.abort())

const query = useQuery(
  computed(() => ({
    queryKey: modelProfileKey(props.model),
    queryFn: ({ signal }: { signal: AbortSignal }) => getModelProfile(client, props.model, signal),
    enabled: props.admin,
  })),
)
const profile = computed(() => query.data.value)
const selectedLevels = ref<ModelReasoningLevel[]>([])
const defaultLevel = ref<ModelReasoningLevel | ''>('')
const attempted = ref(false)
const saving = ref(false)

useLoadingActivity(() => saving.value)

function resolveSavedReasoning(value: ModelProfile): {
  levels: ModelReasoningLevel[]
  defaultLevel: ModelReasoningLevel | ''
  status: 'custom' | 'template' | 'unset'
} {
  const overrideLevels = value.overrides.supported_reasoning_levels
  if (overrideLevels && overrideLevels.length > 0) {
    return {
      levels: [...overrideLevels],
      defaultLevel: resolveDefaultReasoningLevel(
        overrideLevels,
        value.overrides.default_reasoning_level,
      ),
      status: 'custom',
    }
  }
  if (value.matchedTemplate) {
    const levels = [...value.automatic.supported_reasoning_levels]
    return {
      levels,
      defaultLevel: resolveDefaultReasoningLevel(
        levels,
        value.overrides.default_reasoning_level ?? value.automatic.default_reasoning_level,
      ),
      status: value.overrides.default_reasoning_level !== undefined ? 'custom' : 'template',
    }
  }
  return { levels: [], defaultLevel: '', status: 'unset' }
}

const saved = computed(() => (profile.value ? resolveSavedReasoning(profile.value) : null))
const hasReasoningOverride = computed(
  () =>
    profile.value?.overrides.supported_reasoning_levels !== undefined ||
    profile.value?.overrides.default_reasoning_level !== undefined,
)
const dirty = computed(() => {
  if (!saved.value) return false
  return (
    JSON.stringify(selectedLevels.value) !== JSON.stringify(saved.value.levels) ||
    defaultLevel.value !== saved.value.defaultLevel
  )
})
const levelError = computed(() =>
  attempted.value && profile.value?.matchedTemplate && selectedLevels.value.length === 0
    ? t('modelManager.profile.errors.invalidReasoningLevels')
    : undefined,
)
const defaultOptions = computed(() =>
  selectedLevels.value.map((level) => ({ value: level, label: level })),
)
const readOnlyLevels = computed(() => props.capability?.supported_reasoning_levels ?? [])
const readOnlyDefault = computed(() => props.capability?.default_reasoning_level ?? '')
const statusTone = computed(() => {
  if (saved.value?.status === 'custom') return 'brand' as const
  if (saved.value?.status === 'template') return 'info' as const
  return 'neutral' as const
})
const statusLabel = computed(() => {
  if (!saved.value) return ''
  return t(`modelManager.reasoning.status.${saved.value.status}`)
})
const busy = computed(() => Boolean(props.disabled) || saving.value)

function applyProfile(value: ModelProfile): void {
  const next = resolveSavedReasoning(value)
  selectedLevels.value = [...next.levels]
  defaultLevel.value = next.defaultLevel
  attempted.value = false
}

watch(
  profile,
  (value) => {
    if (value && !dirty.value && !saving.value) applyProfile(value)
  },
  { immediate: true },
)
watch(dirty, (value) => emit('dirty', value), { immediate: true })

function toggleLevel(level: ModelReasoningLevel): void {
  if (busy.value) return
  const set = new Set(selectedLevels.value)
  if (set.has(level)) set.delete(level)
  else set.add(level)
  selectedLevels.value = modelReasoningLevels.filter((item) => set.has(item))
  defaultLevel.value = resolveDefaultReasoningLevel(
    selectedLevels.value,
    defaultLevel.value || undefined,
  )
}

function selectDefault(value: string): void {
  if (busy.value) return
  if (!selectedLevels.value.some((level) => level === value)) return
  defaultLevel.value = value as ModelReasoningLevel
}

async function persist(
  nextOverrides: ModelProfileOverrides,
  successMessage: string,
): Promise<void> {
  saving.value = true
  try {
    const updated = await saveModelProfile(client, props.model, nextOverrides, controller.signal)
    if (controller.signal.aborted) return
    applyProfile(updated)
    cache.setQueryData(modelProfileKey(props.model), updated)
    await cache.invalidateQueries({ queryKey: clientCatalogKey })
    messages.show({ tone: 'success', text: successMessage })
    emit('saved')
  } catch (cause) {
    if (!controller.signal.aborted)
      messages.show({
        tone: 'danger',
        text: cause instanceof ApiError ? cause.message : t('modelManager.reasoning.saveFailed'),
      })
  } finally {
    saving.value = false
  }
}

async function save(): Promise<void> {
  const current = profile.value
  if (!current || busy.value || !dirty.value) return
  if (selectedLevels.value.length === 0 && current.matchedTemplate) {
    attempted.value = true
    return
  }
  const nextOverrides: ModelProfileOverrides = { ...current.overrides }
  if (selectedLevels.value.length > 0) {
    nextOverrides.supported_reasoning_levels = [...selectedLevels.value]
    const resolvedDefault = resolveDefaultReasoningLevel(
      selectedLevels.value,
      defaultLevel.value || undefined,
    )
    if (resolvedDefault) nextOverrides.default_reasoning_level = resolvedDefault
    else delete nextOverrides.default_reasoning_level
  } else {
    delete nextOverrides.supported_reasoning_levels
    delete nextOverrides.default_reasoning_level
  }
  await persist(nextOverrides, t('modelManager.reasoning.saveSuccess'))
}

async function clear(): Promise<void> {
  const current = profile.value
  if (!current || busy.value || !hasReasoningOverride.value) return
  const nextOverrides: ModelProfileOverrides = { ...current.overrides }
  delete nextOverrides.supported_reasoning_levels
  delete nextOverrides.default_reasoning_level
  await persist(
    nextOverrides,
    t(
      current.matchedTemplate
        ? 'modelManager.reasoning.restoreSuccess'
        : 'modelManager.reasoning.clearSuccess',
    ),
  )
}
</script>

<template>
  <AppFormSection
    v-if="admin || readOnlyLevels.length"
    :title="t('modelManager.reasoning.title')"
    :hint="admin ? t('modelManager.reasoning.hint') : undefined"
    compact
  >
    <template v-if="admin && saved" #actions>
      <AppBadge :tone="statusTone" size="xs">{{ statusLabel }}</AppBadge>
    </template>
    <template v-if="admin">
      <AppCollectionState
        v-if="!profile && query.isPending.value"
        :title="t('modelManager.reasoning.loading')"
        loading
      />
      <AppCollectionState v-else-if="!profile" :title="t('modelManager.reasoning.failed')" error>
        <AppButton size="sm" @click="query.refetch()">{{ t('ui.retry') }}</AppButton>
      </AppCollectionState>
      <div v-else class="modern-model-reasoning-editor">
        <AppField
          :label="t('modelManager.profile.fields.supportedReasoningLevels')"
          :error="levelError"
          :disabled="busy"
        >
          <template #default="{ id, describedBy, invalid }">
            <div
              :id="id"
              class="modern-model-reasoning-choices"
              role="group"
              :aria-labelledby="`${id}-label`"
              :aria-describedby="describedBy"
              :aria-invalid="invalid || undefined"
            >
              <AppButton
                v-for="level in modelReasoningLevels"
                :key="level"
                size="xxs"
                :variant="selectedLevels.includes(level) ? 'outline' : 'default'"
                :aria-pressed="selectedLevels.includes(level)"
                :disabled="busy"
                @click="toggleLevel(level)"
                >{{ level }}</AppButton
              >
            </div>
          </template>
        </AppField>
        <div class="modern-model-reasoning-controls">
          <AppSelect
            class="modern-model-reasoning-default"
            :model-value="defaultLevel"
            :label="t('modelManager.profile.fields.defaultReasoningLevel')"
            :options="defaultOptions"
            size="sm"
            :tooltip="false"
            :disabled="busy || !selectedLevels.length"
            @update:model-value="selectDefault"
          >
            <template #value="{ value, label }">
              <AppOverflowText :text="value ? label : t('modelManager.emptySlot')" />
            </template>
          </AppSelect>
          <div class="modern-model-reasoning-actions">
            <AppButton
              v-if="hasReasoningOverride"
              variant="text"
              size="sm"
              :icon="RotateCcw"
              :disabled="busy"
              @click="clear"
              >{{
                t(
                  profile.matchedTemplate
                    ? 'modelManager.reasoning.restoreTemplate'
                    : 'modelManager.reasoning.clear',
                )
              }}</AppButton
            >
            <AppButton
              size="sm"
              variant="primary"
              :icon="Save"
              :disabled="busy || !dirty || (profile.matchedTemplate && !selectedLevels.length)"
              :loading="saving"
              @click="save"
              >{{ t('modelManager.reasoning.save') }}</AppButton
            >
          </div>
        </div>
      </div>
    </template>
    <div v-else class="modern-model-reasoning-readonly">
      <div class="modern-model-reasoning-choices">
        <AppTag
          v-for="level in readOnlyLevels"
          :key="level"
          :text="level"
          size="xs"
          :tone="level === readOnlyDefault ? 'brand' : 'neutral'"
        />
      </div>
      <p v-if="readOnlyDefault" class="modern-model-reasoning-default-note">
        {{ t('modelManager.reasoning.defaultValue', { level: readOnlyDefault }) }}
      </p>
    </div>
  </AppFormSection>
</template>

<style scoped>
.modern-model-reasoning-editor,
.modern-model-reasoning-readonly {
  display: grid;
  gap: var(--modern-space-3);
}
.modern-model-reasoning-choices {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--modern-space-1-5);
}
.modern-model-reasoning-controls {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  justify-content: space-between;
  gap: var(--modern-space-3);
}
.modern-model-reasoning-default {
  flex: 1 1 auto;
  min-width: 0;
}
.modern-model-reasoning-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--modern-space-2);
}
.modern-model-reasoning-default-note {
  margin: 0;
  color: var(--modern-muted);
  font-size: var(--modern-font-size-small);
}
</style>
