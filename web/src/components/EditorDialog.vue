<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, useId } from 'vue'
import { X } from '@lucide/vue'
import { dialogOutlet, dismissToast } from '../feedback'

const props = defineProps<{ title: string; busy?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const id = useId()
const dialog = ref<HTMLDialogElement>()
const outlet = ref<HTMLElement>()

function close() {
  if (!props.busy) emit('close')
}

onMounted(() => {
  dismissToast()
  dialogOutlet.value = outlet.value ?? null
  dialog.value?.showModal()
})

onBeforeUnmount(() => {
  dialogOutlet.value = null
  dialog.value?.close()
})
</script>

<template>
  <dialog ref="dialog" class="editor-dialog" :aria-labelledby="id" @cancel.prevent="close"
    @click="($event.target === dialog) && close()">
    <header class="editor-heading">
      <h2 :id="id">{{ title }}</h2>
      <button class="icon-button quiet" type="button" title="关闭" :disabled="busy" @click="close"><X :size="19"/></button>
    </header>
    <div ref="outlet"></div>
    <div class="editor-body"><slot/></div>
  </dialog>
</template>
