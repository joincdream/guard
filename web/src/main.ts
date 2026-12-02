import { createPinia } from 'pinia';
import { createApp } from 'vue';
import './style.css';
import App from './App.vue';
import { createGuardApi } from './api/guardApi';
import { createEventStreamClient } from './api/sseClient';
import { setStoreDependencies } from './stores/registry';

setStoreDependencies({
  api: createGuardApi(),
  events: createEventStreamClient(),
});

const app = createApp(App);
app.use(createPinia());
app.mount('#app');
