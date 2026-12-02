<script setup lang="ts">
import { nextTick, onMounted, ref } from 'vue'
import { Check, Copy, X } from '@lucide/vue'
import QRCode from 'qrcode'
const props=defineProps<{value:string}>(),emit=defineEmits<{close:[]}>()
const dialog=ref<HTMLDialogElement>(),input=ref<HTMLInputElement>(),copied=ref(false),qr=ref('')
async function copy(){try{await navigator.clipboard.writeText(props.value);copied.value=true}catch{await nextTick();input.value?.focus();input.value?.select()}}
onMounted(async()=>{dialog.value?.showModal();try{qr.value=await QRCode.toDataURL(props.value,{width:256,margin:2,errorCorrectionLevel:'M'})}catch{qr.value=''}})
</script>
<template><dialog ref="dialog" class="link-dialog" @cancel.prevent="emit('close')" @click="($event.target===dialog)&&emit('close')"><div class="section-title"><h2>订阅链接</h2><button class="icon-button quiet" title="关闭" @click="emit('close')"><X :size="20"/></button></div><img v-if="qr" :src="qr" alt="订阅二维码" width="256" height="256"/><label>URL<input ref="input" :value="value" readonly class="mono" @focus="input?.select()"/></label><button class="primary" @click="copy"><Check v-if="copied" :size="18"/><Copy v-else :size="18"/>{{copied?'已复制':'复制链接'}}</button></dialog></template>
