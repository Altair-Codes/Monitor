import { createRouter, createWebHashHistory } from 'vue-router'
import Dashboard from '../views/Dashboard.vue'
import ServerDetail from '../views/ServerDetail.vue'

const routes = [
  {
    path: '/',
    name: 'Dashboard',
    component: Dashboard
  },
  {
    path: '/server/:id',
    name: 'ServerDetail',
    component: ServerDetail
  }
]

const router = createRouter({
  history: createWebHashHistory(),
  routes
})

export default router
