<template>
  <section>
    <h2 class="text-2xl font-bold mb-4">Categories</h2>

    <div class="mb-6 p-4 bg-white rounded border">
      <h3 class="font-semibold mb-2">Create category</h3>
      <form @submit.prevent="create()" class="grid grid-cols-1 md:grid-cols-3 gap-3">
        <input v-model="form.name" class="border rounded px-2 py-1" placeholder="Name" required />
        <input v-model="form.slug" class="border rounded px-2 py-1" placeholder="Slug (optional)" />
        <select v-model.number="form.parent_id" class="border rounded px-2 py-1">
          <option :value="undefined">No parent</option>
          <option v-for="c in categories" :key="c.id" :value="c.id">{{ c.name }}</option>
        </select>
        <button type="submit" class="bg-green-600 text-white px-3 py-1 rounded md:col-span-3">Create</button>
      </form>
    </div>

    <div class="bg-white rounded border">
      <table class="w-full text-left">
        <thead>
          <tr class="border-b">
            <th class="p-2">ID</th>
            <th class="p-2">Name</th>
            <th class="p-2">Slug</th>
            <th class="p-2">Parent</th>
            <th class="p-2"></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="c in categories" :key="c.id" class="border-b hover:bg-gray-50">
            <td class="p-2">{{ c.id }}</td>
            <td class="p-2">
              <input v-model="c.name" class="border rounded px-2 py-1 w-full" />
            </td>
            <td class="p-2"><input v-model="c.slug" class="border rounded px-2 py-1 w-full" /></td>
            <td class="p-2">
              <select v-model.number="c.parent_id" class="border rounded px-2 py-1">
                <option :value="undefined">No parent</option>
                <option v-for="p in categories" :key="p.id" :value="p.id">{{ p.name }}</option>
              </select>
            </td>
            <td class="p-2 text-right">
              <button @click="update(c)" class="text-blue-600 mr-3">Save</button>
              <button @click="remove(c.id)" class="text-red-600">Delete</button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import client from '@/api/client'

interface Category { id: number; name: string; slug: string; parent_id?: number }

const categories = ref<Category[]>([])
const form = ref<{ name: string; slug?: string; parent_id?: number }>({ name: '' })

async function load() {
  const { data } = await client.get('/categories/')
  categories.value = data
}

async function create() {
  await client.post('/categories/', form.value)
  form.value = { name: '' }
  await load()
}

async function update(c: Category) {
  await client.put(`/categories/${c.id}`, { name: c.name, slug: c.slug, parent_id: c.parent_id })
  await load()
}

async function remove(id: number) {
  await client.delete(`/categories/${id}`)
  await load()
}

onMounted(async () => {
  await load()
})
</script>
