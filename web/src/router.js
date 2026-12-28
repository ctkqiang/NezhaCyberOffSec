import { createRouter, createWebHistory } from 'vue-router'
import Dashboard from './views/Dashboard.vue'
import RunDetail from './views/RunDetail.vue'
import Findings from './views/Findings.vue'
import Coverage from './views/Coverage.vue'
import Control from './views/Control.vue'

const routes = [
  { path: '/', name: 'dashboard', component: Dashboard, meta: { title: '总览', kicker: '指挥台' } },
  { path: '/runs/:id', name: 'run-detail', component: RunDetail, meta: { title: '运行详情', kicker: '运行' } },
  { path: '/findings', name: 'findings', component: Findings, meta: { title: '发现', kicker: '扫描结果' } },
  { path: '/coverage', name: 'coverage', component: Coverage, meta: { title: '覆盖统计', kicker: '覆盖' } },
  { path: '/control', name: 'control', component: Control, meta: { title: '终止控制', kicker: '控制' } },
  { path: '/:pathMatch(.*)*', redirect: '/' }
]

const router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior() {
    return { top: 0 }
  }
})

router.afterEach((to) => {
  const title = to.meta && to.meta.title ? to.meta.title : '指挥控制台'
  document.title = `${title} · 哪吒网络安全红队`
})

export default router
