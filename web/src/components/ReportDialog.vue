<script setup lang="ts">
import { ref } from 'vue'
import { ClipboardList } from '@lucide/vue'
import EditorDialog from './EditorDialog.vue'
defineProps<{ title: string }>()
const open = ref(false)
</script>
<template>
  <button type="button" class="report-trigger" @click="open=true"><ClipboardList :size="17"/>{{title}}</button>
  <EditorDialog v-if="open" :title="title" wide @close="open=false">
    <div class="diagnostics"><slot/></div>
  </EditorDialog>
</template>
