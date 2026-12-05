import { createPinia } from 'pinia';
import { createApp } from 'vue';
import './style.css';
import App from './App.vue';
import { createGuardApi } from './api/guardApi';
import { createEventStreamClient } from './api/sseClient';
import { createFrontendLogger } from './logging/logger';
import { createConsoleSink } from './logging/sinks/consoleSink';
import { setStoreDependencies } from './stores/registry';
import { useLogStore } from './stores/useLogStore';

const isDevEnv = (import.meta as ImportMeta & { env?: { DEV?: boolean } }).env?.DEV === true;

const logger = createFrontendLogger();
if (isDevEnv) {
  logger.addSink(createConsoleSink());
}

const api = createGuardApi({ logger });
const events = createEventStreamClient();

setStoreDependencies({
  api,
  events,
  logger,
});

const app = createApp(App);
const pinia = createPinia();
app.use(pinia);
useLogStore(pinia).attachToLogger(logger);
app.mount('#app');
