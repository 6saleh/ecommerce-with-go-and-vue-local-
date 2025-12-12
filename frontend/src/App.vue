<template>
  <div class="min-h-screen bg-gray-50 text-gray-900">
    <header class="border-b bg-white">
      <div class="mx-auto max-w-6xl px-4 py-4 flex items-center justify-between">
        <h1 class="text-xl font-semibold">Ecommerce</h1>
        <nav class="space-x-4">
          <RouterLink to="/">Home</RouterLink>
          <RouterLink to="/admin/products">Products</RouterLink>
          <RouterLink to="/admin/categories">Categories</RouterLink>
        </nav>
      </div>
    </header>
    <main class="mx-auto max-w-6xl px-4 py-6">
      <RouterView />
    </main>
  </div>
</template>

<script setup lang="ts">
</script>
