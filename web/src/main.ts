import { createApp } from 'vue';
import 'bootstrap/dist/css/bootstrap.min.css';
import './app.css';
import App from './App.vue';

async function start() {
  // Written out, not isDemo(), so that other builds drop the mock altogether.
  if (import.meta.env.MODE === 'demo') (await import('./demo/mock')).installMock();
  createApp(App).mount('#app');
}
void start();
