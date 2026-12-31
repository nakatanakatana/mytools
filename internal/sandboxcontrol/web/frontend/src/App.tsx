import { createRouter, type RouteSectionProps } from '@solidjs/router';
import { DashboardPage } from './pages/DashboardPage';
import { RunDetailPage } from './pages/RunDetailPage';
import { RunsPage } from './pages/RunsPage';

const Router = createRouter({
  routes: [
    { path: '/_control', component: DashboardPage },
    { path: '/_control/', component: DashboardPage },
    { path: '/runs', component: RunsPage },
    { path: '/runs/', component: RunsPage },
    { path: '/runs/:id', component: RunDetailPage },
    { path: '/_control/runs', component: RunsPage },
    { path: '/_control/runs/:id', component: RunDetailPage },
    { path: '*404', component: DashboardPage },
  ],
});

export function App() {
  return <Router>{(props: RouteSectionProps) => props.children}</Router>;
}
