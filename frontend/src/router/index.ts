import { createRouter, createWebHashHistory } from 'vue-router'
import Dashboard from '../views/Dashboard.vue'
import ServerDetail from '../views/ServerDetail.vue'
import JenkinsView from '../views/JenkinsView.vue'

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
  },
  {
    path: '/jenkins',
    name: 'Jenkins',
    component: JenkinsView
  }
]

const router = createRouter({
  history: createWebHashHistory(),
  routes
})

export default router
