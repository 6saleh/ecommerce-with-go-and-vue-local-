import { createRouter, createWebHistory } from 'vue-router'

const Home = () => import('@/pages/catalog/Home.vue')
const Products = () => import('@/pages/admin/Products.vue')
const Categories = () => import('@/pages/admin/Categories.vue')

const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', name: 'home', component: Home },
    { path: '/admin/products', name: 'admin-products', component: Products },
    { path: '/admin/categories', name: 'admin-categories', component: Categories },
  ],
})

export default router
