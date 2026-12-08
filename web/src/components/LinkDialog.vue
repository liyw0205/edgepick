<script setup lang="ts">
import { nextTick, onMounted, ref } from 'vue'
import { Check, Copy } from '@lucide/vue'
import QRCode from 'qrcode'
import { copyText } from '../clipboard'
import { reportError } from '../feedback'
import EditorDialog from './EditorDialog.vue'
const props=defineProps<{value:string}>(),emit=defineEmits<{close:[]}>()
const input=ref<HTMLInputElement>(),copied=ref(false),qr=ref('')
async function copy(){copied.value=false;copied.value=await copyText(props.value);if(!copied.value){await nextTick();input.value?.focus();input.value?.select();reportError('浏览器未允许复制，链接已选中')}}
onMounted(async()=>{input.value?.focus();input.value?.select();try{qr.value=await QRCode.toDataURL(props.value,{width:256,margin:2,errorCorrectionLevel:'M'})}catch{qr.value=''}})
</script>
<template>
  <EditorDialog title="订阅链接" @close="emit('close')">
    <img v-if="qr" class="qr-image" :src="qr" alt="订阅二维码" width="256" height="256"/>
    <label>URL<input ref="input" :value="value" readonly class="mono" @focus="input?.select()"/></label>
    <div class="form-actions"><button class="primary" @click="copy"><Check v-if="copied" :size="18"/><Copy v-else :size="18"/>{{copied?'已复制':'复制链接'}}</button></div>
  </EditorDialog>
</template>
