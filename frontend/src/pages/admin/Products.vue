<template>
  <section>
    <h2 class="text-2xl font-bold mb-4">Products</h2>
    <div class="mb-4 flex gap-2 items-end">
      <div>
        <label class="block text-sm">Search</label>
        <input v-model="q" type="text" class="border rounded px-2 py-1" placeholder="Search..." />
      </div>
      <div>
        <label class="block text-sm">Category</label>
        <select v-model.number="categoryId" class="border rounded px-2 py-1 min-w-48">
          <option :value="undefined">All</option>
          <option v-for="c in categories" :key="c.id" :value="c.id">{{ c.name }}</option>
        </select>
      </div>
      <div>
        <label class="block text-sm">Active</label>
        <select v-model="isActive" class="border rounded px-2 py-1">
          <option :value="undefined">Any</option>
          <option :value="true">Active</option>
          <option :value="false">Inactive</option>
        </select>
      </div>
      <button @click="load()" class="bg-blue-600 text-white px-3 py-1 rounded">Apply</button>
    </div>

    <div class="mb-6 p-4 bg-white rounded border">
      <h3 class="font-semibold mb-2">Create product</h3>
      <form @submit.prevent="create()" class="grid grid-cols-1 md:grid-cols-3 gap-3">
        <input v-model="form.title" class="border rounded px-2 py-1" placeholder="Title" required />
        <input v-model.number="form.price_cents" type="number" class="border rounded px-2 py-1" placeholder="Price (cents)" required />
        <select v-model="form.currency" class="border rounded px-2 py-1">
          <option value="USD">USD</option>
        </select>
        <select v-model.number="form.category_id" class="border rounded px-2 py-1">
          <option :value="undefined">Select category (optional)</option>
          <option v-for="c in categories" :key="c.id" :value="c.id">{{ c.name }}</option>
        </select>
        <label class="inline-flex items-center gap-2"><input type="checkbox" v-model="form.is_active" /> Active</label>
        <textarea v-model="form.description" class="border rounded px-2 py-1 md:col-span-3" placeholder="Description"></textarea>
        <div class="md:col-span-3 flex gap-2">
          <input ref="fileInput" type="file" class="border rounded px-2 py-1" />
          <button type="button" @click="uploadAndAttach" class="bg-gray-700 text-white px-3 py-1 rounded">Upload image</button>
        </div>
        <button type="submit" class="bg-green-600 text-white px-3 py-1 rounded md:col-span-3">Create</button>
      </form>
    </div>

    <div class="grid gap-3">
      <div v-for="p in products" :key="p.id" class="bg-white rounded border p-3">
        <div class="flex justify-between items-center">
          <div>
            <div class="font-semibold">{{ p.title }}</div>
            <div class="text-sm text-gray-500">{{ p.price_cents }} {{ p.currency }}</div>
          </div>
          <button @click="remove(p.id)" class="text-red-600">Delete</button>
        </div>
        <div class="mt-3 grid grid-cols-2 md:grid-cols-4 gap-2">
          <div v-for="img in p.images" :key="img.id" class="border rounded p-2">
            <img :src="buildPublicUrl(img.object_key)" class="w-full h-28 object-cover rounded" />
            <div class="flex justify-between items-center mt-1 text-sm">
              <span :class="{'text-green-700': img.is_primary}">{{ img.is_primary ? 'Primary' : '' }}</span>
              <div class="flex gap-2">
                <button @click="makePrimary(p.id, img.id)" class="text-blue-600">Set primary</button>
                <button @click="removeImage(p.id, img.id)" class="text-red-600">Remove</button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import client from '@/api/client'
import { buildPublicUrl } from '@/config'

const q = ref<string>('')
const categoryId = ref<number | undefined>(undefined)
const isActive = ref<boolean | undefined>(undefined)

const categories = ref<Array<{id:number,name:string}>>([])

const products = ref<any[]>([])
const form = ref<{ title: string; price_cents: number; currency: string; is_active: boolean; description: string; category_id?: number }>({ title: '', price_cents: 0, currency: 'USD', is_active: true as boolean, description: '' })
const fileInput = ref<HTMLInputElement | null>(null)

async function loadCategories() {
  const { data } = await client.get('/categories/')
  categories.value = data
}

async function load() {
  const params: any = {}
  if (q.value) params.q = q.value
  if (categoryId.value) params.category = categoryId.value
  if (isActive.value !== undefined) params.is_active = isActive.value
  const { data } = await client.get('/products/', { params })
  // also load images per product
  const withImages = await Promise.all(
    data.map(async (p: any) => {
      const { data: imgs } = await client.get(`/products/${p.id}/images`)
      return { ...p, images: imgs }
    })
  )
  products.value = withImages
}

async function create() {
  // 1) Create product
  const { data: created } = await client.post('/products/', {
    title: form.value.title,
    price_cents: form.value.price_cents,
    currency: form.value.currency,
    is_active: form.value.is_active,
    description: form.value.description,
  })
  const pid = created.id
  // 2) Link category if selected
  if (form.value.category_id) {
    await client.post(`/products/${pid}/categories`, { category_id: form.value.category_id })
  }
  // 3) Reset and reload
  form.value = { title: '', price_cents: 0, currency: 'USD', is_active: true, description: '' }
  await load()
}

async function remove(id: number) {
  await client.delete(`/products/${id}`)
  await load()
}

async function uploadAndAttach() {
  const file = fileInput.value?.files?.[0]
  if (!file) return
  const fd = new FormData()
  fd.append('file', file)
  const { data } = await client.post('/uploads', fd)
  // attach to last created product if exists, else create a temp product
  let pid = products.value[0]?.id
  if (!pid) {
    const res = await client.post('/products/', { title: 'Temp', price_cents: 0, currency: 'USD', is_active: true })
    pid = res.data.id
  }
  await client.post(`/products/${pid}/images`, { object_key: data.object, make_primary: true })
  await load()
}

async function makePrimary(pid: number, imageId: number) {
  await client.post(`/products/${pid}/images/${imageId}/primary`)
  await load()
}

async function removeImage(pid: number, imageId: number) {
  await client.delete(`/products/${pid}/images/${imageId}`)
  await load()
}

onMounted(async () => {
  await loadCategories()
  await load()
})
</script>
