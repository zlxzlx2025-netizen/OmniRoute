import { createRouter, createWebHistory } from 'vue-router'

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', component: () => import('./views/Home.vue'), meta: { title: 'OmniRoute' } },
    { path: '/screen', component: () => import('./views/Screen.vue'), meta: { title: '监控大屏' } },
    { path: '/stage', component: () => import('./views/Stage.vue'), meta: { title: '演示主舞台' } },
    { path: '/console', redirect: '/console/rules' },
    { path: '/console/:tab', component: () => import('./views/Console.vue'), meta: { title: '控制台' } },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
})

router.afterEach((to) => {
  const t = to.meta.title as string
  document.title = t && t !== 'OmniRoute' ? `${t} · OmniRoute` : 'OmniRoute 智能流量调度平台'
})
