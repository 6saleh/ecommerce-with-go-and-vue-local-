<template>
  <section>
    <h2 class="text-2xl font-bold mb-4">Welcome</h2>
    <div class="rounded border bg-white p-4">
      <p class="mb-2">API health check:</p>
      <pre class="text-sm bg-gray-50 p-3 rounded overflow-auto">{{ status }}</pre>
    </div>
  </section>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import client from '@/api/client'

const status = ref('Loading...')

onMounted(async () => {
  try {
    const { data } = await client.get('/healthz')
    status.value = JSON.stringify(data, null, 2)
  } catch (err: any) {
    status.value = `Error: ${err?.message ?? 'Unknown'}`
  }
})
</script>
